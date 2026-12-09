// Command botdemo asks the real bot for one move from the starting position
// and prints the move, the remark, the latency, the tokens and the cost.
//
//	make botdemo                      # reads ANTHROPIC_API_KEY from .env
//	make botdemo ARGS='-style=coach'
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
)

func main() {
	style := flag.String("style", "attacker", "bot style: attacker, defender or coach")
	flag.Parse()

	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		fmt.Fprintln(os.Stderr, "ANTHROPIC_API_KEY is not set: add it to .env and run `make botdemo`")
		os.Exit(2)
	}
	model := os.Getenv("BOT_MODEL")
	if model == "" {
		model = "claude-haiku-5-5"
	}

	// The per-call log lines (with cost) go to stderr; the answer to stdout.
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	player := bots.NewPlayer(bots.NewAnthropicClient(key, model), model, logger, &bots.Meter{})

	if err := run(context.Background(), player, bots.Style(*style), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "botdemo:", err)
		os.Exit(1)
	}
}

// run asks player for the first move of a game and prints what came back.
func run(ctx context.Context, player *bots.Player, style bots.Style, out io.Writer) error {
	switch style {
	case bots.StyleAttacker, bots.StyleDefender, bots.StyleCoach:
	default:
		return fmt.Errorf("unknown style %q: use attacker, defender or coach", style)
	}

	res, err := player.Move(ctx, bots.Request{GameID: "botdemo", Ply: 0, Style: style})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "style:     %s\n", style)
	fmt.Fprintf(out, "model:     %s\n", res.Model)
	fmt.Fprintf(out, "move:      %s (played by %s, %d attempt(s))\n", res.Move, res.PlayedBy, res.Attempts)
	fmt.Fprintf(out, "remark:    %s\n", res.Remark)
	fmt.Fprintf(out, "latency:   %d ms\n", res.LatencyMS)
	fmt.Fprintf(out, "tokens:    %d in, %d out\n", res.InputTokens, res.OutputTokens)
	fmt.Fprintf(out, "cost:      $%.6f\n", bots.USD(res.CostNanoUSD))
	return nil
}
