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
		if got := s.String(); got != "group=synthetic group_seq=1 group_elapsed_ms=0 duration_ms=35 first_ts_ms=15 media_bytes=1504" {
			t.Fatalf("wrong session statistics: %s", got)
		}
		immediate := replayStats{start: time.Now()}
		immediate.received(188)
		if !strings.Contains(immediate.String(), "first_ts_ms=0 media_bytes=188") {
			t.Fatal("immediate first payload should report zero milliseconds")
		}
	})
}

func TestReplayTCPGroupElapsedAtAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var groups replayGroups
		admit := func() replayStats {
			now := time.Now()
			return replayStats{start: now, group: groups.group("same", "interval", now)}
		}
		first := admit()
		time.Sleep(50 * time.Millisecond)
		second := admit()
		time.Sleep(450 * time.Millisecond)
		third := admit()
		// A concurrent caller sampled the time earlier, but acquired the lock later.
		late := groups.group("same", "interval", time.Now().Add(-time.Millisecond))
		if late.seq != 4 || late.elapsed != 500*time.Millisecond {
			t.Fatal("out-of-order timestamp moved the group clock backwards")
		}
		time.Sleep(29500 * time.Millisecond)
		next := admit()
		if next.group.id == first.group.id || second.group.id != first.group.id || third.group.id != first.group.id {
			t.Fatal("expected one new group at the 30s boundary")
		}
		// Finish in reverse order, after the original group has expired.
		for _, tc := range []struct {
			stats replayStats
			want  string
		}{
			{next, "group_seq=1 group_elapsed_ms=0 "},
			{third, "group_seq=3 group_elapsed_ms=500 "},
			{second, "group_seq=2 group_elapsed_ms=50 "},
			{first, "group_seq=1 group_elapsed_ms=0 "},
		} {
			if got := tc.stats.String(); !strings.Contains(got, tc.want) {
				t.Errorf("want %q in %q", tc.want, got)
			}
		}
	})
}
