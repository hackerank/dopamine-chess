// Package bots asks a language model for chess moves and treats every answer
// as untrusted input: the model may only pick from the server's legal moves,
// the answer is checked again with the rules package, and when anything goes
// wrong a random legal move is played instead, so a game never stalls.
package bots

import (
	"context"
	"errors"
)

// Style is a bot's personality.
type Style string

const (
	StyleAttacker Style = "attacker"
	StyleDefender Style = "defender"
	StyleCoach    Style = "coach"
)

// Prompt is everything one call to the model is built from. It holds server
// data only: nothing a player typed ever reaches the model.
type Prompt struct {
	System     string
	User       string
	LegalMoves []string // UCI; the tool's enum
}

// Answer is what one call returned. Token counts are filled in whenever the
// API answered at all, even if the answer was unusable, because they are billed.
type Answer struct {
	Move         string
	Remark       string
	Model        string
	InputTokens  int64
	OutputTokens int64
}

// Client asks a model for one move, once. The real client calls the Messages
// API; tests use ClientFunc fakes.
type Client interface {
	Ask(ctx context.Context, p Prompt) (Answer, error)
}

// ClientFunc turns a function into a Client: the fake used by tests.
type ClientFunc func(ctx context.Context, p Prompt) (Answer, error)

func (f ClientFunc) Ask(ctx context.Context, p Prompt) (Answer, error) { return f(ctx, p) }

var (
	// ErrRefusal: the model declined (stop_reason "refusal").
	ErrRefusal = errors.New("the model declined to answer")
	// ErrNoMove: the reply held no usable play_move call.
	ErrNoMove = errors.New("the reply had no play_move call")
)
