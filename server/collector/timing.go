package main

import "time"

const (
	skewTolerance  = 2 * time.Minute
	maxFutureEvent = time.Hour
	maxEventAge    = 7 * 24 * time.Hour
)

// clockSkew is the correction added to client timestamps in a batch. Small
// offsets are network latency, not a wrong device clock, and are ignored.
func clockSkew(receivedAt, sentAt time.Time) time.Duration {
	skew := receivedAt.Sub(sentAt)
	if skew > skewTolerance || skew < -skewTolerance {
		return skew
	}
	return 0
}

// correctTimestamp applies the batch skew and returns a drop reason when the
// corrected time is too far in the future or too old to store.
func correctTimestamp(client time.Time, skew time.Duration, receivedAt time.Time) (time.Time, string) {
	corrected := client.Add(skew)
	switch {
	case corrected.After(receivedAt.Add(maxFutureEvent)):
		return time.Time{}, "future_timestamp"
	case corrected.Before(receivedAt.Add(-maxEventAge)):
		return time.Time{}, "stale_timestamp"
	default:
		return corrected, ""
	}
}
