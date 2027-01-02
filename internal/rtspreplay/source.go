package rtspreplay

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"

	"github.com/amorphobia/tv-shuttle/internal/rtspurl"
)

var (
	shanghai          = time.FixedZone("UTC+8", 8*60*60)
	errSeek           = errors.New("invalid playseek")
	errRedirectDenied = errors.New("RTSP redirect outside allowed hosts")
)

func parseSeek(seek string) (time.Time, time.Time, error) {
	const layout = "20060102150405"
	if len(seek) != 29 || seek[14] != '-' {
		return time.Time{}, time.Time{}, errSeek
	}
	start, e1 := time.ParseInLocation(layout, seek[:14], shanghai)
	end, e2 := time.ParseInLocation(layout, seek[15:], shanghai)
	if e1 != nil || e2 != nil || !start.Before(end) {
		return time.Time{}, time.Time{}, errSeek
	}
	return start, end, nil
}

// ValidSeek checks the local wall-clock interval supplied by the subscription.
func ValidSeek(seek string) bool {
	_, _, err := parseSeek(seek)
	return err == nil
}

func address(u *base.URL) string {
	port := u.Port()
	if port == "" {
		port = "554"
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func validTarget(u *base.URL) bool {
	if u == nil || u.Scheme != "rtsp" || u.Hostname() == "" || u.User != nil ||
		u.Fragment != "" || u.Opaque != "" || strings.HasSuffix(u.Host, ":") ||
		strings.ContainsAny(u.RawQuery, " \t\r\n") {
		return false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		return err == nil && n > 0
	}
	return true
}

func sameOrigin(a, b *base.URL) bool {
	return validTarget(a) && validTarget(b) && strings.EqualFold(address(a), address(b))
}

// ValidSource validates a trusted catalog entry without exposing it in errors.
func ValidSource(raw string) bool {
	return parseSource(raw) != nil
}

func parseSource(raw string) *base.URL {
	u, err := base.ParseURL(rtspurl.NormalizeScheme(raw))
	if err != nil || strings.ContainsAny(raw, " \t#") || !validTarget(u) {
		return nil
	}
	return u
}

// Only touch playseek. Re-encoding the other parameters can break signatures.
func entryURL(source, seek string) (*base.URL, error) {
	if !ValidSeek(seek) {
		return nil, errSeek
	}
	u := parseSource(source)
	if u == nil {
		return nil, errors.New("invalid replay source")
	}
	var fields []string
	found := false
	if u.RawQuery != "" {
		for part := range strings.SplitSeq(u.RawQuery, "&") {
			key, _, _ := strings.Cut(part, "=")
			name, err := url.QueryUnescape(key)
			if err == nil && strings.EqualFold(name, "playseek") {
				if found {
					continue
				}
				found = true
				part = "playseek=" + seek
			}
			fields = append(fields, part)
		}
	}
	if !found {
		fields = append(fields, "playseek="+seek)
	}
	u.RawQuery = strings.Join(fields, "&")
	return u, nil
}

func (c Client) redirect(entry, current *base.URL, location string) (*base.URL, error) {
	ref, err := url.Parse(location)
	if err != nil || location == "" || strings.ContainsAny(location, " \t#") {
		return nil, errors.New("invalid RTSP redirect")
	}
	next := (*base.URL)((*url.URL)(current).ResolveReference(ref))
	if sameOrigin(entry, next) {
		return next, nil
	}
	if validTarget(next) {
		addr := address(next)
		for _, host := range c.RedirectHosts {
			if strings.EqualFold(addr, host) {
				return next, nil
			}
		}
		if c.RedirectAllowed != nil && c.RedirectAllowed(addr) {
			return next, nil
		}
	}
	return nil, errRedirectDenied
}
