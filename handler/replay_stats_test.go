package handler

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestReplayTCPRequestStats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := replayStats{start: time.Now(), group: replayGroup{id: "synthetic", seq: 1}}
		if !strings.Contains(s.String(), "first_ts_ms=na media_bytes=0") {
			t.Fatal("missing first payload should have no timestamp")
		}
		time.Sleep(15 * time.Millisecond)
		s.received(188)
		time.Sleep(20 * time.Millisecond)
		s.received(1316)
		if got := s.String(); got != "group=synthetic group_seq=1 duration_ms=35 first_ts_ms=15 media_bytes=1504" {
			t.Fatalf("wrong session statistics: %s", got)
		}
		immediate := replayStats{start: time.Now()}
		immediate.received(188)
		if !strings.Contains(immediate.String(), "first_ts_ms=0 media_bytes=188") {
			t.Fatal("immediate first payload should report zero milliseconds")
		}
	})
}
