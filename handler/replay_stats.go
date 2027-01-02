package handler

import (
	"fmt"
	"strconv"
	"time"
)

// One HTTP request, including all its upstream hops. Only the random group ID
// and ordinal cross the logging boundary, never the group's lookup key.
type replayStats struct {
	start      time.Time
	group      replayGroup
	firstTS    time.Duration
	mediaBytes int64
}

// The callback receives validated TS without RTP headers. Count it even if
// the HTTP write fails. No additional clock reads after the first payload.
func (s *replayStats) received(n int) {
	if s.mediaBytes == 0 {
		s.firstTS = time.Since(s.start)
	}
	s.mediaBytes += int64(n)
}

func (s replayStats) String() string {
	first := "na"
	if s.mediaBytes > 0 {
		first = strconv.FormatInt(s.firstTS.Milliseconds(), 10)
	}
	return fmt.Sprintf("group=%s group_seq=%d duration_ms=%d first_ts_ms=%s media_bytes=%d",
		s.group.id, s.group.seq, time.Since(s.start).Milliseconds(), first, s.mediaBytes)
}
