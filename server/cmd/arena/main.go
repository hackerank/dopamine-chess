// Command arena plays one game between two engine levels and prints the moves
// in SAN, the result and each side's average time per move. It runs inside
// the Docker image, where the engines are:
//
//	docker run --rm --entrypoint arena dopamine-chess -white maia:1100 -black stockfish:1320
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Engine and fallback logs go to stderr; the game goes to stdout.
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	dir := os.Getenv("ENGINE_DIR")
	if dir == "" {
		dir = "/opt/engines"
	}
	engines, setups := engine.Catalog(dir)
	if err := run(ctx, os.Stdout, logger, engines, setups, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "arena:", err)
		os.Exit(2)
	}
}

// side is one player: an engine level and its running totals.
type side struct {
	engine    engine.Engine
	level     engine.Level
	moves     int
	fallbacks int
	total     time.Duration
}

func (s *side) name() string { return s.engine.Name + " " + s.level.Label }

func run(ctx context.Context, out io.Writer, logger *slog.Logger, engines []engine.Engine, setups []engine.Setup, args []string) error {
	fs := flag.NewFlagSet("arena", flag.ContinueOnError)
	fs.SetOutput(out)
	whiteArg := fs.String("white", "", "white's engine and level, such as maia:1100")
	blackArg := fs.String("black", "", "black's engine and level, such as stockfish:1320")
	maxPlies := fs.Int("max-plies", 300, "stop an unfinished game after this many half-moves")
	if err := fs.Parse(args); err != nil {
		return err
	}
	white, err := pick(engines, *whiteArg)
	if err != nil {
		return fmt.Errorf("-white: %w", err)
	}
	black, err := pick(engines, *blackArg)
	if err != nil {
		return fmt.Errorf("-black: %w", err)
	}

	m := engine.NewManager(engine.Config{Engines: engines, Setups: setups, MaxSearches: 2, Logger: logger})
	defer m.Close()
	player := bots.NewPlayer(m, logger)

	fmt.Fprintf(out, "White: %s\nBlack: %s\n\n", white.name(), black.name())
	var moves []string
	pos, _ := rules.Replay(nil)
	for ply := 0; pos.Status == rules.StatusPlaying && ply < *maxPlies; ply++ {
		s := white
		if ply%2 == 1 {
			s = black
		}
		started := time.Now()
		res, err := player.Move(ctx, bots.Request{
			GameID: "arena", Ply: ply, Engine: s.engine.ID, Level: s.level.ID, Moves: moves,
		})
		if err != nil {
			return fmt.Errorf("ply %d: %w", ply, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.total += time.Since(started)
		s.moves++
		if res.PlayedBy == bots.PlayedByFallback {
			s.fallbacks++
		}
		moves = append(moves, res.Move)
		if pos, err = rules.Replay(moves); err != nil {
			return fmt.Errorf("ply %d: %w", ply, err) // cannot happen: the Player only plays legal moves
		}
		printMove(out, ply, pos.SAN[ply], res.PlayedBy == bots.PlayedByFallback)
	}
	if len(moves)%2 == 1 {
		fmt.Fprintln(out)
	}

	fmt.Fprintf(out, "\nResult: %s\n", result(pos, len(moves)))
	for _, s := range []*side{white, black} {
		avg := time.Duration(0)
		if s.moves > 0 {
			avg = s.total / time.Duration(s.moves)
		}
		fmt.Fprintf(out, "%s: %d moves, average %s per move, fallbacks %d\n",
			s.name(), s.moves, avg.Round(time.Millisecond), s.fallbacks)
	}
	return nil
}

// pick finds "engine:level" in the catalog.
func pick(engines []engine.Engine, arg string) (*side, error) {
	id, levelID, ok := strings.Cut(arg, ":")
	if !ok {
		return nil, fmt.Errorf("want engine:level, such as maia:1100, got %q", arg)
	}
	for _, e := range engines {
		if e.ID == id {
			if l, ok := e.Level(levelID); ok {
				return &side{engine: e, level: l}, nil
			}
			return nil, fmt.Errorf("%s has no level %q", id, levelID)
		}
	}
	return nil, errors.New("no engine " + id)
}

// printMove writes "1. e4 e5" style lines, one full move per line. A
// fallback move is marked with a star.
func printMove(out io.Writer, ply int, san string, fallback bool) {
	if fallback {
		san += "*"
	}
	if ply%2 == 0 {
		fmt.Fprintf(out, "%d. %s", ply/2+1, san)
	} else {
		fmt.Fprintf(out, " %s\n", san)
	}
}

func result(pos rules.Position, plies int) string {
	switch pos.Status {
	case rules.StatusCheckmate:
		if pos.Winner == rules.White {
			return "1-0 (checkmate)"
		}
		return "0-1 (checkmate)"
	case rules.StatusPlaying:
		return fmt.Sprintf("unfinished after %d half-moves", plies)
	default:
		return "1/2-1/2 (" + string(pos.Status) + ")"
	}
}
