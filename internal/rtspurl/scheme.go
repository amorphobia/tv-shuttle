// Package rtspurl adapts case-insensitive RTSP schemes for gortsplib.
package rtspurl

import (
	"bytes"
	"strings"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
)

// Match the entire ASCII prefix, including ://, before replacing any bytes.
func lowerPrefix(raw string) string {
	for _, prefix := range []string{"rtsp://", "rtsps://"} {
		if len(raw) >= len(prefix) && strings.EqualFold(raw[:len(prefix)], prefix) {
			return prefix
		}
	}
	return ""
}

// NormalizeScheme leaves credentials, escaped paths and signed queries intact.
func NormalizeScheme(raw string) string {
	prefix := lowerPrefix(raw)
	if prefix == "" || strings.HasPrefix(raw, prefix) {
		return raw
	}
	return prefix + raw[len(prefix):]
}

// NormalizeResponse runs before gortsplib parses redirects and SDP control URLs.
func NormalizeResponse(res *base.Response) {
	for _, name := range []string{"Location", "Content-Base"} {
		if values := res.Header[name]; len(values) == 1 {
			values[0] = NormalizeScheme(values[0])
		}
	}
	ct := res.Header["Content-Type"]
	if len(ct) != 1 {
		return
	}
	mediaType, _, _ := strings.Cut(ct[0], ";")
	if !strings.EqualFold(strings.TrimSpace(mediaType), "application/sdp") {
		return
	}
	// Only overwrite the scheme in place, preserving line endings and Content-Length.
	for line := range bytes.Lines(res.Body) {
		if value, ok := bytes.CutPrefix(line, []byte("a=control:")); ok {
			copy(value, lowerPrefix(string(value)))
		}
	}
}
