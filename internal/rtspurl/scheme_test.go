package rtspurl

import (
	"testing"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
)

func TestNormalizeScheme(t *testing.T) {
	const tail = "User:PaSs@Media.invalid:8554/Live%2FHD?Sig=Ab+%2bc&next=RTSP://X"
	for _, tc := range []struct{ input, want string }{
		{"rtsp://", "rtsp://"},
		{"RTSP://", "rtsp://"},
		{"RtSpS://", "rtsps://"},
	} {
		got := NormalizeScheme(tc.input + tail)
		if got != tc.want+tail {
			t.Errorf("unexpected URL: %q", got)
		}
		if _, err := base.ParseURL(got); err != nil {
			t.Errorf("gortsplib rejected %s: %v", tc.input, err)
		}
	}
	for _, raw := range []string{"", "RTSP", "RTSP:/a", "rt\u017fp://host", "HTTP://host/RTSP://X", "/RTSP://X", "rtspx://X"} {
		if got := NormalizeScheme(raw); got != raw {
			t.Errorf("changed %q to %q", raw, got)
		}
	}
}

func TestNormalizeResponse(t *testing.T) {
	const tail = "Media.invalid/Live%2fHD?Sig=Ab%2BC"
	const other = "a=control:*\r\na=control:TrackID=1\na=info:RTSP://X\r\n"
	res := &base.Response{
		Header: base.Header{
			"Location":     {"RtSp://" + tail},
			"Content-Base": {"RTSPS://" + tail},
			"Content-Type": {"application/sdp; charset=utf-8"},
		},
		Body: []byte("a=control:RTSP://" + tail + "\r\n" + other + "a=control:rTsPs://" + tail),
	}
	NormalizeResponse(res)
	if res.Header["Location"][0] != "rtsp://"+tail || res.Header["Content-Base"][0] != "rtsps://"+tail {
		t.Fatalf("unexpected headers: %v", res.Header)
	}
	if string(res.Body) != "a=control:rtsp://"+tail+"\r\n"+other+"a=control:rtsps://"+tail {
		t.Fatalf("unexpected SDP: %q", res.Body)
	}
	res.Header = base.Header{"Content-Type": {"text/plain"}, "Location": {"/RTSP://X"}}
	res.Body = []byte("a=control:RTSP://X")
	NormalizeResponse(res)
	if string(res.Body) != "a=control:RTSP://X" || res.Header["Location"][0] != "/RTSP://X" {
		t.Fatal("changed a non-SDP body or relative URL")
	}
}
