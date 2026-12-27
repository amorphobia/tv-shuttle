package rtspreplay

import (
	"bytes"
	"strings"
	"testing"
)

func TestReplayTCPPayload(t *testing.T) {
	null := bytes.Repeat([]byte{0xff}, 188)
	copy(null, []byte{0x47, 0x1f, 0xff, 0x10})
	ts := bytes.Repeat(null, 7)
	ts[1], ts[2] = 1, 0
	ts[len(ts)-1] = 0

	// Construct wire bytes independently of the decoder. SSRC is zero.
	rtp := func(flags, pt byte, extra, data []byte) []byte {
		h := make([]byte, 12)
		h[0], h[1] = flags, pt
		return append(append(h, extra...), data...)
	}
	ext := []byte{0x40, 0, 0, 3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	csrcExt := append([]byte{0, 0, 0, 1, 0, 0, 0, 2}, ext...)
	padded := append(rtp(0xb2, 0x80|33, csrcExt, ts), 0, 0, 0, 4)
	bad := bytes.Clone(ts)
	bad[188] = 0
	for _, tc := range []struct {
		name        string
		frame, want []byte
	}{
		{"raw", ts, ts},
		{"null", null, null},
		{"rtp", rtp(0x80, 33, nil, ts), ts},
		{"extension", rtp(0x90, 33, ext, ts), ts},
		{"csrc_extension_marker_padding", padded, ts},
		{"empty", nil, nil},
		{"partial_ts", ts[:187], nil},
		{"bad_sync", bad, nil},
		{"bad_rtp_sync", rtp(0x80, 33, nil, bad), nil},
		{"short_header", []byte{0x80, 33}, nil},
		{"wrong_version", rtp(0x40, 33, nil, ts), nil},
		{"wrong_type", rtp(0x80, 34, nil, ts), nil},
		{"rtcp", rtp(0x80, 201, nil, ts), nil},
		{"empty_rtp", rtp(0x80, 33, nil, nil), nil},
		{"short_extension", rtp(0x90, 33, ext[:8], nil), nil},
		{"zero_padding", rtp(0xa0, 33, nil, ts), nil},
		{"oversize_padding", rtp(0xa0, 33, nil, []byte{9}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tsPayload(tc.frame)
			if (tc.want == nil && got != nil) || !bytes.Equal(got, tc.want) {
				t.Fatalf("TS differs (got %d bytes, want %d)", len(got), len(tc.want))
			}
		})
	}
}

func TestReplayTCPTransport(t *testing.T) {
	const offer = "MP2T/RTP/TCP;unicast;interleaved=0-1,MP2T/TCP;unicast;interleaved=0-1,RTP/AVP/TCP;unicast;interleaved=0-1"
	if strings.ReplaceAll(transportOffer, ", ", ",") != offer {
		t.Fatalf("unexpected Transport offer %q", transportOffer)
	}
	for _, tc := range []struct {
		value string
		want  int
	}{
		{"MP2T/TCP;unicast;interleaved=0-1;ssrc=1234abcd;mode=\"PLAY\"", 0},
		{"MP2T/RTP/TCP;unicast;interleaved=4-5", 4},
		{"rtp/avp/tcp; Unicast; Interleaved = 254-255; mode=play", 254},
		{"", -1},
		{offer, -1},
		{"MP2T/RTP/UDP;unicast;client_port=4000-4001", -1},
		{"RTP/AVP/TCP;multicast;interleaved=0-1", -1},
		{"MP2T/TCP;interleaved=0-1;mode=RECORD", -1},
		{"MP2T/TCP;unicast", -1},
		{"MP2T/TCP;interleaved=0-1;interleaved=2-3", -1},
		{"MP2T/TCP;interleaved=4", -1},
		{"MP2T/TCP;interleaved=4-6", -1},
		{"MP2T/TCP;interleaved=255-256", -1},
		{"MP2T/TCP;interleaved=-1-0", -1},
		{"MP2T/TCP;interleaved=0-1;private=synthetic,RTP/AVP/TCP", -1},
		{"unknown;private=synthetic;interleaved=0-1", -1},
	} {
		channel, err := mediaChannel(tc.value)
		if tc.want < 0 {
			if err == nil || strings.Contains(err.Error(), "synthetic") {
				t.Errorf("expected sanitized rejection for %q, got %v", tc.value, err)
			}
		} else if err != nil || channel != tc.want {
			t.Errorf("mediaChannel(%q) = %d, %v, want %d", tc.value, channel, err, tc.want)
		}
	}
}
