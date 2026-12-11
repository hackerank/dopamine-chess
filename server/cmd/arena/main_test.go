package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/engine/enginetest"
)

func TestMain(m *testing.M) {
	enginetest.RunIfFake()
	os.Exit(m.Run())
}

// Two scripted fakes play Fool's Mate: 1.f3 e5 2.g4 Qh4#.
func foolsMateCatalog() ([]engine.Engine, []engine.Setup) {
	level := func(setup string) []engine.Level {
		return []engine.Level{{ID: "1", Label: "One", Setup: setup, Limit: engine.Limit{Depth: 1}, Deadline: time.Second}}
	}
	return []engine.Engine{
			{ID: "white-fake", Name: "White Fake", Levels: level("w")},
			{ID: "black-fake", Name: "Black Fake", Levels: level("b")},
		}, []engine.Setup{
			enginetest.Setup("w", "script:f2f3,g2g4"),
			enginetest.Setup("b", "script:e7e5,d8h4"),
		}
}

func TestArenaPlaysAGameToTheEnd(t *testing.T) {
	engines, setups := foolsMateCatalog()
	var out bytes.Buffer
	err := run(context.Background(), &out, slog.New(slog.DiscardHandler), engines, setups,
		[]string{"-white", "white-fake:1", "-black", "black-fake:1"})
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	got := out.String()
	for _, want := range []string{
		"White: White Fake One", "Black: Black Fake One",
		"1. f3 e5", "2. g4 Qh4#",
		"Result: 0-1 (checkmate)",
		"White Fake One: 2 moves, average",
		"Black Fake One: 2 moves, average",
		"fallbacks 0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestArenaRejectsUnknownLevels(t *testing.T) {
	engines, setups := foolsMateCatalog()
	for _, args := range [][]string{
		{"-white", "nope:1", "-black", "black-fake:1"},
		{"-white", "white-fake:9", "-black", "black-fake:1"},
		{"-white", "white-fake", "-black", "black-fake:1"},
		{"-black", "black-fake:1"},
	} {
		var out bytes.Buffer
		if err := run(context.Background(), &out, slog.New(slog.DiscardHandler), engines, setups, args); err == nil {
			t.Errorf("%q: want an error", args)
		}
	}
}
