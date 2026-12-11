package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

// answer is a fake Chooser that always proposes move.
func answer(move string) Chooser {
	return ChooserFunc(func(context.Context, Request, []string) (string, error) { return move, nil })
}

// failWith is a fake Chooser that always fails.
func failWith(err error) Chooser {
	return ChooserFunc(func(context.Context, Request, []string) (string, error) { return "", err })
}

// hang is a fake Chooser that never answers until its context ends.
var hang = ChooserFunc(func(ctx context.Context, _ Request, _ []string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
})

func newTestPlayer(c Chooser) (*Player, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	p := NewPlayer(c, slog.New(slog.NewJSONHandler(logs, nil)))
	p.timeout = 50 * time.Millisecond
	p.randomIndex = func(int) int { return 0 } // the first legal move, so tests know it
	return p, logs
}

// The start position's legal moves come sorted, so index 0 is "a2a3".
const firstLegalAtStart = "a2a3"

func TestPlayerMoves(t *testing.T) {
	tests := []struct {
		name         string
		chooser      Chooser
		wantMove     string
		wantPlayedBy PlayedBy
		wantReason   string
	}{
		{"a legal answer is played", answer("e2e4"), "e2e4", PlayedByBot, ""},
		{"letter case is ignored", answer("E2E4"), "e2e4", PlayedByBot, ""},
		{"surrounding spaces are ignored", answer(" g1f3\n"), "g1f3", PlayedByBot, ""},
		{"an illegal answer falls back", answer("e2e5"), firstLegalAtStart, PlayedByFallback, "illegal_move"},
		{"garbage falls back", answer("hello"), firstLegalAtStart, PlayedByFallback, "illegal_move"},
		{"an empty answer falls back", answer(""), firstLegalAtStart, PlayedByFallback, "illegal_move"},
		{"an error falls back", failWith(errors.New("engine crashed")), firstLegalAtStart, PlayedByFallback, "error"},
		{"a timeout falls back", hang, firstLegalAtStart, PlayedByFallback, "timeout"},
		{"no chooser (kill switch) plays random", nil, firstLegalAtStart, PlayedByFallback, "disabled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newTestPlayer(tt.chooser)
			res, err := p.Move(context.Background(), Request{GameID: "g1", Ply: 0, Engine: "fake", Level: "1"})
			if err != nil {
				t.Fatalf("Move: %v", err)
			}
			if res.Move != tt.wantMove || res.PlayedBy != tt.wantPlayedBy || res.Reason != tt.wantReason {
				t.Errorf("got (%q, %q, %q), want (%q, %q, %q)",
					res.Move, res.PlayedBy, res.Reason, tt.wantMove, tt.wantPlayedBy, tt.wantReason)
			}
			// Whatever happened, the move must be legal.
			if _, err := rules.Replay([]string{res.Move}); err != nil {
				t.Errorf("played an illegal move %q: %v", res.Move, err)
			}
		})
	}
}

func TestChooserSeesOnlyServerData(t *testing.T) {
	var gotReq Request
	var gotLegal []string
	spy := ChooserFunc(func(_ context.Context, req Request, legal []string) (string, error) {
		gotReq, gotLegal = req, legal
		return "e7e5", nil
	})
	p, _ := newTestPlayer(spy)
	req := Request{GameID: "g1", Ply: 1, Engine: "fake", Level: "1", Moves: []string{"e2e4"}}
	if _, err := p.Move(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	pos, _ := rules.Replay([]string{"e2e4"})
	if !slices.Equal(gotLegal, pos.LegalMoves) {
		t.Errorf("legal moves passed to the chooser differ from the rules package's")
	}
	if !slices.Equal(gotReq.Moves, []string{"e2e4"}) || gotReq.Engine != "fake" || gotReq.Level != "1" {
		t.Errorf("request = %+v", gotReq)
	}
}

func TestPlayerRefusesBadHistoryAndFinishedGames(t *testing.T) {
	p, _ := newTestPlayer(answer("e2e4"))
	if _, err := p.Move(context.Background(), Request{Moves: []string{"e2e5"}}); err == nil {
		t.Error("an illegal history should be an error, not a move")
	}
	fools := []string{"f2f3", "e7e5", "g2g4", "d8h4"}
	if _, err := p.Move(context.Background(), Request{Moves: fools}); !errors.Is(err, ErrGameOver) {
		t.Errorf("after mate: err = %v, want ErrGameOver", err)
	}
}

func TestPlayerLogsOneLinePerMove(t *testing.T) {
	p, logs := newTestPlayer(answer("e2e5"))
	if _, err := p.Move(context.Background(), Request{GameID: "g7", Ply: 0, Engine: "fake", Level: "1"}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want 1 log line, got %d:\n%s", len(lines), logs)
	}
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &line); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"game", "ply", "engine", "engine_level", "move", "played_by", "reason", "latency_ms"} {
		if _, ok := line[key]; !ok {
			t.Errorf("log line has no %q: %s", key, lines[0])
		}
	}
	if line["level"] != "WARN" || line["msg"] != "bot fallback" {
		t.Errorf("a fallback should log a WARN 'bot fallback', got %v %v", line["level"], line["msg"])
	}
}

func TestCancelledRequestStillGetsALegalMove(t *testing.T) {
	// The caller gave up: there is nobody to answer, but Move must still
	// return promptly and never an illegal move.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p, _ := newTestPlayer(hang)
	res, err := p.Move(ctx, Request{})
	if err != nil {
		t.Fatal(err)
	}
	if res.PlayedBy != PlayedByFallback {
		t.Errorf("PlayedBy = %q, want fallback", res.PlayedBy)
	}
}
