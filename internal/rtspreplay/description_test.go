package rtspreplay

import (
	"errors"
	"strings"
	"testing"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
)

func TestReplayTCPLiveWindowMiss(t *testing.T) {
	const live = sdpOrigin + "/LIVE/id"
	const vod = sdpOrigin + "/FSWTVOD/id"
	const miss = "a=range:clock=20261219T001911Z-20261219T041911Z\r\n"
	const wide = "a=range:clock=20261218T220000Z-20261219T020000Z\r\n"
	for _, tc := range []struct {
		name, target, root, lines string
		liveMiss                  bool
	}{
		{"outside_session", live, live, miss + sdpVideo + wide, true},
		{"partial_end", live, live, sdpVideo + "a=range:clock=20261218T220000Z-20261218T235959Z\r\n", true},
		{"no_explicit_base", live, "", sdpVideo + miss, true},
		{"malformed_after_miss", live, live, miss + sdpVideo + "a=range:clock=bad-\r\n", false},
		{"untrusted_track", live, live, sdpVideo + miss + "a=control://other.invalid/track\r\n", false},
		{"vod_base", live, vod, sdpVideo + miss, false},
		{"vod_describe", vod, live, sdpVideo + miss, false},
		{"vod_aggregate", live, live, "a=control:/FSWTVOD/id\r\n" + sdpVideo + miss, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			final, err := base.ParseURL(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			res := &base.Response{
				Header: base.Header{"Content-Type": {"application/sdp"}},
				Body:   []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=stream\r\nt=0 0\r\n" + tc.lines),
			}
			if tc.root != "" {
				res.Header["Content-Base"] = base.HeaderValue{tc.root}
			}
			_, err = parsePresentation(final, res, sdpSeek, &clockGap{})
			if err == nil || errors.Is(err, errLiveWindowMiss) != tc.liveMiss {
				t.Fatalf("wrong LIVE window classification: %v", err)
			}
		})
	}
}

const (
	sdpOrigin = "rtsp://replay.invalid:55554"
	sdpSeek   = "20261219070100-20261219080000"
	sdpFinal  = sdpOrigin + "/final?playseek=" + sdpSeek + "&demo=a%2Bb%3D"
	sdpVideo  = "m=video 0 RTP/AVP 33\r\n"
)

func sdpControls(t *testing.T, contentBase, lines string) (*base.URL, *base.URL, error) {
	t.Helper()
	final, err := base.ParseURL(sdpFinal)
	if err != nil {
		t.Fatal(err)
	}
	res := &base.Response{
		StatusCode: base.StatusOK,
		Header:     base.Header{"Content-Type": {"application/sdp; charset=utf-8"}},
		Body:       []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=Replay\r\nt=0 0\r\n" + lines),
	}
	if contentBase != "" {
		res.Header["Content-Base"] = base.HeaderValue{contentBase}
	}
	p, err := parsePresentation(final, res, sdpSeek, &clockGap{})
	if err != nil {
		return nil, nil, err
	}
	return p.aggregate, p.track, nil
}

func TestReplayTCPControlURLs(t *testing.T) {
	const query = "?z=a%2Bb%3D&key=x+y&x=%2f"
	const root = sdpOrigin + "/vod%2Fid"
	const play = sdpOrigin + "/play?new=1"
	const track = "a=control:trackID=1\r\n"
	for _, tc := range []struct {
		name, contentBase, lines, aggregate, media string
	}{
		{"final", "", sdpVideo, sdpFinal, sdpFinal},
		{"star", root + query, "a=control:*\r\n" + sdpVideo + "a=control:*\r\n", root + query, root + query},
		{"relative", root + query, sdpVideo + track, root + query, root + "/trackID=1" + query},
		{"rooted_base", "/vod/", sdpVideo + track, sdpOrigin + "/vod/", sdpOrigin + "/vod/trackID=1"},
		{"absolute", root + query, sdpVideo + "a=control:" + play + "\r\n", root + query, play},
		{"aggregate", root, "a=control:" + play + "\r\n" + sdpVideo, play, play},
		{"separate", root, "a=control:" + play + "\r\n" + sdpVideo + track, play, root + "/trackID=1"},
		{"video_only", root, "m=audio 0 RTP/AVP 0\r\na=control:audio\r\n" + sdpVideo + track, root, root + "/trackID=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aggregate, media, err := sdpControls(t, tc.contentBase, tc.lines)
			if err != nil {
				t.Fatal(err)
			}
			if aggregate.String() != tc.aggregate || media.String() != tc.media {
				t.Fatalf("PLAY %s, SETUP %s, want %s and %s", aggregate, media, tc.aggregate, tc.media)
			}
		})
	}
}

func TestReplayTCPInvalidDescription(t *testing.T) {
	for _, tc := range []struct{ name, contentBase, lines string }{
		{"malformed", "", "m=secret\r\n"},
		{"no_transport_stream", "", "m=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\n"},
		{"audio_only", "", "m=audio 0 RTP/AVP 33\r\n"},
		{"foreign_base", "rtsp://other.invalid/secret", sdpVideo},
		{"foreign_aggregate", "", "a=control:rtsp://other.invalid/secret\r\n" + sdpVideo},
		{"foreign_track", "", sdpVideo + "a=control://other.invalid/secret\r\n"},
		{"wrong_port", "", sdpVideo + "a=control:rtsp://replay.invalid:1234/secret\r\n"},
		{"unsafe_scheme", "", sdpVideo + "a=control:http://replay.invalid:55554/secret\r\n"},
		{"credentials", "", sdpVideo + "a=control:rtsp://user:secret@replay.invalid:55554/track\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := sdpControls(t, tc.contentBase, tc.lines)
			if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "demo=") {
				t.Fatalf("expected sanitized error, got %v", err)
			}
		})
	}
}

func TestReplayTCPClockWindow(t *testing.T) {
	// The requested 07:01–08:00 in Shanghai crosses a UTC date boundary.
	const exact = "a=range:clock=20261218T230100Z-20261219T000000Z\r\n"
	const late = "a=range:clock=20261219T001911Z-20261219T041911Z\r\n"
	const npt = "a=range:npt=0.000-3540.000\r\n"
	for _, tc := range []struct {
		name, lines string
		ok          bool
	}{
		{"exact", exact + sdpVideo, true},
		{"open_end", sdpVideo + "a=range:clock=20261218T220000.000Z-\r\n", true},
		{"relative_only", sdpVideo + npt, true},
		{"outside_session", late + sdpVideo + npt, false},
		{"outside_media", exact + sdpVideo + late, false},
		{"partial_start", sdpVideo + "a=range:clock=20261218T230101Z-\r\n", false},
		{"partial_end", sdpVideo + "a=range:clock=20261218T220000Z-20261218T235959Z\r\n", false},
		{"malformed", sdpVideo + "a=range:clock=invalid-\r\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := sdpControls(t, "", tc.lines)
			if (err == nil) != tc.ok {
				t.Fatalf("want accepted=%v, got error %v", tc.ok, err)
			}
		})
	}
}

func TestReplayTCPClockGaps(t *testing.T) {
	var gap clockGap
	// NPT alone supplies no clock. Covered and unmeasured cannot both be 0.
	if _, err := coveredClock("npt=0-3540", sdpSeek, &gap); err != nil || gap.checked {
		t.Fatal("unexpected absolute window")
	}
	if _, err := coveredClock("clock=20261218T230100Z-", sdpSeek, &gap); err != nil || !gap.checked || gap.head != 0 || gap.tail != 0 {
		t.Fatal("open window should cover the interval")
	}
	for _, clock := range []string{"clock=20261218T230101.500Z-", "clock=20261218T230101Z-20261218T235953Z"} {
		if _, err := coveredClock(clock, sdpSeek, &gap); !errors.Is(err, errClockCoverage) {
			t.Fatal("partial clock accepted")
		}
	}
	if gap.head != 2 || gap.tail != 7 {
		t.Fatalf("want largest per-edge gaps rounded up, got %+v", gap)
	}
}

func TestReplayTCPLiveClock(t *testing.T) {
	const live = sdpOrigin + "/LIVE/id?playseek=" + sdpSeek
	const wide = "a=range:clock=20261218T220000Z-20261219T020000Z\r\n"
	const outside = "a=range:clock=20261219T001911Z-20261219T041911Z\r\n"
	const exact = "clock=20261218T230100Z-20261219T000000Z"
	final, err := base.ParseURL(live)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, contentBase, lines string
		send, invalid            bool
	}{
		{"live", live, sdpVideo + wide, true, false},
		{"session_clock_no_base", "", wide + sdpVideo, true, false},
		{"mixed_case", sdpOrigin + "/path/Live/id", sdpVideo + wide, true, false},
		{"entry_base", sdpOrigin + "/SHDXFH_live/LIVE/id", sdpVideo + wide, false, false},
		{"vod_base", sdpOrigin + "/FSWTVOD/id", sdpVideo + wide, false, false},
		{"vod_play", live, "a=control:/FSWTVOD/id\r\n" + wide + sdpVideo, false, false},
		{"open_end", live, sdpVideo + "a=range:clock=20261218T220000Z-\r\n", true, false},
		{"media_exact", live, sdpVideo + "a=range:" + exact + "\r\n", true, false},
		{"both", live, wide + sdpVideo + "a=range:" + exact + "\r\n", true, false},
		{"no_clock", live, sdpVideo, false, false},
		{"wrong_track", live, "m=audio 0 RTP/AVP 0\r\n" + wide + sdpVideo, false, false},
		{"malformed", live, sdpVideo + "a=range:clock=bad-\r\n", false, true},
		{"outside", live, sdpVideo + outside, false, true},
		{"other_constraint", live, wide + sdpVideo + outside, false, true},
		{"foreign_track", live, wide + sdpVideo + "a=control://other.invalid/track\r\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &base.Response{
				Header: base.Header{"Content-Type": {"application/sdp"}},
				Body:   []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=stream\r\nt=0 0\r\n" + tc.lines),
			}
			if tc.contentBase != "" {
				res.Header["Content-Base"] = base.HeaderValue{tc.contentBase}
			}
			p, err := parsePresentation(final, res, sdpSeek, &clockGap{})
			if (err != nil) != tc.invalid {
				t.Fatalf("want invalid=%t, got %v", tc.invalid, err)
			}
			if err != nil {
				return
			}
			if tc.send && single(p.playRange) != exact || !tc.send && len(p.playRange) != 0 {
				t.Fatalf("want clock=%t across UTC midnight, got %q", tc.send, p.playRange)
			}
		})
	}
}
