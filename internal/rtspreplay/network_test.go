package rtspreplay

import (
	"strings"
	"testing"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
)

func TestReplayTCPRedirectNetworkRules(t *testing.T) {
	networks, err := ParseRedirectNetworks([]string{
		"192.0.2.0/25:554,55554",
		"192.0.2.64/26:8554",
		"198.51.100.2/32:1,65535",
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := entryURL("rtsp://origin.invalid/entry", sdpSeek)
	if err != nil {
		t.Fatal(err)
	}
	client := Client{RedirectAllowed: networks.Allows, RedirectHosts: []string{"edge.invalid:8554"}}
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"192.0.2.1", true}, // omitted RTSP port defaults to 554
		{"192.0.2.127:55554", true},
		{"192.0.2.128:554", false},
		{"192.0.2.63:8554", false},
		{"192.0.2.64:8554", true},
		{"192.0.2.64:554", true},
		{"198.51.100.2:1", true},
		{"198.51.100.2:65535", true},
		{"198.51.100.2", false},
		{"198.51.100.3:65535", false},
		{"192.0.2.64:65535", false},
		{"192.0.2.64.invalid:554", false},
		{"192.0.2.64.:554", false},
		{"[::ffff:192.0.2.64]:554", false},
		{"[2001:db8::1]:554", false},
		{"edge.invalid:8554", true},
		{"edge.invalid:554", false},
		{"origin.invalid", true},
	} {
		location := "rtsp://" + tc.host + "/vod?sig=private%2B%3D&b=a+b"
		next, err := client.redirect(entry, entry, location)
		if tc.want {
			if err != nil || next.String() != location {
				t.Errorf("valid redirect rejected or altered for %s", tc.host)
			}
		} else if err == nil || next != nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), tc.host) {
			t.Errorf("expected redacted rejection for %s", tc.host)
		}
	}

	// An approved redirect cannot relax the final session's SDP origin.
	final, err := client.redirect(entry, entry, "rtsp://192.0.2.1/final")
	if err != nil {
		t.Fatal(err)
	}
	const other = "rtsp://192.0.2.2/vod"
	for _, control := range []string{"", "a=control:" + other + "\r\n"} {
		res := &base.Response{
			Header: base.Header{"Content-Type": {"application/sdp"}},
			Body:   []byte("v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=Replay\r\nt=0 0\r\n" + sdpVideo + control),
		}
		if control == "" {
			res.Header["Content-Base"] = base.HeaderValue{other}
		}
		if _, err := parsePresentation(final, res, sdpSeek, &clockGap{}); err == nil {
			t.Error("redirect rule extended to a cross-origin control target")
		}
	}
}

func TestReplayTCPInvalidRedirectNetworks(t *testing.T) {
	empty, err := ParseRedirectNetworks(nil)
	if err != nil || empty.Allows("192.0.2.1:554") {
		t.Fatal("missing rules must not add any permissions")
	}
	for _, bad := range []string{
		"", "*:554", "0.0.0.0/0:554", "192.0.2.1:554", "192.0.2.1/24:554",
		"192.0.2.0/33:554", "2001:db8::/64:554", "private.invalid/24:554",
		"192.0.2.0/24", "192.0.2.0/24:", "192.0.2.0/24:*", "192.0.2.0/24:1-65535",
		"192.0.2.0/24:0", "192.0.2.0/24:65536", "192.0.2.0/24:554,0554",
		"192.0.2.0/24:554,", "192.0.2.0/24:554,,55554", "192.0.2.0/24:554, 55554",
	} {
		networks, err := ParseRedirectNetworks([]string{"198.51.100.0/24:554", bad})
		if err == nil || networks.Allows("198.51.100.1:554") || strings.Contains(err.Error(), "192.0.2.") || strings.Contains(err.Error(), "private") {
			t.Errorf("expected complete rejection without revealing rule %q", bad)
		}
	}
}
