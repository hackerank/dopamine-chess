package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clock is a fake time source the test moves forward by hand.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTest(limit int, window time.Duration) (*Limiter, *clock) {
	c := &clock{t: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	l := New(limit, window)
	l.now = c.now
	return l, c
}

func TestTakeAllowsUpToTheLimit(t *testing.T) {
	l, _ := newTest(10, 15*time.Minute)
	for i := range 10 {
		if ok, _ := l.Take("a"); !ok {
			t.Fatalf("Take %d refused, want the first 10 allowed", i+1)
		}
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("11th Take allowed, want refused")
	}
}

// The reason for Take: checking and recording in one step means a burst of
// simultaneous requests cannot all pass the check before any is counted.
func TestTakeIsAtomicUnderABurst(t *testing.T) {
	l := New(10, time.Minute)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := l.Take("a"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Errorf("%d of 200 simultaneous Takes allowed, want exactly 10", got)
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l, _ := newTest(2, time.Minute)
	l.Take("a")
	l.Take("a")
	if ok, _ := l.Take("b"); !ok {
		t.Error("key b is limited by key a's events")
	}
}

func TestWindowSlides(t *testing.T) {
	l, c := newTest(2, 15*time.Minute)
	l.Take("a") // at 12:00
	c.advance(5 * time.Minute)
	l.Take("a") // at 12:05

	ok, retry := l.Take("a")
	if ok || retry != 10*time.Minute {
		t.Fatalf("Take = %v, %v; want refused, 10m (until 12:15, when the 12:00 event expires)", ok, retry)
	}

	c.advance(10 * time.Minute) // 12:15: the first event has left the window
	if ok, _ := l.Take("a"); !ok {
		t.Fatal("refused after the oldest event left the window")
	}
	if ok, retry := l.Take("a"); ok || retry != 5*time.Minute {
		t.Errorf("Take = %v, %v; want refused, 5m (the 12:05 event expires at 12:20)", ok, retry)
	}
}

// A refused Take records nothing, so being refused does not extend the wait.
func TestRefusedTakeIsNotRecorded(t *testing.T) {
	l, c := newTest(1, time.Minute)
	l.Take("a")
	for range 5 {
		c.advance(10 * time.Second)
		l.Take("a")
	}
	c.advance(10 * time.Second) // one minute after the only recorded event
	if ok, _ := l.Take("a"); !ok {
		t.Error("refused attempts were recorded and pushed the window forward")
	}
}

func TestUndoGivesBackOneEvent(t *testing.T) {
	l, _ := newTest(2, time.Minute)
	l.Take("a")
	l.Take("a")
	l.Undo("a")
	if ok, _ := l.Take("a"); !ok {
		t.Error("still refused after Undo")
	}
	if ok, _ := l.Take("a"); ok {
		t.Error("Undo gave back more than one event")
	}
	l.Undo("never-seen") // must not panic
}

func TestReset(t *testing.T) {
	l, _ := newTest(2, time.Minute)
	l.Take("a")
	l.Take("a")
	l.Reset("a")
	if ok, _ := l.Take("a"); !ok {
		t.Error("still refused after Reset")
	}
}

func TestSweepForgetsIdleKeys(t *testing.T) {
	l, c := newTest(5, time.Minute)
	l.Take("old")
	c.advance(2 * time.Minute)
	l.Take("new")
	l.Sweep()
	if got := l.size(); got != 1 {
		t.Errorf("%d keys after Sweep, want 1 (only the recent one)", got)
	}
}

// One key never holds more than limit timestamps, however many attempts arrive.
func TestMemoryPerKeyIsBounded(t *testing.T) {
	l, _ := newTest(3, time.Hour)
	for range 1000 {
		l.Take("a")
	}
	if got := len(l.events["a"]); got > 3 {
		t.Errorf("key holds %d timestamps, want at most the limit (3)", got)
	}
}
