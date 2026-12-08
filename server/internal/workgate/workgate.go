// Package workgate limits how many expensive jobs run at the same time.
//
// The server uses it for argon2id: each hash takes about 19 MiB of memory, so
// without a cap a burst of log-ins could use more memory than the machine has.
package workgate

import "context"

// Gate lets at most n jobs run at once. It is a buffered channel used as a
// counting semaphore: putting a token in takes a slot, taking it out frees it.
type Gate struct {
	slots chan struct{}
}

// New returns a Gate with n slots (at least one).
func New(n int) *Gate {
	return &Gate{slots: make(chan struct{}, max(1, n))}
}

// Do runs fn when a slot is free, or returns ctx's error if ctx ends first,
// so a visitor who gave up (or a request that timed out) stops waiting.
func (g *Gate) Do(ctx context.Context, fn func()) error {
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-g.slots }()
	fn()
	return nil
}
