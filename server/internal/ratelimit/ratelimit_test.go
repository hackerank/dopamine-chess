package ratelimit

import (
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

func TestBlocksAfterTheLimit(t *testing.T) {
	l, _ := newTest(10, 15*time.Minute)
	for i := range 10 {
		if blocked, _ := l.Blocked("a"); blocked {
			t.Fatalf("blocked before event %d, want the first 10 allowed", i+1)
		}
		l.Add("a")
	}
	if blocked, _ := l.Blocked("a"); !blocked {
		t.Fatal("not blocked after 10 events, want blocked")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l, _ := newTest(2, time.Minute)
	l.Add("a")
	l.Add("a")
	if blocked, _ := l.Blocked("b"); blocked {
		t.Error("key b is blocked by key a's events")
	}
}

func TestWindowSlides(t *testing.T) {
	l, c := newTest(2, 15*time.Minute)
	l.Add("a") // at 12:00
	c.advance(5 * time.Minute)
	l.Add("a") // at 12:05

	blocked, retry := l.Blocked("a")
	if !blocked || retry != 10*time.Minute {
		t.Fatalf("Blocked = %v, %v; want true, 10m (until 12:15, when the 12:00 event expires)", blocked, retry)
	}

	c.advance(10 * time.Minute) // 12:15: the first event has left the window
	if blocked, _ := l.Blocked("a"); blocked {
		t.Error("still blocked after the oldest event left the window")
	}
	l.Add("a")
	if blocked, retry := l.Blocked("a"); !blocked || retry != 5*time.Minute {
		t.Errorf("Blocked = %v, %v; want true, 5m (the 12:05 event expires at 12:20)", blocked, retry)
	}
}

func TestReset(t *testing.T) {
	l, _ := newTest(2, time.Minute)
	l.Add("a")
	l.Add("a")
	l.Reset("a")
	if blocked, _ := l.Blocked("a"); blocked {
		t.Error("still blocked after Reset")
	}
}

func TestSweepForgetsIdleKeys(t *testing.T) {
	l, c := newTest(5, time.Minute)
	l.Add("old")
	c.advance(2 * time.Minute)
	l.Add("new")
	l.Sweep()
	if got := l.size(); got != 1 {
		t.Errorf("%d keys after Sweep, want 1 (only the recent one)", got)
	}
}

// One key never holds more than limit timestamps, however many events arrive.
func TestMemoryPerKeyIsBounded(t *testing.T) {
	l, _ := newTest(3, time.Hour)
	for range 1000 {
		l.Add("a")
	}
	if got := len(l.events["a"]); got > 3 {
		t.Errorf("key holds %d timestamps, want at most the limit (3)", got)
	}
}
