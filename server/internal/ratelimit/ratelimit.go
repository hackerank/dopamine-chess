// Package ratelimit counts events per key (an IP, an identifier) in a sliding
// time window, in memory.
//
// In memory is enough for one server process. If the app ever runs on several
// replicas, each would keep its own counts, and this would move to Postgres.
package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Limiter allows at most limit events per key in any window-long period.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu sync.Mutex
	// events holds, per key, the times of its recent events, oldest first.
	// A key never holds more than limit entries: older ones cannot matter.
	events map[string][]time.Time
}

// New returns a Limiter using the real clock.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, now: time.Now, events: map[string][]time.Time{}}
}

// Blocked reports whether key has used up its limit, and if so how long until
// its oldest event leaves the window (the value for a Retry-After header).
func (l *Limiter) Blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	recent := l.recent(key, now)
	if len(recent) < l.limit {
		return false, 0
	}
	return true, recent[0].Add(l.window).Sub(now)
}

// Add records one event for key.
func (l *Limiter) Add(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	recent := append(l.recent(key, now), now)
	if len(recent) > l.limit {
		recent = recent[len(recent)-l.limit:]
	}
	l.events[key] = recent
}

// Reset forgets every event for key.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.events, key)
}

// Sweep drops keys whose events have all left the window, so memory does not
// grow with every IP or identifier ever seen.
func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	for key := range l.events {
		if len(l.recent(key, now)) == 0 {
			delete(l.events, key)
		}
	}
}

// RunSweeper calls Sweep every interval until ctx is cancelled.
func (l *Limiter) RunSweeper(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.Sweep()
		}
	}
}

// recent returns key's events still inside the window, storing the trimmed
// list back. Callers hold l.mu.
func (l *Limiter) recent(key string, now time.Time) []time.Time {
	events := l.events[key]
	cutoff := now.Add(-l.window)
	i := 0
	for i < len(events) && !events[i].After(cutoff) {
		i++
	}
	events = events[i:]
	if len(events) == 0 {
		delete(l.events, key)
		return nil
	}
	l.events[key] = events
	return events
}

// size is the number of keys held (for tests).
func (l *Limiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}
