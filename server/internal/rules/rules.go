// Package rules is the single place where the rules of chess live.
//
// It replays a game's move history from the standard starting position and
// describes the result. It answers "is this move legal?", never "which move
// is best?". The chess library it wraps never appears in the exported API,
// so it can be swapped without touching callers.
package rules

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/corentings/chess/v2"
)

// Color is a side: "white" or "black".
type Color string

const (
	White Color = "white"
	Black Color = "black"
)

// Status says whether the game goes on and, if not, why it ended.
type Status string

const (
	StatusPlaying              Status = "playing"
	StatusCheckmate            Status = "checkmate"
	StatusStalemate            Status = "stalemate"
	StatusThreefold            Status = "threefold"
	StatusFiftyMove            Status = "fifty-move"
	StatusInsufficientMaterial Status = "insufficient-material"
)

// Position describes the game after replaying its moves.
type Position struct {
	FEN        string
	Turn       Color    // side to move
	LegalMoves []string // UCI, sorted; empty once the game is over
	SAN        []string // every move played, in standard algebraic notation
	Check      bool     // the side to move is in check
	Status     Status
	Winner     Color // White or Black on checkmate, "" otherwise
}

// Reason says why a move was rejected.
type Reason string

const (
	ReasonMalformed Reason = "malformed move"
	ReasonIllegal   Reason = "illegal move"
	ReasonGameOver  Reason = "game is over"
)

// MoveError reports the first move in a history that could not be played.
type MoveError struct {
	Index  int    // position in the list, counting from 0
	Move   string // the move as it was sent
	Reason Reason
}

func (e *MoveError) Error() string {
	return fmt.Sprintf("move %d (%q): %s", e.Index, e.Move, e.Reason)
}

// uciMove is the only move format we accept: from-square, to-square and an
// optional lowercase promotion piece. We check it ourselves because the
// library's decoder validates only the first square.
var uciMove = regexp.MustCompile(`^[a-h][1-8][a-h][1-8][qrbn]?$`)

// Replay plays moves (UCI, such as "e2e4" or "e7e8q") from the standard
// starting position. The only error it returns is a *MoveError.
func Replay(moves []string) (Position, error) {
	return replay(chess.NewGame(), moves)
}

// replayFrom is Replay from any position; tests use it to set up endgames.
func replayFrom(fen string, moves []string) (Position, error) {
	start, err := chess.FEN(fen)
	if err != nil {
		return Position{}, fmt.Errorf("parsing FEN %q: %w", fen, err)
	}
	return replay(chess.NewGame(start), moves)
}

func replay(game *chess.Game, moves []string) (Position, error) {
	san := make([]string, 0, len(moves))
	inCheck := false
	status, winner := evaluate(game)

	for i, text := range moves {
		if status != StatusPlaying {
			return Position{}, &MoveError{Index: i, Move: text, Reason: ReasonGameOver}
		}

		if !uciMove.MatchString(text) {
			return Position{}, &MoveError{Index: i, Move: text, Reason: ReasonMalformed}
		}

		before := game.Position()
		move, err := chess.UCINotation{}.Decode(before, text)
		if err != nil {
			return Position{}, &MoveError{Index: i, Move: text, Reason: ReasonMalformed}
		}
		if err := game.Move(move, nil); err != nil {
			return Position{}, &MoveError{Index: i, Move: text, Reason: ReasonIllegal}
		}

		// SAN depends on the position the move was played from (for
		// disambiguation such as "Rah6"), so encode it against that.
		san = append(san, chess.AlgebraicNotation{}.Encode(before, move))
		inCheck = move.HasTag(chess.Check)
		status, winner = evaluate(game)
	}

	return describe(game, san, inCheck, status, winner), nil
}

// evaluate reports whether the game has ended and who won.
//
// Order matters when two endings arrive on the same move: checkmate and
// stalemate come first (as in the FIDE rules), then the draws.
func evaluate(game *chess.Game) (Status, Color) {
	switch game.Method() {
	case chess.Checkmate:
		// The side to move has been mated, so the other side wins.
		return StatusCheckmate, opponent(colorOf(game.Position().Turn()))
	case chess.Stalemate:
		return StatusStalemate, ""
	}

	// The library treats threefold repetition and the fifty-move rule as draws a
	// player may claim. We end the game as soon as they become claimable.
	draws := game.EligibleDraws()
	switch {
	case slices.Contains(draws, chess.ThreefoldRepetition):
		return StatusThreefold, ""
	case slices.Contains(draws, chess.FiftyMoveRule):
		return StatusFiftyMove, ""
	}

	if game.Method() == chess.InsufficientMaterial {
		return StatusInsufficientMaterial, ""
	}
	return StatusPlaying, ""
}

// describe converts the library's game into our own Position type.
func describe(game *chess.Game, san []string, inCheck bool, status Status, winner Color) Position {
	legal := []string{}
	if status == StatusPlaying {
		for _, m := range game.ValidMoves() {
			legal = append(legal, m.String())
		}
		slices.Sort(legal)
	}

	return Position{
		FEN:        game.FEN(),
		Turn:       colorOf(game.Position().Turn()),
		LegalMoves: legal,
		SAN:        san,
		Check:      inCheck,
		Status:     status,
		Winner:     winner,
	}
}

func colorOf(c chess.Color) Color {
	if c == chess.Black {
		return Black
	}
	return White
}

func opponent(c Color) Color {
	if c == White {
		return Black
	}
	return White
}
