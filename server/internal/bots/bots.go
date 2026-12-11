// Package bots plays the computer's side of a game. A Chooser proposes a move
// (the real one asks a chess engine); the Player treats that proposal as
// untrusted input: it must be one of the rules package's legal moves, and when
// anything goes wrong a random legal move is played instead, so a game never
// stalls.
package bots

import (
	"context"
	"errors"
)

// Request asks for the bot's move in one game.
type Request struct {
	GameID string
	Ply    int    // the move's index, from 0
	Engine string // engine id, such as "stockfish"
	Level  string // level id within that engine, such as "1320"
	// Moves is the game so far in UCI, every one already accepted by the
	// rules package. It is the only game data a Chooser ever sees.
	Moves []string
}

// Chooser proposes a move. Implementations may be wrong: the Player checks
// every answer. legal is the rules package's list for the position.
type Chooser interface {
	Choose(ctx context.Context, req Request, legal []string) (string, error)
}

// ChooserFunc turns a function into a Chooser: the fake used by tests.
type ChooserFunc func(ctx context.Context, req Request, legal []string) (string, error)

func (f ChooserFunc) Choose(ctx context.Context, req Request, legal []string) (string, error) {
	return f(ctx, req, legal)
}

// PlayedBy records who chose a move.
type PlayedBy string

const (
	PlayedByBot      PlayedBy = "bot"
	PlayedByFallback PlayedBy = "fallback"
)

// ErrGameOver: the position has no legal move to make.
var ErrGameOver = errors.New("the game is over: there is no move to make")

// Result is the move the bot played.
type Result struct {
	Move      string // UCI, always legal
	PlayedBy  PlayedBy
	LatencyMS int64
	// Reason says why a fallback was played ("" for a bot move).
	Reason string
}
