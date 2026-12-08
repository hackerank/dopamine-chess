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

// Take records one attempt for key if the limit allows it, all under one
// lock. It returns false, and how long until a slot frees up (the value for a
// Retry-After header), when the limit is already reached; a refused attempt is
// not recorded.
//
// Checking and recording must be one step: with a separate "is it blocked?"
// and "count it", a burst of simultaneous requests all pass the check before
// any of them is counted.
func (l *Limiter) Take(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	recent := l.recent(key, now)
	if len(recent) >= l.limit {
		return false, recent[0].Add(l.window).Sub(now)
	}
	l.events[key] = append(recent, now)
	return true, 0
}

// Undo gives back the most recent attempt for key, for an attempt that turned
// out not to count (a successful log-in against a limit on failures).
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	events := l.events[key]
	switch len(events) {
	case 0:
	case 1:
		delete(l.events, key)
	default:
		l.events[key] = events[:len(events)-1]
	}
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
