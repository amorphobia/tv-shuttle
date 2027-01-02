package server_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"

	"github.com/amorphobia/tv-shuttle/auth"
	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/logger"
)

// Drain after the HTTP handlers return, so missing and duplicate summaries
// are both test failures. Check the entire log stream for fixture data.
func captureReplaySummaries(t *testing.T) func(int) []map[string]string {
	t.Helper()
	logger.SetupLogger(logger.LogConfig{Enabled: true})
	lines, stop := logger.Subscribe()
	t.Cleanup(func() {
		stop()
		logger.SetupLogger(logger.LogConfig{})
	})
	return func(want int) []map[string]string {
		t.Helper()
		var summaries []map[string]string
		for len(lines) > 0 {
			line := <-lines
			for _, secret := range []string{
				"rtsp://", "127.0.0.1", "192.0.2.1", "demo", "playseek", "20261219", "20261218",
				"x%2By", "private-test-id", "fixture-secret", "\r", "\n",
			} {
				if strings.Contains(line, secret) {
					t.Error("private replay data or embedded newline in log")
				}
			}
			if !strings.Contains(line, "event=rtsp_replay_end") {
				continue
			}
			fields := make(map[string]string)
			for _, field := range strings.Fields(line) {
				if key, value, ok := strings.Cut(field, "="); ok {
					if _, duplicate := fields[key]; duplicate || value == "" {
						t.Errorf("duplicate or empty summary field %s", key)
					}
					fields[key] = value
				}
			}
			for _, key := range []string{"id", "group"} {
				if fields[key] == "" || fields[key] == "na" {
					t.Errorf("missing %s", key)
				}
			}
			if n, err := strconv.Atoi(fields["duration_ms"]); err != nil || n < 0 {
				t.Error("missing or invalid session duration")
			}
			summaries = append(summaries, fields)
		}
		if len(summaries) != want {
			t.Fatalf("got %d replay summaries, want %d", len(summaries), want)
		}
		return summaries
	}
}

func checkReplayFields(t *testing.T, got map[string]string, want string) {
	t.Helper()
	for _, field := range strings.Fields(want) {
		key, value, _ := strings.Cut(field, "=")
		if got[key] != value {
			t.Errorf("want %s, got %q", field, got[key])
		}
	}
}

func TestReplayTCPDiagnosticsCancelBeforeMedia(t *testing.T) {
	l, root := replayListener(t)
	mux := replayMux(t, root)
	read := captureReplaySummaries(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", replayPath, nil))
	}()
	// Leave DESCRIBE unanswered. Cancellation must interrupt the wait
	// without writing an HTTP error or omitting the summary.
	replayDescribe(t, l, root+"/entry?demo=a%2Bb%3D&playseek="+replaySeek+"&k=x+y")
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not interrupt DESCRIBE")
	}
	if w.Body.Len() != 0 || w.Flushed {
		t.Fatal("unexpected HTTP output after cancellation")
	}
	checkReplayFields(t, read(1)[0], "http=na stage=describe reason=client_cancel options_status=200 describe_status=none setup_status=na play_status=na first_flush=na setup_ms=na first_ts_ms=na media_bytes=0")
}

func TestReplayTCPDiagnosticsIsolation(t *testing.T) {
	l, root := replayListener(t)
	mux := replayMux(t, root)
	old := auth.GlobalTokenManager
	t.Cleanup(func() { auth.GlobalTokenManager = old })
	auth.ReloadGlobalTokenManager(&config.AuthConfig{TokensEnabled: true,
		StaticTokens: config.StaticToken{EnableStatic: true, Token: "fixture-secret"}})
	read := captureReplaySummaries(t)
	const token = "&my_token=fixture-secret"
	for _, tc := range []struct {
		method, suffix string
		code           int
	}{{"HEAD", token, 200}, {"GET", token + "-bad", 403}, {"GET", token + "&extra=1", 400}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, replayPath+tc.suffix, nil))
		if w.Code != tc.code {
			t.Errorf("got HTTP %d, want %d", w.Code, tc.code)
		}
	}
	read(0)

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery += token
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	a := startReplay(t, s)
	p := replayHandshake(t, l, root, "MP2T/TCP")
	p.play(t, root, 200, frame(t, 4, replayTS(1)), frame(t, 4, []byte("fixture-secret")), frame(t, 4, replayTS(2)))
	nextReplay(t, a, 200)
	b := startReplay(t, s)
	q := replayHandshake(t, l, root, "RTP/AVP/TCP")
	rtp := append([]byte{0x80, 33, 0, 1, 0, 0, 0, 1, 0, 0, 0, 2}, replayTS(3)...)
	q.play(t, root, 200, frame(t, 4, []byte("fixture-secret")), frame(t, 4, rtp))
	if !bytes.Equal(nextReplay(t, b, 200), replayTS(3)) {
		t.Fatal("RTP payload differs")
	}
	p.CloseWrite()
	if !bytes.Equal(nextReplay(t, a, 200), replayTS(2)) {
		t.Fatal("incomplete first response")
	}
	// Only the second response is still streaming. Drop its HTTP connection
	// while leaving the RTSP peer open, then wait for handler cleanup.
	s.CloseClientConnections()
	s.Close()
	rows := read(2)
	if rows[0]["id"] == rows[1]["id"] || rows[0]["group"] != rows[1]["group"] {
		t.Fatal("same interval should share only the diagnostic group")
	}
	for _, row := range rows {
		checkReplayFields(t, row, "http=200 stage=media options_status=200 describe_status=200 setup_status=200 play_status=200 first_flush=ok redirects=2")
		if ms, err := strconv.Atoi(row["first_ts_ms"]); err != nil || ms < 0 {
			t.Error("missing or invalid first TS latency")
		}
	}
	checkReplayFields(t, rows[0], "group_seq=1 group_elapsed_ms=0 reason=upstream_eof transport=mp2t_tcp media_bytes=2632 invalid_before_first_ts=false")
	checkReplayFields(t, rows[1], "group_seq=2 reason=client_cancel transport=rtp_avp_tcp media_bytes=1316 invalid_before_first_ts=true")
}

func TestReplayTCPDiagnosticsStartup(t *testing.T) {
	const firstTimeout = "stage=first_media reason=first_media_timeout setup_status=200 transport=mp2t_rtp_tcp play_status=200 "
	for _, tc := range []struct {
		name, fields string
		status       int
	}{
		{"window", "stage=sdp reason=live_window_miss redirects=1 node=LIVE missing_head_s=3 missing_tail_s=7 setup_status=na transport=na play_status=na invalid_before_first_ts=na", 502},
		{"reject", "stage=setup reason=rtsp_status node=FSWTVOD setup_status=461 play_status=na invalid_before_first_ts=na", 502},
		{"udp", "stage=setup reason=unsupported_transport setup_status=200 transport=udp play_status=na invalid_before_first_ts=na", 502},
		{"silent", firstTimeout + "invalid_before_first_ts=false", 504},
		{"other_channel", firstTimeout + "invalid_before_first_ts=false", 504},
		{"invalid_media", firstTimeout + "invalid_before_first_ts=true", 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, root := replayListener(t)
			s := httptest.NewServer(replayMux(t, root))
			t.Cleanup(s.Close)
			read := captureReplaySummaries(t)
			body := startReplay(t, s)
			switch tc.name {
			case "window", "reject":
				target := root + "/FSWTVOD/fixture-secret"
				if tc.name == "window" {
					target = root + "/LIVE/fixture-secret"
				}
				replayRedirect(t, l, root+"/entry?demo=a%2Bb%3D&playseek="+replaySeek+"&k=x+y", target)
				p, res := replayDescribe(t, l, target)
				res.Header["Content-Type"] = base.HeaderValue{"application/sdp"}
				res.Body = []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=fixture-secret\r\nt=0 0\r\nm=video 0 RTP/AVP 33\r\n")
				if tc.name == "window" {
					res.Body = append(res.Body, "a=range:clock=20261218T230103Z-20261218T235953Z\r\n"...)
					p.respond(t, res)
					if _, err := p.wire.ReadRequest(); err != io.EOF {
						t.Fatalf("expected connection close without SETUP, got %v", err)
					}
				} else {
					p.respond(t, res)
					_, res = p.request(t, base.Setup, target)
					res.StatusCode, res.StatusMessage = base.StatusUnsupportedTransport, "fixture-secret"
					p.respond(t, res)
				}
			case "udp":
				replayHandshake(t, l, root, "MP2T/RTP/UDP")
			case "silent", "other_channel", "invalid_media":
				p := replayHandshake(t, l, root, "MP2T/RTP/TCP")
				switch tc.name {
				case "silent":
					p.play(t, root, 200)
				case "other_channel":
					p.play(t, root, 200, frame(t, 5, []byte("fixture-secret")), frame(t, 5, replayTS(1)))
				case "invalid_media":
					p.play(t, root, 200, frame(t, 4, []byte("fixture-secret")))
				}
			}
			if got := string(nextReplay(t, body, tc.status)); got != http.StatusText(tc.status)+"\n" {
				t.Errorf("unexpected error body %q", got)
			}
			s.Close()
			row := read(1)[0]
			checkReplayFields(t, row, "http="+strconv.Itoa(tc.status)+" first_ts_ms=na first_flush=na media_bytes=0 keepalive_status=na")
			checkReplayFields(t, row, tc.fields)
		})
	}
}

type failingReplayWriter struct {
	*httptest.ResponseRecorder
	failWrite bool
}

func (w failingReplayWriter) Write(p []byte) (int, error) {
	if w.failWrite {
		return 0, errors.New("write tcp 127.0.0.1:1234 fixture-secret")
	}
	return w.ResponseRecorder.Write(p)
}

func (w failingReplayWriter) FlushError() error {
	return errors.New("flush rtsp://127.0.0.1/?token=fixture-secret\nSession: private-test-id")
}

func TestReplayTCPDiagnosticsDownstream(t *testing.T) {
	for _, stage := range []string{"write", "flush"} {
		t.Run(stage, func(t *testing.T) {
			l, root := replayListener(t)
			mux := replayMux(t, root)
			read := captureReplaySummaries(t)
			w := failingReplayWriter{httptest.NewRecorder(), stage == "write"}
			req := httptest.NewRequestWithContext(t.Context(), "GET", replayPath, nil)
			done := make(chan struct{})
			go func() {
				defer close(done)
				mux.ServeHTTP(w, req)
			}()
			p := replayHandshake(t, l, root, "MP2T/TCP")
			p.play(t, root, 200, frame(t, 4, replayTS(1)))
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("handler did not exit after downstream failure")
			}
			row := read(1)[0]
			checkReplayFields(t, row, "http=200 stage=downstream reason=downstream_write media_bytes=1316")
			if w.failWrite {
				checkReplayFields(t, row, "first_flush=na")
			} else {
				checkReplayFields(t, row, "first_flush=failed")
			}
		})
	}
}
