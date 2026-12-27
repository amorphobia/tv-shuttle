package rtspreplay

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/conn"
)

// The peer stays open after TEARDOWN. Neither cancellation nor a downstream
// failure should wait for a final response or for the normal read timeout.
func TestReplayTCPLifecycle(t *testing.T) {
	for _, scenario := range []string{"cancel_handshake", "wrong_cseq", "redirect_loop", "write_error", "keepalive_cancel"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkLifecycle(t, scenario) })
		})
	}
}

func checkLifecycle(t *testing.T, scenario string) {
	local, peer := net.Pipe()
	defer local.Close()
	defer peer.Close()
	if err := peer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	wire := conn.NewConn(bufio.NewReader(peer), peer)
	dials := 0
	client := Client{
		Timeout:           5 * time.Second,
		FirstMediaTimeout: 5 * time.Second,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			dials++
			if dials > 1 {
				return nil, errors.New("unexpected second dial")
			}
			return local, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	written := make(chan struct{}, 2)
	done := make(chan error, 1)
	writeErr := errors.New("downstream closed")
	go func() {
		done <- client.Play(ctx, "rtsp://127.0.0.1/vod", "20261219070100-20261219080000", func([]byte) error {
			if scenario == "write_error" {
				return writeErr
			}
			written <- struct{}{}
			return nil
		})
	}()

	request := func(method base.Method) *base.Response {
		t.Helper()
		req, err := wire.ReadRequest()
		if err != nil {
			t.Fatalf("waiting for %s: %v", method, err)
		}
		if req.Method != method || len(req.Header["CSeq"]) != 1 {
			t.Fatalf("expected %s with CSeq, got %s", method, req.Method)
		}
		res := &base.Response{StatusCode: base.StatusOK, Header: base.Header{"CSeq": req.Header["CSeq"]}}
		switch method {
		case base.Options:
			res.Header["Public"] = base.HeaderValue{"OPTIONS, DESCRIBE, SETUP, PLAY, GET_PARAMETER, TEARDOWN"}
		case base.Describe:
			res.Header["Content-Type"] = base.HeaderValue{"application/sdp"}
			res.Body = []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=Replay\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\n")
		case base.Setup:
			res.Header["Session"] = base.HeaderValue{"test;timeout=1"}
			res.Header["Transport"] = base.HeaderValue{"MP2T/TCP;unicast;interleaved=0-1"}
		default:
			if !slices.Equal(req.Header["Session"], base.HeaderValue{"test"}) {
				t.Fatalf("missing or incorrect session on %s", method)
			}
			res.Header["Session"] = base.HeaderValue{"test"}
		}
		return res
	}
	reply := func(res *base.Response) {
		t.Helper()
		if err := wire.WriteResponse(res); err != nil {
			t.Fatal(err)
		}
	}
	options := request(base.Options)
	wantErr := context.Canceled
	switch scenario {
	case "cancel_handshake":
		cancel()
	case "wrong_cseq":
		options.Header["CSeq"] = base.HeaderValue{"999"}
		reply(options)
	case "redirect_loop":
		reply(options)
		res := request(base.Describe)
		res.StatusCode = base.StatusFound
		res.Header["Location"] = base.HeaderValue{"rtsp://127.0.0.1/vod?playseek=20261219070100-20261219080000"}
		reply(res)
	default:
		reply(options)
		reply(request(base.Describe))
		reply(request(base.Setup))
		reply(request(base.Play))
		ts := make([]byte, 188)
		copy(ts, []byte{0x47, 1, 0, 0x10})
		frame := &base.InterleavedFrame{Channel: 0, Payload: ts}
		if err := wire.WriteInterleavedFrame(frame, make([]byte, frame.MarshalSize())); err != nil {
			t.Fatal(err)
		}
		if scenario == "write_error" {
			wantErr = writeErr
		} else {
			start := time.Now()
			ping := request(base.GetParameter)
			if elapsed := time.Since(start); elapsed <= 0 || elapsed >= time.Second {
				t.Fatalf("keepalive after %v, session expires at 1s", elapsed)
			}
			reply(ping)
			synctest.Wait()
			if len(written) != 1 {
				t.Fatal("expected exactly one media write before cancellation")
			}
			cancel()
		}
		request(base.Teardown)
	}
	if _, err := wire.ReadRequest(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected prompt connection close, got %v", err)
	}
	select {
	case err := <-done:
		if dials != 1 {
			t.Fatal("unexpected redial")
		}
		if err == nil || (scenario != "wrong_cseq" && scenario != "redirect_loop" && !errors.Is(err, wantErr)) {
			t.Fatalf("unexpected playback result: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Play did not return after closing the connection")
	}
}
