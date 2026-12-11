// Package enginetest provides a fake chess engine that speaks UCI, so tests
// exercise the real process code (os/exec, pipes, deadlines, kills) without
// any engine binary.
//
// The fake runs inside the test binary itself: a test package's TestMain calls
// RunIfFake first, and Setup returns an engine.Setup whose program is the test
// binary with an environment variable naming the fake's behaviour.
package enginetest

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

// modeVar carries the fake's behaviour to the child process.
const modeVar = "DOPAMINE_FAKE_UCI_ENGINE"

// Modes the fake understands. A mode is a name, optionally followed by ":"
// and an argument.
const (
	// First answers every search with the first legal move (sorted UCI).
	First = "first"
	// Script answers with the first move of its comma-separated list that is
	// legal in the position, else the first legal move: "script:f2f3,g2g4".
	Script = "script"
	// Slow is First after sleeping, to keep searches overlapping: "slow:200ms".
	Slow = "slow"
	// Illegal always answers with a move that is never legal.
	Illegal = "illegal"
	// Garbage prints junk lines and malformed bestmoves, then the first legal move.
	Garbage = "garbage"
	// GarbageOnly prints junk lines and malformed bestmoves and nothing valid.
	GarbageOnly = "garbage-only"
	// StopAnswers searches "forever" but answers as soon as it receives "stop".
	StopAnswers = "stop-answers"
	// Silent never answers a search, not even after "stop".
	Silent = "silent"
	// Crash exits in the middle of a search.
	Crash = "crash"
	// NoUCIOK never finishes the handshake.
	NoUCIOK = "no-uciok"
	// NoNodes ignores "go nodes" limits, like GNU Chess: such a search only
	// ends at "stop". Depth and movetime searches answer at once.
	NoNodes = "no-nodes"
)

// Setup returns an engine setup that runs the fake in the given mode.
func Setup(key, mode string) engine.Setup {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return engine.Setup{
		Key:     key,
		Path:    exe,
		Args:    []string{"-test.run=^$"}, // if RunIfFake were skipped, run no tests
		Env:     []string{modeVar + "=" + mode},
		Options: []engine.Option{{Name: "Threads", Value: "1"}, {Name: "Hash", Value: "16"}},
		// Short, so a fake that never finishes the handshake fails fast.
		StartTimeout: time.Second,
	}
}

// RunIfFake turns the process into the fake engine when the mode variable is
// set, and never returns in that case. Call it first in TestMain.
func RunIfFake() {
	mode, ok := os.LookupEnv(modeVar)
	if !ok {
		return
	}
	run(mode)
	os.Exit(0)
}

func run(mode string) {
	name, arg, _ := strings.Cut(mode, ":")
	out := bufio.NewWriter(os.Stdout)
	say := func(format string, a ...any) {
		fmt.Fprintf(out, format+"\n", a...)
		out.Flush()
	}
	var moves []string
	stop := make(chan struct{}, 1)

	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		// Everything received goes to stderr, which the server logs: tests
		// read the log to see exactly what reached the engine.
		fmt.Fprintf(os.Stderr, "recv %s\n", line)
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "uci":
			// Tests check that no server secret reaches an engine's environment.
			if os.Getenv("DATABASE_URL") != "" {
				fmt.Fprintln(os.Stderr, "secret-in-environment")
			}
			if name == NoUCIOK {
				continue
			}
			say("id name Fake UCI Engine")
			say("id author Dopamine Chess tests")
			say("option name Threads type spin default 1 min 1 max 512")
			say("option name Hash type spin default 16 min 1 max 1024")
			say("uciok")
		case "isready":
			say("readyok")
		case "position":
			moves = nil
			if i := slices.Index(fields, "moves"); i >= 0 {
				moves = slices.Clone(fields[i+1:])
			}
		case "go":
			if name == NoNodes {
				if slices.Contains(fields, "nodes") {
					go search(StopAnswers, "", moves, say, stop)
				} else {
					go search(First, "", moves, say, stop)
				}
				continue
			}
			go search(name, arg, moves, say, stop)
		case "stop":
			select {
			case stop <- struct{}{}:
			default:
			}
		case "quit":
			return
		}
	}
}

func search(name, arg string, moves []string, say func(string, ...any), stop chan struct{}) {
	legal := func() []string {
		pos, err := rules.Replay(moves)
		if err != nil || len(pos.LegalMoves) == 0 {
			return []string{"0000"}
		}
		return pos.LegalMoves
	}
	switch name {
	case First:
		say("info depth 1 score cp 0")
		say("bestmove %s", legal()[0])
	case Script:
		l := legal()
		for _, m := range strings.Split(arg, ",") {
			if slices.Contains(l, m) {
				say("bestmove %s", m)
				return
			}
		}
		say("bestmove %s", l[0])
	case Slow:
		d, err := time.ParseDuration(arg)
		if err != nil {
			d = 100 * time.Millisecond
		}
		time.Sleep(d)
		say("bestmove %s", legal()[0])
	case Illegal:
		say("bestmove e1e8")
	case Garbage, GarbageOnly:
		say("hello there")
		say("")
		say("bestmove")
		say("bestmovee2e4")
		say("info string bestmove e2e4") // an info line mentioning bestmove is not an answer
		if name == Garbage {
			say("bestmove %s ponder a7a6", legal()[0])
		}
	case StopAnswers:
		<-stop
		say("bestmove %s", legal()[0])
	case Silent:
		select {}
	case Crash:
		say("info depth 1")
		os.Exit(3)
	}
}
