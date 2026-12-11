// Package engine runs chess engines as child processes and talks to them in
// UCI: plain text lines over stdin and stdout. Each process is kept on a short
// leash: one thread, a small hash, a deadline on every search, and a kill when
// it hangs or dies.
//
// Engines are programs we did not write, so their output is untrusted: the
// bots package checks every move again with the rules package.
package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Option is one UCI option: "setoption name <Name> value <Value>".
type Option struct {
	Name  string
	Value string
}

// Setup is one engine process: a program, its fixed arguments and the options
// set once after the handshake. Two levels that need different weights files
// (Maia 1100 and Maia 1900) are different setups; levels that differ only in
// per-search options or limits share one.
type Setup struct {
	Key     string   // unique, such as "stockfish" or "maia-1500"
	Path    string   // absolute path of the program; run directly, never through a shell
	Args    []string // fixed arguments
	Env     []string // extra environment, KEY=VALUE
	Options []Option // set once per process
	// StartTimeout bounds the handshake (uci/uciok and the first isready);
	// 0 means DefaultStartTimeout.
	StartTimeout time.Duration
}

// DefaultStartTimeout bounds starting a process and loading its network.
const DefaultStartTimeout = 20 * time.Second

// Limit is what a "go" command searches for. Exactly one field is set.
type Limit struct {
	MoveTime time.Duration // go movetime <ms>
	Depth    int           // go depth <n>
	Nodes    int           // go nodes <n>
}

// GoCommand is the UCI line for the limit.
func (l Limit) GoCommand() string {
	switch {
	case l.MoveTime > 0:
		return "go movetime " + strconv.FormatInt(l.MoveTime.Milliseconds(), 10)
	case l.Depth > 0:
		return "go depth " + strconv.Itoa(l.Depth)
	case l.Nodes > 0:
		return "go nodes " + strconv.Itoa(l.Nodes)
	}
	return "go depth 1"
}

// Level is one strength of one engine.
type Level struct {
	ID      string   // unique within its engine, such as "1320" or "easy"
	Label   string   // shown to players, such as "Elo 1320" or "Easy"
	Setup   string   // the Setup.Key that plays it
	Options []Option // set before each search when they differ from the last
	Limit   Limit
	// Deadline is how long a search may take before "stop", then a kill.
	Deadline time.Duration
}

// Engine is one opponent with its levels and credits.
type Engine struct {
	ID          string // such as "stockfish"; matches the bot's style in the database
	Name        string
	Description string
	Version     string
	License     string
	Source      string // URL
	Levels      []Level
}

// Level returns the engine's level with the given id.
func (e Engine) Level(id string) (Level, bool) {
	for _, l := range e.Levels {
		if l.ID == id {
			return l, true
		}
	}
	return Level{}, false
}

var (
	// ErrTimeout: no bestmove before the deadline, not even after "stop".
	ErrTimeout = errors.New("engine: no bestmove before the deadline")
	// ErrExited: the process ended (crashed or quit) before answering.
	ErrExited = errors.New("engine: the process exited")
	// ErrNoMove: the engine answered "bestmove (none)" or something unreadable.
	ErrNoMove = errors.New("engine: no usable bestmove")
	// ErrUnknownLevel: no such engine or level.
	ErrUnknownLevel = errors.New("engine: unknown engine or level")
	// ErrUnavailable: the engine failed its startup check, or engines are off.
	ErrUnavailable = errors.New("engine: unavailable")
	// ErrBadMove: a move in the history is not plain UCI; it never reaches the engine.
	ErrBadMove = errors.New("engine: a move in the history is not UCI")
)

// isUCIMove reports whether s is a plain UCI move such as e2e4 or e7e8q. Only
// such strings are ever written to an engine: no spaces, no newlines, nothing
// that could start another command.
func isUCIMove(s string) bool {
	if len(s) != 4 && len(s) != 5 {
		return false
	}
	if s[0] < 'a' || s[0] > 'h' || s[1] < '1' || s[1] > '8' ||
		s[2] < 'a' || s[2] > 'h' || s[3] < '1' || s[3] > '8' {
		return false
	}
	return len(s) == 4 || strings.ContainsRune("qrbn", rune(s[4]))
}

// positionCommand is the UCI position line for a game's moves.
func positionCommand(moves []string) (string, error) {
	for i, m := range moves {
		if !isUCIMove(m) {
			return "", fmt.Errorf("%w: move %d", ErrBadMove, i)
		}
	}
	if len(moves) == 0 {
		return "position startpos", nil
	}
	return "position startpos moves " + strings.Join(moves, " "), nil
}
