package rtspreplay

import (
	"strings"
	"testing"
)

func TestReplayTCPSource(t *testing.T) {
	const root = "rtsp://example.invalid/a%2Fb"
	for _, tc := range []struct{ input, want string }{
		{"", "playseek=" + sdpSeek},
		{"a=1&sig=%2Ba%3d", "a=1&sig=%2Ba%3d&playseek=" + sdpSeek},
		{"a=1&playseek=old&sig=+%2f&playseek=old2", "a=1&playseek=" + sdpSeek + "&sig=+%2f"},
		{"play%73eek=old&demo=a+b", "playseek=" + sdpSeek + "&demo=a+b"},
	} {
		u, err := entryURL(root+"?"+tc.input, sdpSeek)
		if err != nil || u.String() != root+"?"+tc.want {
			t.Fatalf("entry %q: got %v (%v)", tc.input, u, err)
		}
	}
	for _, src := range []string{"", "http://example.invalid/", "rtsp://:554/path", "rtsp://user:pass@example.invalid/path", "rtsp://example.invalid:99999/", "rtsp://example.invalid/a b", root + "#secret"} {
		if ValidSource(src) {
			t.Errorf("invalid source accepted: %q", src)
		}
	}
	for _, seek := range []string{"", sdpSeek + "0", "20261219080000-20261219070100", "20261219070100-20261219070100", "20261219070100-20261232080000"} {
		if ValidSeek(seek) {
			t.Errorf("invalid seek accepted: %q", seek)
		}
	}
}

func TestReplayTCPScheme(t *testing.T) {
	const tail = "://Media.invalid:554/Live%2FHD?Sig=Ab%2bc&Token=RTSP://X"
	for _, scheme := range []string{"rtsp", "RTSP", "rTsP"} {
		u, err := entryURL(scheme+tail, sdpSeek)
		if err != nil || u.String() != "rtsp"+tail+"&playseek="+sdpSeek {
			t.Fatalf("unexpected entry for %s: %v (%v)", scheme, u, err)
		}
	}
	for _, src := range []string{"RTSPS" + tail, "RTSP://user:pass@example.invalid/Live", "RTSP://:554/Live"} {
		if ValidSource(src) {
			t.Errorf("invalid source accepted: %q", src)
		}
	}
}

func TestReplayTCPRedirectPolicy(t *testing.T) {
	entry, err := entryURL("rtsp://example.invalid/entry", sdpSeek)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{RedirectHosts: []string{"node.invalid:55554"}}
	for _, tc := range []struct {
		loc string
		ok  bool
	}{
		{"/next?new=a%2Bb%3D", true},
		{"rtsp://example.invalid:554/vod", true},
		{"rtsp://node.invalid:55554/new", true},
		{"rtsp://example.invalid:55554/vod", false},
		{"rtsp://node.invalid:55555/secret", false},
		{"rtsp://other.invalid/secret", false},
		{"rtsp://user:secret@example.invalid/vod", false},
		{"http://example.invalid/secret", false},
		{"", false},
	} {
		got, err := c.redirect(entry, entry, tc.loc)
		if (err == nil) != tc.ok || err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("Location %q: %v", tc.loc, err)
		}
		if err == nil && strings.HasPrefix(tc.loc, "/") && got.RequestURI() != tc.loc {
			t.Fatal("redirect query altered")
		}
	}
}

func TestReplayTCPRejectUnlistedRedirects(t *testing.T) {
	entry, err := entryURL("rtsp://example.invalid/entry", sdpSeek)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{RedirectHosts: []string{"192.0.2.2:554"}}
	for _, location := range []string{"/next", "rtsp://192.0.2.2/vod"} {
		if _, err := c.redirect(entry, entry, location); err != nil {
			t.Fatal(err)
		}
	}
	for _, location := range []string{"http://192.0.2.3/path", "rtsp://u:p@192.0.2.3/path", "rtsp://192.0.2.3:0/path", "rtsp://192.0.2.3/vod#fragment"} {
		if _, err := c.redirect(entry, entry, location); err == nil {
			t.Fatal("invalid target accepted")
		}
	}
	next, err := c.redirect(entry, entry, "rtsp://192.0.2.3/vod?sig=secret%2B")
	if next != nil || err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "192.0.2.3") {
		t.Fatal("expected a redacted rejection for an unlisted host")
	}
}

func TestReplayTCPAutomaticRedirectScope(t *testing.T) {
	entry, err := entryURL("rtsp://example.invalid/entry", sdpSeek)
	if err != nil {
		t.Fatal(err)
	}
	var checked int
	c := Client{RedirectAllowed: func(addr string) bool {
		checked++
		return addr == "192.0.2.8:554"
	}}
	for _, invalid := range []string{"http://192.0.2.8:554/test", "rtsp://user:secret@192.0.2.8/test", "rtsp://192.0.2.8/test#private"} {
		if _, err := c.redirect(entry, entry, invalid); err == nil {
			t.Fatal("invalid redirect accepted")
		}
	}
	if checked != 0 {
		t.Fatal("checked an invalid URL against the network rule")
	}
	const signed = "rtsp://192.0.2.8/path?sig=private%2B"
	if _, err := (Client{}).redirect(entry, entry, signed); err == nil {
		t.Fatal("automatic policy enabled without local configuration")
	}
	if next, err := c.redirect(entry, entry, signed); err != nil || next.String() != signed {
		t.Fatal("signed redirect rejected or modified")
	}
	if _, err := c.redirect(entry, entry, "rtsp://192.0.2.8:9000/path"); err == nil {
		t.Fatal("port outside the policy accepted")
	}
}
