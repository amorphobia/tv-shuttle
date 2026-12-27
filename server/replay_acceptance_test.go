package server_test

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/conn"
	"github.com/amorphobia/tv-shuttle/auth"
	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/config/load"
	"github.com/amorphobia/tv-shuttle/logger"
	"github.com/amorphobia/tv-shuttle/monitor"
	"github.com/amorphobia/tv-shuttle/server"
)

const replaySeek = "20261219070100-20261219080000"
const replayPath = "/replay/demo?playseek=" + replaySeek

func TestReplayTCPDisabled(t *testing.T) {
	var cfg config.Config
	cfg.SetDefaults()
	mux := http.NewServeMux()
	server.RegisterJXAndProxyMux(mux, &cfg)
	r := httptest.NewRequest("GET", replayPath, nil)
	h, pattern := mux.Handler(r)
	if pattern == "/" {
		t.Fatal("disabled replay request would reach the default proxy")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled replay: got %d", w.Code)
	}
}

// Use the normal config loader and router. Never let a missing route fall
// through to the default HTTP proxy, even when running against the baseline.
func replayMux(t *testing.T, root string) *http.ServeMux {
	t.Helper()
	return replayMuxWithOptions(t, root, "")
}

func replayMuxWithOptions(t *testing.T, root, options string) *http.ServeMux {
	t.Helper()
	dir := t.TempDir()
	old := config.Cfg
	t.Cleanup(func() {
		config.CfgMu.Lock()
		config.Cfg = old
		config.CfgMu.Unlock()
	})
	file := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(file, []byte("rtsp_replay:\n  enabled: true\n  catalog: sources.yaml\n  first_media_timeout: 300ms\n"+options), 0600); err != nil {
		t.Fatal(err)
	}
	source := "demo: '" + root + "/entry?demo=a%2Bb%3D&playseek=old&k=x+y'\n"
	if err := os.WriteFile(filepath.Join(dir, "sources.yaml"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := load.LoadConfig(file); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.RegisterJXAndProxyMux(mux, &config.Cfg)
	if _, pattern := mux.Handler(httptest.NewRequest("GET", replayPath, nil)); pattern != "/replay/" {
		t.Fatalf("missing dedicated replay route, matched %q", pattern)
	}
	return mux
}

func replayListener(t *testing.T) (*net.TCPListener, string) {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, "rtsp://" + l.Addr().String()
}

func TestReplayTCPAdmission(t *testing.T) {
	l, root := replayListener(t)
	mux := replayMux(t, root)
	old := auth.GlobalTokenManager
	defer func() { auth.GlobalTokenManager = old }()
	auth.ReloadGlobalTokenManager(&config.AuthConfig{TokensEnabled: true, TokenParamName: "access_key",
		StaticTokens: config.StaticToken{EnableStatic: true, Token: "test"}})
	before := monitor.ActiveClients.TotalCount()
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"HEAD", "/replay/missing", 403},
		{"GET", replayPath, 403},
		{"HEAD", replayPath + "&access_key=test", 200},
		{"GET", "/replay/other?access_key=test&playseek=" + replaySeek, 404},
		{"POST", replayPath + "&access_key=test", 405},
		{"GET", replayPath + "&access_key=test&playseek=" + replaySeek, 400},
		{"GET", replayPath + "&access_key=test&url=rtsp://invalid", 400},
		{"GET", "/replay/demo?access_key=test&playseek=20260230070100-20261219080000", 400},
		{"GET", "/replay/demo?access_key=test&playseek=20261219080000-20261219070100", 400},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.code)
		}
		if tc.code == 200 && (w.Header().Get("Content-Type") != "video/mp2t" || w.Body.Len() != 0) {
			t.Error("bad HEAD response")
		}
	}
	if monitor.ActiveClients.TotalCount() != before {
		t.Error("registered a stream without a valid GET")
	}
	l.SetDeadline(time.Now().Add(50 * time.Millisecond))
	if c, err := l.Accept(); err == nil {
		c.Close()
		t.Fatal("unexpected upstream dial")
	}
}

func TestReplayTCPAuthorizationLogs(t *testing.T) {
	_, root := replayListener(t)
	mux := replayMux(t, root)
	old := auth.GlobalTokenManager
	defer func() { auth.GlobalTokenManager = old }()
	const token = "replay-fixture-token"
	auth.ReloadGlobalTokenManager(&config.AuthConfig{TokensEnabled: true,
		StaticTokens: config.StaticToken{EnableStatic: true, Token: token}})
	logger.SetupLogger(logger.LogConfig{Enabled: true})
	defer logger.SetupLogger(logger.LogConfig{})
	lines, stop := logger.Subscribe()
	defer stop()
	for _, tc := range []struct {
		token string
		code  int
	}{{token, 200}, {token + "-bad", 403}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("HEAD", replayPath+"&my_token="+tc.token, nil))
		if w.Code != tc.code {
			t.Fatal("authorization status", w.Code)
		}
	}
	for len(lines) > 0 {
		line := <-lines
		if strings.Contains(line, token) || strings.Contains(line, root) {
			t.Error("replay credentials in log")
		}
	}
}

func TestReplayTCPConcurrentAuthorization(t *testing.T) {
	_, root := replayListener(t)
	mux := replayMux(t, root)
	old := auth.GlobalTokenManager
	defer func() { auth.GlobalTokenManager = old }()
	auth.ReloadGlobalTokenManager(&config.AuthConfig{TokensEnabled: true,
		DynamicTokens: config.DynamicToken{EnableDynamic: true, Secret: "local-fixture", Salt: "example"}})
	token, err := auth.GetGlobalTokenManager().GenerateDynamicToken("/replay/demo")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("HEAD", replayPath+"&my_token="+url.QueryEscape(token), nil))
			if w.Code != 200 {
				t.Errorf("authorized HEAD got %d", w.Code)
			}
		})
	}
	wg.Wait()
}

type replayPeer struct {
	*net.TCPConn
	wire *conn.Conn
}

func (p replayPeer) request(t *testing.T, method base.Method, target string) (*base.Request, *base.Response) {
	t.Helper()
	req, err := p.wire.ReadRequest()
	if err != nil {
		t.Fatalf("read %s: %v", method, err)
	}
	if req.Method != method || req.URL == nil || req.URL.String() != target || len(req.Header["CSeq"]) != 1 {
		t.Fatalf("unexpected request, wanted %s %s, got %s %v", method, target, req.Method, req.URL)
	}
	return req, &base.Response{StatusCode: 200, Header: base.Header{"CSeq": req.Header["CSeq"]}}
}

func (p replayPeer) respond(t *testing.T, r *base.Response) {
	t.Helper()
	if err := p.wire.WriteResponse(r); err != nil {
		t.Fatal(err)
	}
}

// Two DESCRIBE redirects. Content-Base differs from the last Location.
// A new TCP connection is required for each hop and for each HTTP GET.
func replayHandshake(t *testing.T, l *net.TCPListener, root, profile string) replayPeer {
	t.Helper()
	replayRedirect(t, l, root+"/entry?demo=a%2Bb%3D&playseek="+replaySeek+"&k=x+y", root+"/hop")
	replayRedirect(t, l, root+"/hop", root+"/final?new=%2F")
	return replaySetup(t, l, root, profile)
}

func replayDescribe(t *testing.T, l *net.TCPListener, target string) (replayPeer, *base.Response) {
	t.Helper()
	l.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := l.AcceptTCP()
	if err != nil {
		t.Fatalf("waiting for %s: %v", target, err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(4 * time.Second))
	p := replayPeer{c, conn.NewConn(bufio.NewReader(c), c)}
	_, res := p.request(t, base.Options, target)
	res.Header["Public"] = base.HeaderValue{"OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN"}
	p.respond(t, res)
	_, res = p.request(t, base.Describe, target)
	return p, res
}

func replayRedirect(t *testing.T, l *net.TCPListener, target, location string) {
	t.Helper()
	p, res := replayDescribe(t, l, target)
	res.StatusCode = base.StatusFound
	res.Header["Location"] = base.HeaderValue{location}
	p.respond(t, res)
	p.Close()
}

func replaySetup(t *testing.T, l *net.TCPListener, root, profile string) replayPeer {
	t.Helper()
	p, res := replayDescribe(t, l, root+"/final?new=%2F")
	res.Header["Content-Type"] = base.HeaderValue{"application/sdp"}
	res.Header["Content-Base"] = base.HeaderValue{root + "/vod?z=x%2By%3D"}
	res.Body = []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=Replay\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\na=range:npt=0-3540\r\na=control:trackID=1\r\n")
	p.respond(t, res)
	req, res := p.request(t, base.Setup, root+"/vod/trackID=1?z=x%2By%3D")
	tr := strings.Join(req.Header["Transport"], ",")
	if strings.Contains(tr, "UDP") || strings.Contains(tr, "client_port") || !strings.Contains(tr, "MP2T/TCP;") || !strings.Contains(tr, "MP2T/RTP/TCP;") || !strings.Contains(tr, "RTP/AVP/TCP;") {
		t.Fatalf("unexpected offer %q", tr)
	}
	res.Header["Session"] = base.HeaderValue{"private-test-id;timeout=60"}
	res.Header["Transport"] = base.HeaderValue{profile + ";unicast;interleaved=4-5;mode=\"PLAY\""}
	p.respond(t, res)
	return p
}

func frame(t *testing.T, ch int, data []byte) []byte {
	t.Helper()
	b, err := (&base.InterleavedFrame{Channel: ch, Payload: data}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (p replayPeer) play(t *testing.T, root string, status base.StatusCode, frames ...[]byte) {
	t.Helper()
	req, res := p.request(t, base.Play, root+"/vod?z=x%2By%3D")
	if req.Header["Range"] != nil || strings.Join(req.Header["Session"], ",") != "private-test-id" {
		t.Fatal("unexpected PLAY session or Range")
	}
	res.StatusCode = status
	res.Header["Session"] = req.Header["Session"]
	b, err := res.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	// Coalesce the control response and interleaved media in one write.
	for _, f := range frames {
		b = append(b, f...)
	}
	if _, err = p.Write(b); err != nil {
		t.Fatal(err)
	}
}

type replayResult struct {
	status int
	typ    string
	body   []byte
	err    error
}

func startReplay(t *testing.T, s *httptest.Server) <-chan replayResult {
	t.Helper()
	events := make(chan replayResult, 2)
	go func() {
		defer close(events)
		req, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL+replayPath, nil)
		res, err := s.Client().Do(req)
		if err != nil {
			events <- replayResult{err: err}
			return
		}
		defer res.Body.Close()
		if res.StatusCode == 200 {
			first := make([]byte, 1316)
			_, err = io.ReadFull(res.Body, first)
			events <- replayResult{res.StatusCode, res.Header.Get("Content-Type"), first, err}
		}
		rest, err := io.ReadAll(res.Body)
		events <- replayResult{res.StatusCode, res.Header.Get("Content-Type"), rest, err}
	}()
	return events
}

func nextReplay(t *testing.T, events <-chan replayResult, status int) []byte {
	t.Helper()
	select {
	case e := <-events:
		if e.err != nil || e.status != status || (status == 200 && e.typ != "video/mp2t") {
			t.Fatalf("HTTP got %d, type %q, error %v, want %d", e.status, e.typ, e.err, status)
		}
		return e.body
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP stalled while waiting for data")
		return nil
	}
}

func replayTS(mark byte) []byte {
	p := bytes.Repeat([]byte{mark}, 188)
	copy(p, []byte{0x47, 1, 0, 0x10})
	return bytes.Repeat(p, 7)
}

func TestReplayTCPRedirectNetworks(t *testing.T) {
	for _, scenario := range []string{"two_ports", "exact_then_network", "default_deny", "missing_port", "unrelated_prefix"} {
		t.Run(scenario, func(t *testing.T) {
			entry, root := replayListener(t)
			edge, hop := replayListener(t)
			media, final := replayListener(t)
			port1 := edge.Addr().(*net.TCPAddr).Port
			port2 := media.Addr().(*net.TCPAddr).Port
			var options string
			var blocked *net.TCPListener
			switch scenario {
			case "two_ports":
				options = fmt.Sprintf("  redirect_networks: ['127.0.0.0/8:%d,%d']\n", port1, port2)
			case "exact_then_network":
				options = fmt.Sprintf("  redirect_hosts: ['%s']\n  redirect_networks: ['127.0.0.1/32:%d']\n", edge.Addr(), port2)
			case "default_deny":
				blocked = edge
			case "missing_port":
				options = fmt.Sprintf("  redirect_networks: ['127.0.0.0/8:%d']\n", port1)
				blocked = media
			case "unrelated_prefix":
				// A port on a different prefix cannot extend the first rule.
				options = fmt.Sprintf("  redirect_networks: ['127.0.0.0/8:%d', '192.0.2.0/24:%d']\n", port1, port2)
				blocked = media
			}
			s := httptest.NewServer(replayMuxWithOptions(t, root, options))
			t.Cleanup(s.Close)
			body := startReplay(t, s)
			replayRedirect(t, entry, root+"/entry?demo=a%2Bb%3D&playseek="+replaySeek+"&k=x+y", hop+"/hop")
			if blocked != edge {
				replayRedirect(t, edge, hop+"/hop", final+"/final?new=%2F")
			}
			if blocked != nil {
				data := nextReplay(t, body, http.StatusBadGateway)
				if bytes.Contains(data, []byte(blocked.Addr().String())) || bytes.Contains(data, []byte("new=%2F")) {
					t.Fatal("blocked redirect leaked into HTTP error")
				}
				blocked.SetDeadline(time.Now().Add(50 * time.Millisecond))
				if c, err := blocked.AcceptTCP(); err == nil {
					c.Close()
					t.Fatal("unapproved redirect reached the target")
				} else if e, ok := err.(net.Error); !ok || !e.Timeout() {
					t.Fatal(err)
				}
				return
			}
			p := replaySetup(t, media, final, "MP2T/TCP")
			data := replayTS(9)
			p.play(t, final, 200, frame(t, 4, data))
			p.CloseWrite()
			if !bytes.Equal(nextReplay(t, body, 200), data) || len(nextReplay(t, body, 200)) != 0 {
				t.Fatal("wrong TS after two approved redirects")
			}
		})
	}
}

// Keep the actual HTTP/1.1 connection and chunk writer. Only shorten the
// deadline supplied by the handler, so a delayed RTSP EOF can cross it.
type shortReplayDeadline struct{ http.ResponseWriter }

func (w shortReplayDeadline) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w shortReplayDeadline) SetWriteDeadline(deadline time.Time) error {
	if !deadline.IsZero() {
		deadline = time.Now().Add(150 * time.Millisecond)
	}
	return http.NewResponseController(w.ResponseWriter).SetWriteDeadline(deadline)
}

func TestReplayTCPDelayedEOF(t *testing.T) {
	l, root := replayListener(t)
	mux := replayMux(t, root)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(shortReplayDeadline{w}, r)
	}))
	t.Cleanup(s.Close)
	body := startReplay(t, s)
	p := replayHandshake(t, l, root, "MP2T/TCP")
	data := replayTS(7)
	p.play(t, root, 200, frame(t, 4, data))
	if !bytes.Equal(nextReplay(t, body, 200), data) {
		t.Fatal("first TS was not flushed")
	}
	time.Sleep(300 * time.Millisecond)
	if err := p.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	// ReadAll must see the end of the chunked body, not unexpected EOF.
	if len(nextReplay(t, body, 200)) != 0 {
		t.Fatal("unexpected data after the last TS frame")
	}
}

func TestReplayTCPLiveClockHTTP(t *testing.T) {
	l, root := replayListener(t)
	s := httptest.NewServer(replayMux(t, root))
	t.Cleanup(s.Close)
	body := startReplay(t, s)
	entry := root + "/entry?demo=a%2Bb%3D&playseek=" + replaySeek + "&k=x+y"
	target := root + "/LIVE/id?sig=x%2By%3D&playseek=" + replaySeek
	for _, path := range []string{entry, target} {
		l.SetDeadline(time.Now().Add(3 * time.Second))
		c, err := l.AcceptTCP()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(4 * time.Second))
		p := replayPeer{c, conn.NewConn(bufio.NewReader(c), c)}
		_, res := p.request(t, base.Options, path)
		p.respond(t, res)
		_, res = p.request(t, base.Describe, path)
		if path == entry {
			res.StatusCode = base.StatusFound
			res.Header["Location"] = base.HeaderValue{target}
			p.respond(t, res)
			c.Close()
			continue
		}
		res.Header["Content-Type"] = base.HeaderValue{"application/sdp"}
		res.Header["Content-Base"] = base.HeaderValue{target}
		res.Body = []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=Replay\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\na=range:clock=20261218T220000Z-20261219T020000Z\r\n")
		p.respond(t, res)
		_, res = p.request(t, base.Setup, target)
		res.Header["Session"] = base.HeaderValue{"live-test;timeout=60"}
		res.Header["Transport"] = base.HeaderValue{"MP2T/TCP;unicast;interleaved=0-1"}
		p.respond(t, res)
		req, res := p.request(t, base.Play, target)
		if got := strings.Join(req.Header["Range"], ","); got != "clock=20261218T230100Z-20261219T000000Z" {
			t.Fatalf("PLAY did not select the requested programme: %q", got)
		}
		res.Header["Session"] = req.Header["Session"]
		p.respond(t, res)
		data := replayTS(9)
		if _, err := p.Write(frame(t, 0, data)); err != nil {
			t.Fatal(err)
		}
		p.CloseWrite()
		if !bytes.Equal(nextReplay(t, body, 200), data) || len(nextReplay(t, body, 200)) != 0 {
			t.Fatal("wrong LIVE replay body")
		}
	}
}

func TestReplayTCPHTTP(t *testing.T) {
	for _, tc := range []struct {
		profile string
		rtp     bool
	}{
		{"MP2T/TCP", false}, {"MP2T/TCP", true}, {"MP2T/RTP/TCP", true}, {"RTP/AVP/TCP", true}, {"RTP/AVP/TCP", false},
	} {
		t.Run(fmt.Sprintf("%s/rtp=%t", tc.profile, tc.rtp), func(t *testing.T) {
			l, root := replayListener(t)
			s := httptest.NewServer(replayMux(t, root))
			t.Cleanup(s.Close)
			body := startReplay(t, s)
			p := replayHandshake(t, l, root, tc.profile)
			first, tail := replayTS(1), replayTS(2)
			wrap := func(data []byte, seq byte) []byte {
				if tc.rtp {
					return append([]byte{0x90, 33, 0, seq, 0, 0, 0, 1, 0, 0, 0, 0, 0x40, 0, 0, 3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, data...)
				}
				return data
			}
			p.play(t, root, 200, frame(t, 5, []byte{0x80, 201, 0, 1, 0, 0, 0, 1}), frame(t, 0, replayTS(3)), frame(t, 4, []byte{0x47}), frame(t, 4, wrap(first, 1)))
			// No other writes or cancellation until the real HTTP reader gets these bytes.
			if !bytes.Equal(nextReplay(t, body, 200), first) {
				t.Fatal("first TS bytes differ")
			}
			// A server request between frames must not leak into HTTP.
			if _, err := p.Write([]byte("OPTIONS * RTSP/1.0\r\nCSeq: 88\r\n\r\n")); err != nil {
				t.Fatal(err)
			}
			resp, err := p.wire.ReadResponse()
			if err != nil || resp.StatusCode != 200 || strings.Join(resp.Header["CSeq"], "") != "88" {
				t.Fatalf("server OPTIONS reply: %v", err)
			}
			end := frame(t, 4, wrap(tail, 2))
			for _, part := range [][]byte{end[:1], end[1:3], end[3:13], end[13:]} {
				if _, err := p.Write(part); err != nil {
					t.Fatal(err)
				}
			}
			p.CloseWrite()
			if !bytes.Equal(nextReplay(t, body, 200), tail) {
				t.Fatal("trailing TS bytes differ")
			}
		})
	}
}

func TestReplayTCPIsolation(t *testing.T) {
	l, root := replayListener(t)
	s := httptest.NewServer(replayMux(t, root))
	t.Cleanup(s.Close)
	before := monitor.ActiveClients.Count()
	a := startReplay(t, s)
	p := replayHandshake(t, l, root, "MP2T/TCP")
	p.play(t, root, 200, frame(t, 4, replayTS(1)))
	if !bytes.Equal(nextReplay(t, a, 200), replayTS(1)) {
		t.Fatal("first client")
	}
	b := startReplay(t, s)
	q := replayHandshake(t, l, root, "MP2T/TCP")
	q.play(t, root, 200, frame(t, 4, replayTS(2)))
	if !bytes.Equal(nextReplay(t, b, 200), replayTS(2)) {
		t.Fatal("late client joined existing session")
	}
	if monitor.ActiveClients.Count() != before+2 {
		t.Fatal("missing replay registrations")
	}
	for _, client := range monitor.ActiveClients.GetAll() {
		if strings.Contains(client.URL, root) || strings.Contains(client.URL, "demo=a%2B") {
			t.Fatal("upstream URL in activity monitor")
		}
	}
	p.CloseWrite()
	if len(nextReplay(t, a, 200)) != 0 {
		t.Fatal("second stream leaked into first")
	}
	if _, err := q.Write(frame(t, 4, replayTS(3))); err != nil {
		t.Fatal(err)
	}
	q.CloseWrite()
	if !bytes.Equal(nextReplay(t, b, 200), replayTS(3)) {
		t.Fatal("second session was interrupted")
	}
	if monitor.ActiveClients.Count() != before {
		t.Fatal("replay registrations left behind")
	}
}

func TestReplayTCPFailures(t *testing.T) {
	for _, scenario := range []string{"udp_response", "play_error", "wrong_program", "invalid_only", "truncated", "no_media"} {
		t.Run(scenario, func(t *testing.T) {
			l, root := replayListener(t)
			s := httptest.NewServer(replayMux(t, root))
			t.Cleanup(s.Close)
			body := startReplay(t, s)
			profile := "MP2T/TCP"
			if scenario == "udp_response" {
				profile = "MP2T/RTP/UDP"
			}
			p := replayHandshake(t, l, root, profile)
			status := 502
			switch scenario {
			case "play_error":
				p.play(t, root, 454)
			case "wrong_program":
				req, res := p.request(t, base.Play, root+"/vod?z=x%2By%3D")
				res.Header["Session"] = req.Header["Session"]
				res.Header["Range"] = base.HeaderValue{"clock=20261219T001911Z-20261219T041911Z"}
				b, err := res.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = p.Write(append(b, frame(t, 4, replayTS(4))...)); err != nil {
					t.Fatal(err)
				}
				p.CloseWrite()
			case "truncated":
				p.play(t, root, 200, []byte{'$', 4, 0, 188, 0x47})
				p.CloseWrite()
			case "invalid_only":
				bad := replayTS(1)
				bad[188] = 0
				p.play(t, root, 200, frame(t, 4, bad), frame(t, 5, replayTS(3)))
				p.CloseWrite()
			case "no_media":
				p.play(t, root, 200, frame(t, 4, []byte{0, 1}))
				status = 504
			}
			data := nextReplay(t, body, status)
			for _, private := range []string{"rtsp://", "private-test-id", "demo=", "x%2By"} {
				if bytes.Contains(data, []byte(private)) {
					t.Fatal("upstream data in HTTP error")
				}
			}
		})
	}
}
