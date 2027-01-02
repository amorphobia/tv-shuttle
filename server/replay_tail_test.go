package server_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/tv-shuttle/logger"
	"github.com/amorphobia/tv-shuttle/monitor"
)

// A one-frame response has a media deadline, a clear after Flush, then
// a fresh deadline for net/http's terminating chunk.
type replayTailProbe struct {
	shortReplayDeadline
	cleared time.Time
	onTail  func(time.Time, time.Time)
}

func (w *replayTailProbe) SetWriteDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		w.cleared = time.Now()
	} else if !w.cleared.IsZero() {
		w.onTail(w.cleared, deadline)
	}
	return w.shortReplayDeadline.SetWriteDeadline(deadline)
}

func TestReplayTCPFinalDeadlineAfterSummary(t *testing.T) {
	l, root := replayListener(t)
	mux := replayMux(t, root)
	if !logger.IsEnabled() {
		logger.SetupLogger(logger.LogConfig{Enabled: true})
		t.Cleanup(func() { logger.SetupLogger(logger.LogConfig{}) })
	}
	lines, stop := logger.Subscribe()
	t.Cleanup(stop)
	before := monitor.ActiveClients.Count()
	var tails, summaries int
	// LogPrintf delivers to subscribers only after its synchronous write.
	// Check the order directly, without depending on the speed of the sink.
	drain := func() {
		for len(lines) > 0 {
			if strings.Contains(<-lines, "event=rtsp_replay_end ") {
				summaries++
			}
		}
	}
	done := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		probe := &replayTailProbe{shortReplayDeadline: shortReplayDeadline{w}}
		probe.onTail = func(cleared, deadline time.Time) {
			tails++
			drain()
			if summaries != 1 || monitor.ActiveClients.Count() != before {
				t.Error("tail deadline set before summary and unregister completed")
			}
			if deadline.Before(cleared.Add(10 * time.Second)) {
				t.Error("tail deadline calculated before media flush")
			}
		}
		mux.ServeHTTP(probe, r)
	}))
	t.Cleanup(s.Close)
	body := startReplay(t, s)
	p := replayHandshake(t, l, root, "MP2T/TCP")
	data := replayTS(7)
	p.play(t, root, 200, frame(t, 4, data))
	if !bytes.Equal(nextReplay(t, body, 200), data) {
		t.Fatal("first TS was not flushed")
	}
	if err := p.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if len(nextReplay(t, body, 200)) != 0 {
		t.Fatal("unexpected extra media")
	}
	<-done
	drain()
	if tails != 1 || summaries != 1 {
		t.Fatalf("got %d tail deadlines and %d summaries, want one each", tails, summaries)
	}
}
