package rtspreplay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/bluenviron/gortsplib/v5/pkg/base"
)

// Diagnostics belongs to one Play call. Only the control goroutine updates it.
// Never retain a URL, header, session ID, arbitrary error or media buffer here.
type Diagnostics struct {
	stage, reason, transport       string
	options, describe, setup, play operation
	stats                          hopStats
}

// Reset the previous hop's responses before dialing a redirected target.
func (d *Diagnostics) beginHop(target *base.URL, redirects int) {
	*d = Diagnostics{stage: "dial", transport: "na"}
	d.stats.begin(target, redirects)
}

type operation struct {
	status string
	timing stageTiming
}

// Only methods sent during the handshake have their own status. Keepalives
// use a separate path and cannot overwrite the initial OPTIONS result.
func (d *Diagnostics) beginControl(method base.Method) *operation {
	var op *operation
	switch method {
	case base.Options:
		d.stage, op = "options", &d.options
	case base.Describe:
		d.stage, op = "describe", &d.describe
	case base.Setup:
		d.stage, op = "setup", &d.setup
	case base.Play:
		d.stage, op = "play", &d.play
	default:
		d.stage, op = "control", &operation{}
	}
	op.status = "none"
	op.timing.begin()
	return op
}

func (op *operation) finish(res *base.Response) {
	op.timing.finish()
	if res == nil {
		return
	}
	op.status = "invalid"
	if res.StatusCode >= 100 && res.StatusCode <= 999 {
		op.status = strconv.Itoa(int(res.StatusCode))
	}
}

func (op operation) response() string {
	if op.status == "" {
		return "na"
	}
	return op.status
}

// Only return known labels. In particular, never echo parameters from an
// unsupported or malformed Transport response.
func transportLabel(value string) string {
	if value == "" {
		return "none"
	}
	if strings.Contains(value, ",") {
		return "other"
	}
	profile, _, _ := strings.Cut(value, ";")
	switch strings.ToUpper(strings.TrimSpace(profile)) {
	case "MP2T/TCP":
		return "mp2t_tcp"
	case "MP2T/RTP/TCP":
		return "mp2t_rtp_tcp"
	case "RTP/AVP/TCP":
		return "rtp_avp_tcp"
	case "MP2T/UDP", "MP2T/RTP/UDP", "RTP/AVP/UDP", "RTP/AVP":
		return "udp"
	default:
		return "other"
	}
}

func cancelReason(ctx context.Context) string {
	switch ctx.Err() {
	case context.Canceled:
		return "client_cancel"
	case context.DeadlineExceeded:
		return "client_deadline"
	default:
		return "unknown"
	}
}

func ioReason(ctx context.Context, err error, fallback string) string {
	if ctx.Err() != nil {
		return cancelReason(ctx)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	return fallback
}

func readReason(ctx context.Context, err error) string {
	if errors.Is(err, io.EOF) {
		return "upstream_eof"
	}
	return ioReason(ctx, err, "upstream_read")
}

func (d *Diagnostics) descriptionFailure(err error) {
	switch {
	case errors.Is(err, errLiveWindowMiss):
		d.reason = "live_window_miss"
	case errors.Is(err, errClockCoverage):
		d.reason = "clock_window_miss"
	case errors.Is(err, errUntrustedControl):
		d.reason = "untrusted_control"
	case errors.Is(err, errInvalidControl):
		d.reason = "invalid_control"
	case errors.Is(err, errInvalidClock):
		d.reason = "invalid_clock"
	case errors.Is(err, errMissingTrack):
		d.reason = "missing_ts_track"
	default:
		d.reason = "invalid_sdp"
	}
}

// String is the sole serialization boundary for RTSP diagnostics.
func (d Diagnostics) String() string {
	return fmt.Sprintf("stage=%s reason=%s options_status=%s describe_status=%s setup_status=%s transport=%s play_status=%s %s",
		d.stage, d.reason, d.options.response(), d.describe.response(), d.setup.response(), d.transport, d.play.response(), d.statistics())
}
