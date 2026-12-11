package bots

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

// MoveTimeout bounds one bot turn, waiting for a search slot included. It sits
// well inside the HTTP server's 15-second write timeout, so a turn always ends
// with an answer to the browser.
const MoveTimeout = 8 * time.Second

// Player turns a Chooser into moves that are always legal.
type Player struct {
	chooser     Chooser // nil: engines disabled, random moves only
	logger      *slog.Logger
	timeout     time.Duration
	randomIndex func(n int) int
}

// NewPlayer returns a Player. A nil chooser means the kill switch is on:
// every move is a random legal one, recorded as a fallback.
func NewPlayer(chooser Chooser, logger *slog.Logger) *Player {
	return &Player{chooser: chooser, logger: logger, timeout: MoveTimeout}
}

// Move returns the bot's move for req. It always returns a legal move unless
// the history is invalid or the game is already over.
func (p *Player) Move(ctx context.Context, req Request) (Result, error) {
	// The position comes from the server's own replay, never from the caller.
	pos, err := rules.Replay(req.Moves)
	if err != nil {
		return Result{}, fmt.Errorf("replaying the game: %w", err)
	}
	if pos.Status != rules.StatusPlaying || len(pos.LegalMoves) == 0 {
		return Result{}, ErrGameOver
	}

	start := time.Now()
	move, reason := p.choose(ctx, req, pos.LegalMoves)
	res := Result{Move: move, PlayedBy: PlayedByBot, Reason: reason}
	if reason != "" {
		// Anything went wrong: a random legal move, so the game never stalls.
		res.Move, res.PlayedBy = p.random(pos.LegalMoves), PlayedByFallback
	}
	res.LatencyMS = time.Since(start).Milliseconds()
	p.log(ctx, req, res)
	return res, nil
}

// choose asks the chooser within the turn's deadline and judges the answer.
// It returns the legal move, or "" and the reason it could not be used.
func (p *Player) choose(ctx context.Context, req Request, legal []string) (string, string) {
	if p.chooser == nil {
		return "", "disabled"
	}
	cctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	// The chooser gets its own copies: nothing it does can change our data.
	req.Moves = slices.Clone(req.Moves)
	answer, err := p.chooser.Choose(cctx, req, slices.Clone(legal))
	switch {
	case ctx.Err() != nil:
		return "", "cancelled" // the request that asked has gone
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		return "", "timeout"
	case err != nil:
		return "", "error"
	}

	// Compare without regard to letter case or spaces, then let the rules
	// package have the last word.
	answer = strings.TrimSpace(answer)
	for _, m := range legal {
		if strings.EqualFold(m, answer) {
			if _, err := rules.Replay(append(slices.Clone(req.Moves), m)); err != nil {
				return "", "illegal_move"
			}
			return m, ""
		}
	}
	return "", "illegal_move"
}

// log writes one structured line per bot move: Info for an engine move, Warn
// for a fallback. Only identifiers, the move and timing are logged.
func (p *Player) log(ctx context.Context, req Request, res Result) {
	level, msg := slog.LevelInfo, "bot move"
	if res.PlayedBy == PlayedByFallback {
		level, msg = slog.LevelWarn, "bot fallback"
	}
	p.logger.Log(ctx, level, msg,
		"game", req.GameID, "ply", req.Ply, "engine", req.Engine, "engine_level", req.Level,
		"move", res.Move, "played_by", string(res.PlayedBy), "reason", res.Reason,
		"latency_ms", res.LatencyMS,
	)
}

func (p *Player) random(legal []string) string {
	pick := p.randomIndex
	if pick == nil {
		pick = rand.IntN // not for secrets: math/rand is fine for picking a move
	}
	return legal[pick(len(legal))]
}

// Random is the stand-in Chooser until the engines arrive: any legal move.
type Random struct{}

func (Random) Choose(_ context.Context, _ Request, legal []string) (string, error) {
	if len(legal) == 0 {
		return "", ErrGameOver
	}
	return legal[rand.IntN(len(legal))], nil
}
