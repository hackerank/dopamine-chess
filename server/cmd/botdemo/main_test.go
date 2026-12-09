package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
)

// botdemo never calls the real API in tests: a fake client answers.
func TestRunPrintsTheMove(t *testing.T) {
	fake := bots.ClientFunc(func(context.Context, bots.Prompt) (bots.Answer, error) {
		return bots.Answer{Move: "e2e4", Remark: "The centre is mine.", Model: "claude-haiku-5-5", InputTokens: 1000, OutputTokens: 20}, nil
	})
	player := bots.NewPlayer(fake, "claude-haiku-5-5", slog.New(slog.DiscardHandler), &bots.Meter{})

	var out bytes.Buffer
	if err := run(context.Background(), player, bots.StyleAttacker, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"move:      e2e4 (played by bot, 1 attempt(s))", "remark:    The centre is mine.", "tokens:    1000 in, 20 out", "cost:      $0.000110"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if err := run(context.Background(), player, "grandmaster", &out); err == nil {
		t.Error("an unknown style should be refused")
	}
}
