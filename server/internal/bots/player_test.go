package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

const testModel = "claude-haiku-5-5"

// script returns a fake that answers each call with the next step.
func script(steps ...func(ctx context.Context, p Prompt) (Answer, error)) (ClientFunc, *atomic.Int32) {
	var calls atomic.Int32
	return func(ctx context.Context, p Prompt) (Answer, error) {
		i := int(calls.Add(1)) - 1
		if i >= len(steps) {
			i = len(steps) - 1
		}
		return steps[i](ctx, p)
	}, &calls
}

func answer(move, remark string) func(context.Context, Prompt) (Answer, error) {
	return func(context.Context, Prompt) (Answer, error) {
		return Answer{Move: move, Remark: remark, Model: testModel, InputTokens: 1000, OutputTokens: 20}, nil
	}
}

func failWith(err error) func(context.Context, Prompt) (Answer, error) {
	return func(context.Context, Prompt) (Answer, error) {
		return Answer{Model: testModel, InputTokens: 1000, OutputTokens: 5}, err
	}
}

// hang blocks until the attempt's deadline, like a model that never answers.
func hang(ctx context.Context, _ Prompt) (Answer, error) {
	<-ctx.Done()
	return Answer{}, ctx.Err()
}

func newTestPlayer(client Client) (*Player, *bytes.Buffer, *Meter) {
	var logs bytes.Buffer
	meter := &Meter{}
	p := NewPlayer(client, testModel, slog.New(slog.NewJSONHandler(&logs, nil)), meter)
	p.attemptTimeout = 50 * time.Millisecond
	p.randomIndex = func(int) int { return 0 } // fallback = first legal move
	return p, &logs, meter
}

func logLines(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("log line is not JSON: %q", raw)
		}
		lines = append(lines, line)
	}
	return lines
}

func outcomes(lines []map[string]any) []string {
	var out []string
	for _, l := range lines {
		if o, ok := l["outcome"].(string); ok {
			out = append(out, o)
		}
	}
	return out
}

var opening = Request{GameID: "game-1", Ply: 2, Style: StyleAttacker, Moves: []string{"e2e4", "e7e5"}}

func legalAfter(t *testing.T, moves []string, move string) {
	t.Helper()
	if _, err := rules.Replay(append(slices.Clone(moves), move)); err != nil {
		t.Errorf("%q is not legal here: %v", move, err)
	}
}

func TestPlayerMoves(t *testing.T) {
	tests := []struct {
		name         string
		steps        []func(context.Context, Prompt) (Answer, error)
		wantMove     string
		wantPlayedBy PlayedBy
		wantCalls    int32
		wantOutcomes []string
	}{
		{
			name:     "a legal answer",
			steps:    []func(context.Context, Prompt) (Answer, error){answer("g1f3", "Here comes the knight.")},
			wantMove: "g1f3", wantPlayedBy: PlayedByBot, wantCalls: 1,
			wantOutcomes: []string{"ok"},
		},
		{
			name:     "an answer in the wrong letter case",
			steps:    []func(context.Context, Prompt) (Answer, error){answer("G1F3", "Knight!")},
			wantMove: "g1f3", wantPlayedBy: PlayedByBot, wantCalls: 1,
			wantOutcomes: []string{"ok"},
		},
		{
			name: "an illegal answer, then a legal one on the retry",
			steps: []func(context.Context, Prompt) (Answer, error){
				answer("e1e8", "Teleport!"), answer("d2d4", "Centre."),
			},
			wantMove: "d2d4", wantPlayedBy: PlayedByBot, wantCalls: 2,
			wantOutcomes: []string{"illegal_move", "ok"},
		},
		{
			name:         "an illegal answer twice falls back",
			steps:        []func(context.Context, Prompt) (Answer, error){answer("e1e8", "Teleport!")},
			wantPlayedBy: PlayedByFallback, wantCalls: 2,
			wantOutcomes: []string{"illegal_move", "illegal_move", "fallback"},
		},
		{
			name:         "a timeout twice falls back",
			steps:        []func(context.Context, Prompt) (Answer, error){hang},
			wantPlayedBy: PlayedByFallback, wantCalls: 2,
			wantOutcomes: []string{"timeout", "timeout", "fallback"},
		},
		{
			name:         "an API error twice falls back",
			steps:        []func(context.Context, Prompt) (Answer, error){failWith(errors.New("500 Internal Server Error"))},
			wantPlayedBy: PlayedByFallback, wantCalls: 2,
			wantOutcomes: []string{"api_error", "api_error", "fallback"},
		},
		{
			name:         "a refusal twice falls back",
			steps:        []func(context.Context, Prompt) (Answer, error){failWith(ErrRefusal)},
			wantPlayedBy: PlayedByFallback, wantCalls: 2,
			wantOutcomes: []string{"refusal", "refusal", "fallback"},
		},
		{
			name:     "no play_move call, then a good answer",
			steps:    []func(context.Context, Prompt) (Answer, error){failWith(ErrNoMove), answer("b1c3", "Developing.")},
			wantMove: "b1c3", wantPlayedBy: PlayedByBot, wantCalls: 2,
			wantOutcomes: []string{"no_move", "ok"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, calls := script(tt.steps...)
			p, logs, _ := newTestPlayer(client)

			start := time.Now()
			res, err := p.Move(context.Background(), opening)
			if err != nil {
				t.Fatalf("Move: %v", err)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("took %v; the time budget is two short attempts", elapsed)
			}
			legalAfter(t, opening.Moves, res.Move)
			if tt.wantMove != "" && res.Move != tt.wantMove {
				t.Errorf("Move = %q, want %q", res.Move, tt.wantMove)
			}
			if res.PlayedBy != tt.wantPlayedBy {
				t.Errorf("PlayedBy = %q, want %q", res.PlayedBy, tt.wantPlayedBy)
			}
			if got := calls.Load(); got != tt.wantCalls || int32(res.Attempts) != tt.wantCalls {
				t.Errorf("calls = %d, Attempts = %d, want %d", got, res.Attempts, tt.wantCalls)
			}
			if res.PlayedBy == PlayedByFallback && res.Remark != "" {
				t.Errorf("a fallback move has no remark, got %q", res.Remark)
			}
			if got := outcomes(logLines(t, logs)); !slices.Equal(got, tt.wantOutcomes) {
				t.Errorf("logged outcomes = %v, want %v", got, tt.wantOutcomes)
			}
		})
	}
}

// Every call is one log line with the fields the brief asks for, plus its cost.
func TestPlayerLogsEachCall(t *testing.T) {
	client, _ := script(answer("e1e8", "Nope."), answer("g1f3", "Knight."))
	p, logs, meter := newTestPlayer(client)

	res, err := p.Move(context.Background(), opening)
	if err != nil {
		t.Fatal(err)
	}
	lines := logLines(t, logs)
	if len(lines) != 2 {
		t.Fatalf("%d log lines, want one per call (2): %v", len(lines), lines)
	}
	for _, l := range lines {
		for _, key := range []string{"game", "ply", "model", "latency_ms", "input_tokens", "output_tokens", "outcome", "cost_usd", "total_cost_usd"} {
			if _, ok := l[key]; !ok {
				t.Errorf("log line lacks %q: %v", key, l)
			}
		}
		if l["game"] != "game-1" || l["ply"] != float64(2) || l["model"] != testModel {
			t.Errorf("wrong identifiers in %v", l)
		}
	}

	// Two calls of 1000 input and 20 output tokens at Haiku 5.5 rates.
	wantNano := int64(2 * (1000*100 + 20*500))
	if res.InputTokens != 2000 || res.OutputTokens != 40 || res.CostNanoUSD != wantNano {
		t.Errorf("tokens %d/%d cost %d, want 2000/40 cost %d", res.InputTokens, res.OutputTokens, res.CostNanoUSD, wantNano)
	}
	if meter.Total() != wantNano {
		t.Errorf("meter total = %d, want %d", meter.Total(), wantNano)
	}
	if lines[1]["total_cost_usd"] != USD(wantNano) {
		t.Errorf("total_cost_usd = %v, want %v", lines[1]["total_cost_usd"], USD(wantNano))
	}
}

func TestPlayerSendsTheServersPromptAndCleansTheRemark(t *testing.T) {
	var got Prompt
	client := ClientFunc(func(_ context.Context, pr Prompt) (Answer, error) {
		got = pr
		return Answer{Move: "g1f3", Remark: "  Watch\nthis!\x07 " + strings.Repeat("x", 200), Model: testModel}, nil
	})
	p, _, _ := newTestPlayer(client)

	res, err := p.Move(context.Background(), opening)
	if err != nil {
		t.Fatal(err)
	}
	pos, _ := rules.Replay(opening.Moves)
	if want := BuildPrompt(StyleAttacker, pos); got.User != want.User || got.System != want.System {
		t.Error("the prompt was not built from the replayed position")
	}
	if !strings.HasPrefix(res.Remark, "Watch this! xxx") || len([]rune(res.Remark)) != MaxRemarkRunes {
		t.Errorf("remark = %q (%d characters), want it cleaned and cut to %d", res.Remark, len([]rune(res.Remark)), MaxRemarkRunes)
	}
}

// BOTS_ENABLED=false: a random legal move, no call to any model.
func TestDisabledPlayerPlaysRandomMoves(t *testing.T) {
	p, logs, meter := newTestPlayer(nil)
	if p.Enabled() {
		t.Fatal("a Player without a client should report disabled")
	}
	res, err := p.Move(context.Background(), opening)
	if err != nil {
		t.Fatal(err)
	}
	legalAfter(t, opening.Moves, res.Move)
	if res.PlayedBy != PlayedByFallback || res.Attempts != 0 || meter.Total() != 0 {
		t.Errorf("got %+v, want a fallback with no attempts and no cost", res)
	}
	if got := outcomes(logLines(t, logs)); !slices.Equal(got, []string{"disabled"}) {
		t.Errorf("logged outcomes = %v, want [disabled]", got)
	}
}

func TestPlayerRefusesAFinishedGame(t *testing.T) {
	client, calls := script(answer("a2a3", ""))
	p, _, _ := newTestPlayer(client)
	foolsMate := Request{GameID: "g", Ply: 4, Style: StyleCoach, Moves: []string{"f2f3", "e7e5", "g2g4", "d8h4"}}

	if _, err := p.Move(context.Background(), foolsMate); !errors.Is(err, ErrGameOver) {
		t.Errorf("error = %v, want ErrGameOver", err)
	}
	if calls.Load() != 0 {
		t.Error("the model was called for a finished game")
	}
}

// If the request that asked for the move goes away, stop calling the model
// and still return a legal move.
func TestPlayerStopsWhenTheRequestIsCancelled(t *testing.T) {
	client, calls := script(hang)
	p, _, _ := newTestPlayer(client)
	p.attemptTimeout = 5 * time.Second

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	res, err := p.Move(ctx, opening)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second || calls.Load() != 1 || res.PlayedBy != PlayedByFallback {
		t.Errorf("took %v with %d calls, played by %s; want a quick fallback after 1 call", time.Since(start), calls.Load(), res.PlayedBy)
	}
	legalAfter(t, opening.Moves, res.Move)
}
