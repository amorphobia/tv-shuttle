package handler

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestReplayTCPGroupIsolationAndExpiry(t *testing.T) {
	const seek = "20240101080000-20240101090000"
	now := time.Unix(0, 0)
	var groups, other replayGroups
	id := groups.group("one", seek, now).id
	if id == "" || other.group("one", seek, now).id == id ||
		groups.group("two", seek, now).id == id ||
		groups.group("one", "20240101080000-20240101090001", now).id == id {
		t.Fatal("groups must be nonempty and scoped to handler, channel and interval")
	}
	later := groups.group("later", seek, now.Add(time.Second)).id
	if groups.group("one", seek, now.Add(30*time.Second-time.Nanosecond)).id != id {
		t.Fatal("group expired early")
	}
	boundary := now.Add(30 * time.Second)
	if next := groups.group("one", seek, boundary); next.id == id || next.seq != 1 {
		t.Fatal("a repeat must not extend the original lifetime")
	}
	if len(groups.entries) != 2 || groups.group("later", seek, boundary).id != later {
		t.Fatal("only expired entries should be removed on the next lookup")
	}
}

func TestReplayTCPGroupCapacity(t *testing.T) {
	var groups replayGroups
	now := time.Unix(0, 0)
	// Simulate some callers taking their timestamp before an earlier lock holder.
	first := groups.group("0", "interval", now).id
	second := groups.group("1", "interval", now.Add(-time.Second)).id
	for i := 2; i < 512; i++ {
		groups.group(strconv.Itoa(i), "interval", now)
	}
	if groups.group("0", "interval", now).id != first {
		t.Fatal("a hit in a full table must not cause eviction")
	}
	groups.group("overflow", "interval", now)
	if len(groups.entries) != 512 || groups.group("1", "interval", now).id != second ||
		groups.group("0", "interval", now).id == first {
		t.Fatal("overflow must evict only the oldest group")
	}
	groups.group("fresh", "interval", now.Add(time.Minute))
	if len(groups.entries) != 1 {
		t.Fatal("stale entries retained after expiry")
	}
}

func TestReplayTCPGroupConcurrent(t *testing.T) {
	var groups replayGroups
	var wg sync.WaitGroup
	var results [64]replayGroup
	for i := range results {
		wg.Go(func() {
			results[i] = groups.group("same", "interval", time.Now())
		})
	}
	wg.Wait()
	seen := make(map[uint64]bool)
	for _, g := range results {
		if g.id == "" || g.id != results[0].id {
			t.Fatal("concurrent requests split across groups")
		}
		if g.seq == 0 || g.seq > uint64(len(results)) || seen[g.seq] {
			t.Fatal("invalid or duplicate group ordinal")
		}
		seen[g.seq] = true
	}
	if len(groups.entries) != 1 {
		t.Fatal("duplicate group entries")
	}
}
