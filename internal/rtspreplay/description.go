package rtspreplay

import (
	"errors"
	"mime"
	"net/url"
	"slices"
	"strings"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/headers"
	"github.com/bluenviron/gortsplib/v5/pkg/sdpunmarshaler"
)

type presentation struct {
	aggregate, track *base.URL
	playRange        base.HeaderValue // nil leaves the first PLAY unchanged
}

var (
	errLiveWindowMiss   = errors.New("RTSP LIVE clock range does not cover requested programme")
	errClockCoverage    = errors.New("RTSP clock range does not cover requested programme")
	errInvalidClock     = errors.New("invalid RTSP clock range")
	errInvalidControl   = errors.New("invalid RTSP control URL")
	errUntrustedControl = errors.New("RTSP control URL outside session origin")
	errMissingTrack     = errors.New("missing MPEG-TS video track")
)

// Only the first recognized path segment identifies the route. In particular,
// the SHDXFH_LIVE entry is distinct from a final LIVE presentation.
func routeMarker(path string) string {
	for segment := range strings.SplitSeq(path, "/") {
		switch name := strings.ToUpper(segment); name {
		case "SHDXFH_LIVE", "FSWTVOD", "LIVE", "VOD":
			return name
		}
	}
	return ""
}

func parsePresentation(final *base.URL, res *base.Response, seek string, gap *clockGap) (*presentation, error) {
	ct := res.Header["Content-Type"]
	if len(ct) != 1 {
		return nil, errors.New("invalid DESCRIBE content type")
	}
	if kind, _, err := mime.ParseMediaType(ct[0]); err != nil || kind != "application/sdp" {
		return nil, errors.New("expected SDP")
	}
	desc, err := sdpunmarshaler.Unmarshal(res.Body)
	if err != nil {
		return nil, errors.New("invalid SDP")
	}
	root := final
	if cb, ok := res.Header["Content-Base"]; ok {
		if len(cb) != 1 || cb[0] == "" {
			return nil, errInvalidControl
		}
		root, err = resolveControl(final, cb[0])
		if err != nil {
			return nil, err
		}
	}
	sessionControl, _ := desc.Attribute("control")
	aggregate, err := resolveControl(root, sessionControl)
	if err != nil {
		return nil, err
	}
	for _, media := range desc.MediaDescriptions {
		name := media.MediaName
		if name.Media != "video" || !slices.Contains(name.Formats, "33") {
			continue
		}
		switch strings.Join(name.Protos, "/") {
		case "RTP/AVP", "RTP/AVP/TCP", "MP2T/TCP", "MP2T/RTP/TCP":
		default:
			continue
		}

		// A relative NPT duration cannot establish the programme's wall clock.
		// Both session and media clock constraints must cover the entire request.
		var clock *headers.RangeUTC
		missed := false
		for _, attr := range slices.Concat(desc.Attributes, media.Attributes) {
			if attr.Key == "range" {
				requested, err := coveredClock(attr.Value, seek, gap)
				if errors.Is(err, errClockCoverage) {
					// Still reject malformed ranges and foreign control URLs first.
					missed = true
					continue
				}
				if err != nil {
					return nil, err
				}
				if requested != nil {
					clock = requested
				}
			}
		}
		p := &presentation{aggregate: aggregate, track: aggregate}
		if control, _ := media.Attribute("control"); control != "" && control != "*" {
			// Both control attributes refer to the presentation base independently.
			p.track, err = resolveControl(root, control)
			if err != nil {
				return nil, err
			}
		}
		// A LIVE window can expose hours of media. Seek only within the final
		// presentation, never based on an entry marker or a relative duration.
		play := routeMarker(aggregate.Path)
		live := routeMarker(final.Path) == "LIVE" && routeMarker(root.Path) == "LIVE" &&
			play != "FSWTVOD" && play != "VOD"
		if missed {
			if live {
				return nil, errLiveWindowMiss
			}
			return nil, errClockCoverage
		}
		if live && clock != nil {
			p.playRange = (headers.Range{Value: clock}).Marshal()
		}
		return p, nil
	}
	return nil, errMissingTrack
}

// coveredClock returns the requested interval in UTC only for a clock range
// that covers it. A relative range does not establish a wall-clock position.
func coveredClock(value, seek string, gap *clockGap) (*headers.RangeUTC, error) {
	unit, bounds, _ := strings.Cut(value, "=")
	if !strings.EqualFold(strings.TrimSpace(unit), "clock") {
		return nil, nil
	}
	var r headers.Range
	if err := r.Unmarshal(base.HeaderValue{"clock=" + strings.TrimSpace(bounds)}); err != nil {
		return nil, errInvalidClock
	}
	window, ok := r.Value.(*headers.RangeUTC)
	start, end, err := parseSeek(seek)
	if !ok || err != nil || (window.End != nil && !window.End.After(window.Start)) {
		return nil, errInvalidClock
	}
	gap.observe(window, start, end)
	if start.Before(window.Start) || (window.End != nil && end.After(*window.End)) {
		return nil, errClockCoverage
	}
	// The RangeUTC marshaler formats the supplied wall time with a literal Z.
	end = end.UTC()
	return &headers.RangeUTC{Start: start.UTC(), End: &end}, nil
}

func resolveControl(parent *base.URL, value string) (*base.URL, error) {
	if value == "" || value == "*" {
		return parent, nil
	}
	ref, err := url.Parse(value)
	if err != nil || ref.Opaque != "" || ref.Fragment != "" || strings.ContainsAny(value, " \t") {
		return nil, errInvalidControl
	}
	root := url.URL(*parent)
	if !ref.IsAbs() && ref.Host == "" && ref.Path != "" && !strings.HasPrefix(ref.EscapedPath(), "/") {
		// Append a relative track to the path, never to a signed query string.
		// Keep escaped slashes in the presentation identifier intact.
		if !strings.HasSuffix(root.EscapedPath(), "/") {
			root.Path += "/"
			if root.RawPath != "" {
				root.RawPath += "/"
			}
		}
		if ref.RawQuery == "" && !ref.ForceQuery {
			ref.RawQuery = root.RawQuery
		}
	}
	target := (*base.URL)(root.ResolveReference(ref))
	if !sameOrigin(parent, target) {
		return nil, errUntrustedControl
	}
	return target, nil
}
