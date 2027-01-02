package rtspreplay

import (
	"cmp"
	"fmt"
	"strconv"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/headers"
)

// Keep investigation metrics separate from protocol decisions and retain
// only the last attempted hop, including a hop that failed to connect.
type hopStats struct {
	redirects            int
	node                 string
	dial                 stageTiming
	gap                  clockGap
	invalidBeforeFirstTS string
	keepaliveStatus      string
}

func (s *hopStats) begin(target *base.URL, redirects int) {
	s.redirects = redirects
	switch marker := routeMarker(target.Path); marker {
	case "LIVE", "FSWTVOD":
		s.node = marker
	default:
		s.node = "other"
	}
	s.dial.begin()
}

type stageTiming struct {
	started time.Time
	elapsed time.Duration
}

func (t *stageTiming) begin()  { t.started = time.Now() }
func (t *stageTiming) finish() { t.elapsed = time.Since(t.started) }

func (t stageTiming) ms() string {
	if t.started.IsZero() {
		return "na"
	}
	return strconv.FormatInt(t.elapsed.Milliseconds(), 10)
}

// Merge session and media constraints independently at each edge. Count
// missing programme seconds, capped at its duration even for disjoint windows.
type clockGap struct {
	checked    bool
	head, tail int64
}

func (g *clockGap) observe(window *headers.RangeUTC, start, end time.Time) {
	seconds := func(delta time.Duration) int64 {
		// Round partial seconds up without overflowing a saturated duration.
		delta = min(delta, end.Sub(start))
		if delta <= 0 {
			return 0
		}
		return int64((delta-1)/time.Second) + 1
	}
	g.checked = true
	g.head = max(g.head, seconds(window.Start.Sub(start)))
	if window.End != nil {
		g.tail = max(g.tail, seconds(end.Sub(*window.End)))
	}
}

func (d *Diagnostics) statistics() string {
	s := &d.stats
	head, tail := "na", "na"
	if s.gap.checked {
		head, tail = strconv.FormatInt(s.gap.head, 10), strconv.FormatInt(s.gap.tail, 10)
	}
	return fmt.Sprintf("redirects=%d node=%s dial_ms=%s options_ms=%s describe_ms=%s setup_ms=%s play_ms=%s missing_head_s=%s missing_tail_s=%s invalid_before_first_ts=%s keepalive_status=%s",
		s.redirects, cmp.Or(s.node, "na"), s.dial.ms(), d.options.timing.ms(), d.describe.timing.ms(), d.setup.timing.ms(), d.play.timing.ms(),
		head, tail, cmp.Or(s.invalidBeforeFirstTS, "na"), cmp.Or(s.keepaliveStatus, "na"))
}
