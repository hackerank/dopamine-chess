package workgate

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAtMostNJobsAtOnce(t *testing.T) {
	g := New(3)
	var running, peak atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := g.Do(context.Background(), func() {
				now := running.Add(1)
				for {
					old := peak.Load()
					if now <= old || peak.CompareAndSwap(old, now) {
						break
					}
				}
				time.Sleep(2 * time.Millisecond)
				running.Add(-1)
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if p := peak.Load(); p < 1 || p > 3 {
		t.Errorf("peak concurrency %d, want 1 to 3", p)
	}
}

func TestWaitingEndsWithTheContext(t *testing.T) {
	g := New(1)
	release := make(chan struct{})
	go g.Do(context.Background(), func() { <-release }) // hold the only slot
	time.Sleep(10 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	ran := false
	err := g.Do(ctx, func() { ran = true })
	if !errors.Is(err, context.DeadlineExceeded) || ran {
		t.Errorf("Do = %v, ran = %v; want DeadlineExceeded without running", err, ran)
	}

	close(release)
	if err := g.Do(context.Background(), func() { ran = true }); err != nil || !ran {
		t.Errorf("after release: Do = %v, ran = %v; want nil, true", err, ran)
	}
}

func TestAtLeastOneSlot(t *testing.T) {
	ran := false
	if err := New(0).Do(context.Background(), func() { ran = true }); err != nil || !ran {
		t.Errorf("New(0).Do = %v, ran = %v; want it to work with one slot", err, ran)
	}
}
