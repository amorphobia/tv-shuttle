package rtspreplay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/conn"
)

func TestReplayTCPDiagnosticStages(t *testing.T) {
	for _, tc := range []struct{ scenario, fields string }{
		{"dial", "stage=dial reason=dial_failed options_ms=na options_status=na"},
		{"dial_timeout", "stage=dial reason=timeout dial_ms=10000 options_ms=na"},
		{"cancel", "stage=options reason=client_cancel options_status=none describe_ms=na"},
		{"OPTIONS", "stage=options reason=timeout options_ms=10000 options_status=none describe_ms=na"},
		{"DESCRIBE", "stage=describe reason=timeout options_status=200 describe_ms=10000 describe_status=none setup_ms=na"},
		{"SETUP", "stage=setup reason=timeout describe_status=200 setup_ms=10000 setup_status=none transport=na play_ms=na"},
		{"PLAY", "stage=play reason=timeout setup_status=200 play_ms=10000 play_status=none"},
		{"redirect_timeout", "stage=options reason=timeout redirects=1 node=FSWTVOD options_status=none describe_status=na describe_ms=na"},
		{"redirect_denied", "stage=redirect reason=redirect_denied redirects=0 describe_status=302"},
		{"bad_sdp", "stage=sdp reason=invalid_sdp setup_status=na"},
		{"foreign_control", "stage=sdp reason=untrusted_control setup_status=na"},
		{"invalid_clock", "stage=sdp reason=invalid_clock missing_head_s=na"},
		{"bad_profile", "stage=setup reason=unsupported_transport transport=other play_status=na"},
		{"multiple_profiles", "stage=setup reason=unsupported_transport transport=other play_status=na"},
		{"play_rejected", "stage=play reason=rtsp_status play_status=454"},
		{"play_range", "stage=play reason=clock_window_miss play_status=200 missing_head_s=3540 missing_tail_s=0 invalid_before_first_ts=na"},
		{"early_eof", "stage=first_media reason=upstream_eof play_status=200 invalid_before_first_ts=false"},
		{"idle", "stage=media reason=media_idle_timeout keepalive_status=na"},
		{"cancel_during_cleanup", "stage=media reason=media_idle_timeout"},
		{"keepalive", "stage=keepalive reason=keepalive_unanswered keepalive_status=none"},
		{"keepalive_rejected", "stage=keepalive reason=rtsp_status keepalive_status=454 options_status=200 play_status=200"},
		{"keepalive_options", "stage=keepalive reason=rtsp_status keepalive_status=454 options_status=200 play_status=200"},
		{"keepalive_ok", "stage=media reason=client_cancel keepalive_status=200 options_status=200 play_status=200"},
		{"keepalive_lost", "stage=keepalive reason=keepalive_unanswered keepalive_status=none options_status=200 play_status=200"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				dials := 0
				client := Client{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					dials++
					switch tc.scenario {
					case "dial":
						return nil, errors.New("dial tcp 127.0.0.1:1234\nrtsp://fixture-secret")
					case "dial_timeout":
						<-ctx.Done()
						return nil, fmt.Errorf("fixture-secret: %w", ctx.Err())
					}
					local, peer := net.Pipe()
					go diagnosticPeer(t, peer, tc.scenario, dials, cancel)
					return local, nil
				}}
				d, err := client.PlayWithDiagnostics(ctx, sdpOrigin+"/entry?key=fixture-secret", sdpSeek, func([]byte) error { return nil })
				if err == nil {
					t.Fatal("expected failure")
				}
				if tc.scenario == "cancel_during_cleanup" && !errors.Is(err, context.Canceled) {
					t.Fatal("cancellation must still take precedence in Play's return value")
				}
				wantDials := 1
				if tc.scenario == "redirect_timeout" {
					wantDials = 2
				}
				if dials != wantDials {
					t.Fatalf("got %d dials, want %d", dials, wantDials)
				}
				line := d.String()
				for _, private := range []string{"fixture-secret", "rtsp://", sdpSeek, ".invalid", "127.0.0.1", "\n"} {
					if strings.Contains(line, private) {
						t.Fatal("private data in diagnostics")
					}
				}
				fields := strings.Fields(line)
				for _, want := range strings.Fields(tc.fields) {
					if !slices.Contains(fields, want) {
						t.Errorf("missing %s in %s", want, line)
					}
				}
				// A dial timeout still yields HTTP 502. Only the existing
				// response and media timers return DeadlineExceeded.
				wantTimeout := slices.Contains([]string{"OPTIONS", "DESCRIBE", "SETUP", "PLAY", "redirect_timeout", "idle"}, tc.scenario)
				if errors.Is(err, context.DeadlineExceeded) != wantTimeout {
					t.Error("unexpected HTTP timeout classification")
				}
			})
		})
	}
}

// In a synctest bubble an unanswered request advances the real client timers
// without sleeping or changing any production timeout.
func diagnosticPeer(t *testing.T, peer net.Conn, scenario string, hop int, cancel context.CancelFunc) {
	defer peer.Close()
	wire := conn.NewConn(bufio.NewReader(peer), peer)
	pings := 0
	for {
		req, err := wire.ReadRequest()
		if err != nil || req.Method == base.Teardown {
			return
		}
		if scenario == "cancel" {
			cancel()
			continue
		}
		if string(req.Method) == scenario || hop == 2 {
			continue
		}
		res := &base.Response{StatusCode: 200, Header: base.Header{"CSeq": req.Header["CSeq"]}}
		switch req.Method {
		case base.Options:
			if scenario != "keepalive_options" {
				res.Header["Public"] = base.HeaderValue{"GET_PARAMETER"}
			} else if req.Header["Session"] != nil {
				res.StatusCode, res.StatusMessage = 454, "fixture-secret"
			}
		case base.Describe:
			res.Header["Content-Type"] = base.HeaderValue{"application/sdp"}
			res.Body = []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=fixture-secret\r\nt=0 0\r\n" + sdpVideo)
			switch scenario {
			case "redirect_timeout", "redirect_denied":
				res.StatusCode, res.Body = 302, nil
				res.Header["Location"] = base.HeaderValue{"/FSWTVOD/fixture-secret"}
				if scenario == "redirect_denied" {
					res.Header["Location"] = base.HeaderValue{"rtsp://other.invalid/fixture-secret"}
				}
			case "bad_sdp":
				res.Body = []byte("fixture-secret")
			case "foreign_control":
				res.Body = append(res.Body, "a=control://other.invalid/fixture-secret\r\n"...)
			case "invalid_clock":
				res.Body = append(res.Body, "a=range:clock=fixture-secret\r\n"...)
			}
		case base.Setup:
			res.Header["Session"] = base.HeaderValue{"fixture-secret"}
			if strings.HasPrefix(scenario, "keepalive") {
				res.Header["Session"] = base.HeaderValue{"fixture-secret;timeout=1"}
			}
			res.Header["Transport"] = base.HeaderValue{"MP2T/TCP;unicast;interleaved=0-1"}
			if scenario == "bad_profile" {
				res.Header["Transport"] = base.HeaderValue{"fixture-secret;unicast"}
			} else if scenario == "multiple_profiles" {
				res.Header["Transport"] = base.HeaderValue{transportOffer}
			}
		case base.Play:
			if scenario == "play_rejected" {
				res.StatusCode = 454
			}
			if scenario == "play_range" {
				res.Header["Range"] = base.HeaderValue{"clock=20261219T010000Z-"}
			}
		case base.GetParameter:
			pings++
			if scenario == "keepalive" || (scenario == "keepalive_lost" && pings > 1) {
				continue
			}
			if scenario == "keepalive_rejected" {
				res.StatusCode, res.StatusMessage = 454, "fixture-secret"
			}
		}
		if err := wire.WriteResponse(res); err != nil {
			t.Error(err)
			return
		}
		if req.Method == base.GetParameter && scenario == "keepalive_ok" {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}
		if req.Method == base.Play {
			if scenario == "early_eof" {
				return
			}
			if scenario == "idle" || scenario == "cancel_during_cleanup" || strings.HasPrefix(scenario, "keepalive") {
				time.Sleep(15 * time.Millisecond)
				ts := &base.InterleavedFrame{Payload: make([]byte, 188)}
				ts.Payload[0] = 0x47
				if err := wire.WriteInterleavedFrame(ts, make([]byte, ts.MarshalSize())); err != nil {
					t.Error(err)
					return
				}
				if scenario == "cancel_during_cleanup" {
					// Hold the TEARDOWN write open past the 10s media timer.
					time.Sleep(10100 * time.Millisecond)
					cancel()
				}
			}
		}
	}
}
