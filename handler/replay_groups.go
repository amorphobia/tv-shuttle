package handler

import (
	"crypto/rand"
	"hash/maphash"
	"slices"
	"sync"
	"time"
)

const (
	replayGroupTTL   = 30 * time.Second
	replayGroupLimit = 512
)

// replayGroups belongs to one ReplayHandler. Sessions can finish in a
// different order than admission, so each caller gets a snapshot by value.
// The lookup key avoids retaining the channel, interval or HTTP request.
type replayGroups struct {
	mu      sync.Mutex
	seed    maphash.Seed
	entries []replayGroup // oldest first, never refreshed on a hit
}

type replayGroup struct {
	key     uint64
	id      string
	seq     uint64
	created time.Time
	elapsed time.Duration
}

func (g *replayGroups) group(alias, seek string, now time.Time) replayGroup {
	g.mu.Lock()
	defer g.mu.Unlock()

	// Concurrent requests can acquire the lock in a different order.
	if n := len(g.entries); n > 0 && now.Before(g.entries[n-1].created) {
		now = g.entries[n-1].created
	}
	expired := 0
	for expired < len(g.entries) && now.Sub(g.entries[expired].created) >= replayGroupTTL {
		expired++
	}
	g.entries = slices.Delete(g.entries, 0, expired)
	if len(g.entries) == 0 {
		g.seed = maphash.MakeSeed()
	}
	key := maphash.Comparable(g.seed, [2]string{alias, seek})
	for i := range g.entries {
		entry := &g.entries[i]
		if entry.key == key {
			entry.seq++
			// A timestamp sampled before the lock may arrive out of order.
			entry.elapsed = max(entry.elapsed, now.Sub(entry.created))
			return *entry
		}
	}
	if len(g.entries) == replayGroupLimit {
		g.entries = slices.Delete(g.entries, 0, 1)
	}
	group := replayGroup{key: key, id: rand.Text(), seq: 1, created: now}
	g.entries = append(g.entries, group)
	return group
}
