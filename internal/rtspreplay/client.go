// Package rtspreplay handles a single on-demand MPEG-TS track over RTSP/TCP.
// Each Play call owns its control connection, reader and playback position.
package rtspreplay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/conn"
	"github.com/bluenviron/gortsplib/v5/pkg/headers"
)

type Client struct {
	Timeout           time.Duration // per operation, also the idle time between valid media frames
	FirstMediaTimeout time.Duration
	RedirectHosts     []string                  // additional trusted host:port pairs
	RedirectAllowed   func(address string) bool // optional additional permission for a validated dial address
	DialContext       func(context.Context, string, string) (net.Conn, error)
}

// Play delivers validated TS synchronously. source must come from a private
// catalog. An upstream error never causes a silent restart from the beginning.
func (c Client) Play(ctx context.Context, source, seek string, write func([]byte) error) error {
	entry, err := entryURL(source, seek)
	if err != nil {
		return err
	}
	if c.Timeout <= 0 {
		c.Timeout = 10 * time.Second
	}
	if c.FirstMediaTimeout <= 0 {
		c.FirstMediaTimeout = 3 * time.Second
	}
	if c.DialContext == nil {
		c.DialContext = (&net.Dialer{}).DialContext
	}

	visited := make(map[string]bool)
	for target := entry; ; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if visited[target.String()] {
			return errors.New("RTSP redirect loop or limit exceeded")
		}
		visited[target.String()] = true
		redirect, err := c.attempt(ctx, target, seek, write)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || redirect == nil {
			return err
		}
		if len(visited) > 5 {
			return errors.New("RTSP redirect loop or limit exceeded")
		}
		target, err = c.redirect(entry, target, single(redirect.Header["Location"]))
		if err != nil {
			return err
		}
	}
}

func (c Client) attempt(ctx context.Context, target *base.URL, seek string, write func([]byte) error) (*base.Response, error) {
	dialCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	nc, err := c.DialContext(dialCtx, "tcp", address(target))
	cancel()
	if err != nil {
		return nil, errors.New("RTSP dial failed")
	}
	s := &session{
		nc: nc, wire: conn.NewConn(bufio.NewReader(nc), nc), timeout: c.Timeout,
		in: make(chan message), stop: make(chan struct{}), done: make(chan struct{}),
	}
	go s.readLoop()
	defer s.close()
	// Interrupt any blocked write on cancellation. The reader is stopped by close.
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { nc.SetWriteDeadline(time.Now()); close(interrupted) })
	defer func() {
		if !stop() {
			<-interrupted
		}
	}()

	options, err := s.exchange(ctx, base.Options, target, nil)
	if err != nil {
		return nil, err
	}
	desc, err := s.exchange(ctx, base.Describe, target, base.Header{"Accept": {"application/sdp"}})
	if err != nil {
		return nil, err
	}
	if desc.StatusCode != base.StatusOK {
		return desc, nil
	}
	p, err := parsePresentation(target, desc, seek)
	if err != nil {
		return nil, err
	}
	s.aggregate = p.aggregate
	setup, err := s.exchange(ctx, base.Setup, p.track, base.Header{"Transport": {transportOffer}})
	if err != nil {
		return nil, err
	}
	var sessionHeader headers.Session
	if err := sessionHeader.Unmarshal(setup.Header["Session"]); err != nil || !validSessionID(sessionHeader.Session) {
		return nil, errors.New("invalid SETUP session")
	}
	s.id = sessionHeader.Session
	channel, err := mediaChannel(single(setup.Header["Transport"]))
	if err != nil {
		return nil, fmt.Errorf("SETUP: %w", err)
	}

	// Retain the signed PLAY target. Never translate a player's HTTP byte
	// range into an RTSP seek or fall back to a second, unpositioned PLAY.
	var playHeaders base.Header
	if p.playRange != nil {
		playHeaders = base.Header{"Range": p.playRange}
	}
	play, err := s.exchange(ctx, base.Play, p.aggregate, playHeaders)
	if err != nil {
		return nil, err
	}
	for _, value := range play.Header["Range"] {
		if _, err := coveredClock(value, seek); err != nil {
			return nil, err
		}
	}
	method := base.Options
	for _, public := range options.Header["Public"] {
		for token := range strings.SplitSeq(public, ",") {
			if strings.EqualFold(strings.TrimSpace(token), string(base.GetParameter)) {
				method = base.GetParameter
			}
		}
	}
	interval := 30 * time.Second
	if n := sessionHeader.Timeout; n != nil && *n > 0 {
		interval = min(interval, time.Duration(*n)*time.Second/2)
	}
	return nil, s.stream(ctx, channel, write, c.FirstMediaTimeout, method, interval)
}

func single(values base.HeaderValue) string {
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func validSessionID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r <= 32 || r >= 127 {
			return false
		}
	}
	return true
}

type session struct {
	nc        net.Conn
	wire      *conn.Conn
	timeout   time.Duration
	seq       int
	id        string
	aggregate *base.URL

	in         chan message
	stop, done chan struct{}
}

type message struct {
	value any
	err   error
}

// A single reader owns each connection's buffer through PLAY and keepalives.
// Backpressure is bounded to one pending message.
func (s *session) readLoop() {
	defer close(s.done)
	for {
		v, err := s.wire.Read()
		if f, ok := v.(*base.InterleavedFrame); err == nil && ok {
			// Conn reuses its frame struct, but allocates a new payload on each read.
			v = *f
		}
		select {
		case s.in <- message{v, err}:
		case <-s.stop:
			return
		}
		if err != nil {
			return
		}
	}
}

func (s *session) close() {
	close(s.stop)
	if s.id != "" {
		// Best effort only. Do not wait for the server to acknowledge TEARDOWN.
		s.nc.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
		_ = s.send(base.Teardown, s.aggregate, nil)
	}
	s.nc.Close()
	<-s.done
}

func (s *session) send(method base.Method, u *base.URL, h base.Header) error {
	if h == nil {
		h = make(base.Header)
	}
	s.seq++
	h["CSeq"] = base.HeaderValue{strconv.Itoa(s.seq)}
	h["User-Agent"] = base.HeaderValue{"TVGate"}
	if s.id != "" {
		h["Session"] = base.HeaderValue{s.id}
	}
	if err := s.wire.WriteRequest(&base.Request{Method: method, URL: u, Header: h}); err != nil {
		return fmt.Errorf("RTSP %s write failed", method)
	}
	return nil
}

func (s *session) validate(method base.Method, res *base.Response) error {
	if single(res.Header["CSeq"]) != strconv.Itoa(s.seq) {
		return fmt.Errorf("RTSP %s CSeq mismatch", method)
	}
	if h, ok := res.Header["Session"]; ok && s.id != "" {
		id, _, _ := strings.Cut(single(h), ";")
		if id != s.id {
			return fmt.Errorf("RTSP %s session mismatch", method)
		}
	}
	if res.StatusCode == base.StatusOK ||
		(method == base.Describe && (res.StatusCode == 301 || res.StatusCode == 302 || res.StatusCode == 303)) {
		return nil
	}
	return fmt.Errorf("RTSP %s status %d", method, res.StatusCode)
}

func (s *session) exchange(ctx context.Context, method base.Method, u *base.URL, h base.Header) (*base.Response, error) {
	s.nc.SetWriteDeadline(time.Now().Add(s.timeout))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := s.send(method, u, h); err != nil {
		return nil, err
	}
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, fmt.Errorf("RTSP %s: %w", method, context.DeadlineExceeded)
		case msg := <-s.in:
			if msg.err != nil {
				return nil, fmt.Errorf("RTSP %s read failed", method)
			}
			switch v := msg.value.(type) {
			case *base.Response:
				return v, s.validate(method, v)
			case *base.Request:
				if err := s.reply(ctx, v); err != nil {
					return nil, err
				}
			}
		}
	}
}

func (s *session) reply(ctx context.Context, req *base.Request) error {
	seq := single(req.Header["CSeq"])
	if _, err := strconv.ParseUint(seq, 10, 32); err != nil {
		return errors.New("invalid server CSeq")
	}
	res := &base.Response{StatusCode: base.StatusOK, Header: base.Header{"CSeq": {seq}}}
	if s.id != "" {
		res.Header["Session"] = base.HeaderValue{s.id}
	}
	switch req.Method {
	case base.Options, base.GetParameter, base.SetParameter, base.Teardown:
	default:
		res.StatusCode = base.StatusNotImplemented
	}
	s.nc.SetWriteDeadline(time.Now().Add(s.timeout))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if s.wire.WriteResponse(res) != nil {
		return errors.New("RTSP server request reply failed")
	}
	if req.Method == base.Teardown {
		s.id = ""
		return io.EOF
	}
	return nil
}

func (s *session) stream(ctx context.Context, channel int, write func([]byte) error, first time.Duration, method base.Method, interval time.Duration) error {
	deadline := time.NewTimer(first)
	defer deadline.Stop()
	keepalive := time.NewTicker(interval)
	defer keepalive.Stop()
	started, pending := false, false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("RTSP media: %w", context.DeadlineExceeded)
		case <-keepalive.C:
			if pending {
				return errors.New("RTSP keepalive unanswered")
			}
			s.nc.SetWriteDeadline(time.Now().Add(s.timeout))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := s.send(method, s.aggregate, nil); err != nil {
				return err
			}
			pending = true
		case msg := <-s.in:
			if msg.err != nil {
				if msg.err == io.EOF && started {
					return nil
				}
				return errors.New("RTSP media read failed")
			}
			switch v := msg.value.(type) {
			case *base.Request:
				if err := s.reply(ctx, v); err != nil {
					if err == io.EOF && started {
						return nil
					}
					return err
				}
			case *base.Response:
				if !pending {
					return errors.New("unexpected RTSP response")
				}
				if err := s.validate(method, v); err != nil {
					return err
				}
				pending = false
			case base.InterleavedFrame:
				if v.Channel != channel {
					continue
				}
				data := tsPayload(v.Payload)
				if data == nil {
					continue
				}
				if err := write(data); err != nil {
					return err
				}
				started = true
				deadline.Reset(s.timeout)
			}
		}
	}
}
