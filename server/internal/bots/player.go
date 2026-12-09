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

const (
	// AttemptTimeout bounds one call to the model.
	AttemptTimeout = 10 * time.Second
	// Attempts is the first call plus one retry.
	Attempts = 2
	// TurnBudget is the longest a bot turn can take; the HTTP route that waits
	// for it must allow at least this long.
	TurnBudget = Attempts * AttemptTimeout
)

// PlayedBy records who chose a move.
type PlayedBy string

const (
	PlayedByBot      PlayedBy = "bot"
	PlayedByFallback PlayedBy = "fallback"
)

// ErrGameOver: the position has no legal move to make.
var ErrGameOver = errors.New("the game is over: there is no move to make")

// Request asks for the bot's move in a game.
type Request struct {
	GameID string
	Ply    int // the move's index, from 0
	Style  Style
	Moves  []string // the game so far, UCI
}

// Result is the move the bot played and what it cost.
type Result struct {
	Move         string // UCI, always legal
	Remark       string // sanitised; empty for a fallback
	PlayedBy     PlayedBy
	Model        string
	LatencyMS    int64 // all attempts together
	InputTokens  int64 // all attempts together
	OutputTokens int64
	CostNanoUSD  int64
	Attempts     int // calls made to the model
}

// Player turns a Client into moves that are always legal.
type Player struct {
	client         Client // nil: bots disabled, random moves only
	model          string
	logger         *slog.Logger
	meter          *Meter
	attemptTimeout time.Duration
	randomIndex    func(n int) int
}

// NewPlayer returns a Player. A nil client means BOTS_ENABLED is false.
func NewPlayer(client Client, model string, logger *slog.Logger, meter *Meter) *Player {
	return &Player{client: client, model: model, logger: logger, meter: meter, attemptTimeout: AttemptTimeout}
}

// Enabled reports whether the Player calls a model.
func (p *Player) Enabled() bool { return p.client != nil }

// Move returns the bot's move for req. It always returns a legal move unless
// the game is already over: every failure ends in a random legal move.
func (p *Player) Move(ctx context.Context, req Request) (Result, error) {
	// The position comes from the server's own replay, never from the caller.
	pos, err := rules.Replay(req.Moves)
	if err != nil {
		return Result{}, fmt.Errorf("replaying the game: %w", err)
	}
	if pos.Status != rules.StatusPlaying || len(pos.LegalMoves) == 0 {
		return Result{}, ErrGameOver
	}

	res := Result{Model: p.model}
	if p.client == nil {
		res.Move, res.PlayedBy = p.random(pos.LegalMoves), PlayedByFallback
		p.logCall(ctx, req, 0, "disabled", 0, Answer{}, 0, nil)
		return res, nil
	}

	prompt := BuildPrompt(req.Style, pos)
	start := time.Now()
	lastOutcome := ""
	for attempt := 1; attempt <= Attempts && ctx.Err() == nil; attempt++ {
		move, ans, outcome, ms, callErr := p.attempt(ctx, prompt, req.Moves, pos.LegalMoves)

		cost, known := CostNanoUSD(p.model, ans.InputTokens, ans.OutputTokens)
		if known {
			p.meter.Add(cost)
		}
		res.Attempts++
		res.InputTokens += ans.InputTokens
		res.OutputTokens += ans.OutputTokens
		res.CostNanoUSD += cost
		p.logCall(ctx, req, attempt, outcome, ms, ans, cost, callErr)
		lastOutcome = outcome

		if outcome == "ok" {
			res.Move, res.Remark, res.PlayedBy = move, SanitizeRemark(ans.Remark), PlayedByBot
			res.LatencyMS = time.Since(start).Milliseconds()
			return res, nil
		}
	}

	// Every attempt failed: play a random legal move so the game never stalls.
	res.Move, res.PlayedBy = p.random(pos.LegalMoves), PlayedByFallback
	res.LatencyMS = time.Since(start).Milliseconds()
	p.logger.WarnContext(ctx, "bot fallback",
		"game", req.GameID, "ply", req.Ply, "model", p.model,
		"outcome", "fallback", "reason", lastOutcome, "move", res.Move,
		"latency_ms", res.LatencyMS, "attempts", res.Attempts,
	)
	return res, nil
}

// attempt makes one call within its own deadline and judges the answer.
func (p *Player) attempt(ctx context.Context, prompt Prompt, moves, legal []string) (string, Answer, string, int64, error) {
	actx, cancel := context.WithTimeout(ctx, p.attemptTimeout)
	defer cancel()

	start := time.Now()
	ans, err := p.client.Ask(actx, prompt)
	ms := time.Since(start).Milliseconds()

	switch {
	case ctx.Err() != nil:
		return "", ans, "cancelled", ms, ctx.Err() // the request that asked has gone
	case errors.Is(actx.Err(), context.DeadlineExceeded):
		return "", ans, "timeout", ms, actx.Err()
	case errors.Is(err, ErrRefusal):
		return "", ans, "refusal", ms, err
	case errors.Is(err, ErrNoMove):
		return "", ans, "no_move", ms, err
	case err != nil:
		return "", ans, "api_error", ms, err
	}

	// The schema should make this impossible; check anyway. Compare without
	// regard to letter case, then let the rules package have the last word.
	move, ok := matchLegal(ans.Move, legal)
	if ok {
		if _, replayErr := rules.Replay(append(slices.Clone(moves), move)); replayErr != nil {
			ok = false
		}
	}
	if !ok {
		return "", ans, "illegal_move", ms, fmt.Errorf("not a legal move: %q", ans.Move)
	}
	return move, ans, "ok", ms, nil
}

// logCall writes one structured line per call to the model. It never logs the
// prompt, the remark or the API key: only identifiers, timing, usage and cost.
func (p *Player) logCall(ctx context.Context, req Request, attempt int, outcome string, ms int64, ans Answer, cost int64, err error) {
	_, known := CostNanoUSD(p.model, 0, 0)
	attrs := []any{
		"game", req.GameID, "ply", req.Ply, "model", p.model, "attempt", attempt,
		"latency_ms", ms, "input_tokens", ans.InputTokens, "output_tokens", ans.OutputTokens,
		"outcome", outcome,
		"cost_usd", USD(cost), "cost_known", known, "total_cost_usd", USD(p.meter.Total()),
	}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
	}
	level := slog.LevelInfo
	if outcome != "ok" && outcome != "disabled" {
		level = slog.LevelWarn
	}
	p.logger.Log(ctx, level, "bot call", attrs...)
}

// matchLegal finds move among the legal moves, ignoring letter case.
func matchLegal(move string, legal []string) (string, bool) {
	move = strings.TrimSpace(move)
	for _, m := range legal {
		if strings.EqualFold(m, move) {
			return m, true
		}
	}
	return "", false
}

func (p *Player) random(legal []string) string {
	pick := p.randomIndex
	if pick == nil {
		pick = rand.IntN // not for secrets: math/rand is fine for picking a move
	}
	return legal[pick(len(legal))]
}
