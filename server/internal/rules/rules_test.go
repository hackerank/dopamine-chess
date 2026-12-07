package rules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// Positions used by several castling tests.
const (
	// Both sides can castle both ways.
	castleAll = "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1"
	// Lines for the castling-under-attack tests: a black rook on the e-, f-, d-, g- or c-file.
	castleOutOfCheck   = "4r1k1/8/8/8/8/8/8/R3K2R w KQ - 0 1" // e1 attacked
	castleThroughF1    = "5rk1/8/8/8/8/8/8/R3K2R w KQ - 0 1"  // f1 attacked
	castleThroughD1    = "3rk3/8/8/8/8/8/8/R3K2R w KQ - 0 1"  // d1 attacked
	castleIntoG1       = "6rk/8/8/8/8/8/8/R3K2R w KQ - 0 1"   // g1 attacked
	castleIntoC1       = "2r3k1/8/8/8/8/8/8/R3K2R w KQ - 0 1" // c1 attacked
	promotionLine      = "h2h4 g7g5 h4g5 h7h6 g5h6 f8g7 h6g7 e7e6"
	foolsMate          = "f2f3 e7e5 g2g4 d8h4"
	scholarsMate       = "e2e4 e7e5 f1c4 b8c6 d1h5 g8f6 h5f7"
	samLoydStalemate   = "e2e3 a7a5 d1h5 a8a6 h5a5 h7h5 h2h4 a6h6 a5c7 f7f6 c7d7 e8f7 d7b7 d8d3 b7b8 d3h7 b8c8 f7g6 c8e6"
	enPassantAvailable = "e2e4 a7a6 e4e5 d7d5"
	threefoldLine      = "g1f3 g8f6 f3g1 f6g8 g1f3 g8f6 f3g1 f6g8"
	// White to move with the half-move clock at 99: one quiet move reaches 100.
	fiftyMoveEdge = "4k3/8/8/8/8/8/8/R3K3 w - - 99 60"
)

// play splits a space-separated move list; play("") is an empty game.
func play(moves string) []string {
	return strings.Fields(moves)
}

// replayCase replays from the start position, or from fen when it is set.
func replayCase(fen string, moves []string) (Position, error) {
	if fen == "" {
		return Replay(moves)
	}
	return replayFrom(fen, moves)
}

func placement(fen string) string {
	return strings.Fields(fen)[0]
}

// replayTest is one row of TestReplay.
type replayTest struct {
	name  string
	fen   string // "" means the standard starting position
	moves string

	// Always checked.
	wantStatus Status
	wantTurn   Color
	wantCheck  bool
	wantWinner Color

	// Checked when set.
	wantFEN       string
	wantPlacement string
	wantSAN       []string
	wantLegal     int      // exact number of legal moves
	legalIncludes []string // moves that must be legal
	legalExcludes []string // moves that must not be legal
}

func TestReplay(t *testing.T) {
	tests := []replayTest{
		{
			name:       "start position",
			wantStatus: StatusPlaying, wantTurn: White,
			wantFEN:   startFEN,
			wantSAN:   []string{},
			wantLegal: 20,
		},

		// Castling.
		{
			name:       "both sides castle kingside in a real game",
			moves:      "e2e4 e7e5 g1f3 g8f6 f1c4 f8c5 e1g1 e8g8",
			wantStatus: StatusPlaying, wantTurn: White,
			wantPlacement: "rnbq1rk1/pppp1ppp/5n2/2b1p3/2B1P3/5N2/PPPP1PPP/RNBQ1RK1",
			wantSAN:       []string{"e4", "e5", "Nf3", "Nf6", "Bc4", "Bc5", "O-O", "O-O"},
		},
		{
			name: "all four castling moves are offered", fen: castleAll,
			wantStatus: StatusPlaying, wantTurn: White,
			legalIncludes: []string{"e1g1", "e1c1"},
			legalExcludes: []string{"e1h1", "e1a1"}, // king-takes-rook is not how UCI writes castling
		},
		{
			name: "white castles kingside", fen: castleAll, moves: "e1g1",
			wantStatus: StatusPlaying, wantTurn: Black,
			wantPlacement: "r3k2r/8/8/8/8/8/8/R4RK1",
			wantSAN:       []string{"O-O"},
		},
		{
			name: "white castles queenside", fen: castleAll, moves: "e1c1",
			wantStatus: StatusPlaying, wantTurn: Black,
			wantPlacement: "r3k2r/8/8/8/8/8/8/2KR3R",
			wantSAN:       []string{"O-O-O"},
		},
		{
			name: "black castles kingside", fen: strings.Replace(castleAll, " w ", " b ", 1), moves: "e8g8",
			wantStatus: StatusPlaying, wantTurn: White,
			wantPlacement: "r4rk1/8/8/8/8/8/8/R3K2R",
			wantSAN:       []string{"O-O"},
		},
		{
			name: "black castles queenside", fen: strings.Replace(castleAll, " w ", " b ", 1), moves: "e8c8",
			wantStatus: StatusPlaying, wantTurn: White,
			wantPlacement: "2kr3r/8/8/8/8/8/8/R3K2R",
			wantSAN:       []string{"O-O-O"},
		},
		{
			name: "only the attacked side is refused: d1 attacked, kingside still fine", fen: castleThroughD1,
			wantStatus: StatusPlaying, wantTurn: White,
			legalIncludes: []string{"e1g1"},
			legalExcludes: []string{"e1c1"},
		},
		{
			name: "kingside rook moved and back: queenside castling still allowed", fen: castleAll,
			moves:      "h1h2 a8a7 h2h1 a7a8 e1c1",
			wantStatus: StatusPlaying, wantTurn: Black,
			wantSAN: []string{"Rh2", "Ra7", "Rh1", "Ra8", "O-O-O"},
		},
		{
			name: "queenside rook moved and back: kingside castling still allowed", fen: castleAll,
			moves:      "a1a2 h8h7 a2a1 h7h8 e1g1",
			wantStatus: StatusPlaying, wantTurn: Black,
			wantSAN: []string{"Ra2", "Rh7", "Ra1", "Rh8", "O-O"},
		},

		// En passant.
		{
			name: "en passant is offered right after the double step", moves: enPassantAvailable,
			wantStatus: StatusPlaying, wantTurn: White,
			legalIncludes: []string{"e5d6"},
		},
		{
			name: "en passant removes the passed pawn", moves: enPassantAvailable + " e5d6",
			wantStatus: StatusPlaying, wantTurn: Black,
			wantPlacement: "rnbqkbnr/1pp1pppp/p2P4/8/8/8/PPPP1PPP/RNBQKBNR",
			wantSAN:       []string{"e4", "a6", "e5", "d5", "exd6"},
		},
		{
			name: "en passant is gone one move later", moves: enPassantAvailable + " g1f3 b8c6",
			wantStatus: StatusPlaying, wantTurn: White,
			legalExcludes: []string{"e5d6"},
		},

		// Promotion to each piece.
		promotionCase("q", "Q"),
		promotionCase("r", "R"),
		promotionCase("b", "B"),
		promotionCase("n", "N"),
		{
			name: "promotion offers all four pieces and never a bare pawn move", moves: promotionLine,
			wantStatus: StatusPlaying, wantTurn: White,
			legalIncludes: []string{"g7h8q", "g7h8r", "g7h8b", "g7h8n"},
			legalExcludes: []string{"g7h8"},
		},

		// Check and checkmate.
		{
			name: "check that is not mate", moves: "e2e4 f7f6 d1h5",
			wantStatus: StatusPlaying, wantTurn: Black, wantCheck: true,
			wantSAN: []string{"e4", "f6", "Qh5+"},
		},
		{
			name: "Fool's Mate", moves: foolsMate,
			wantStatus: StatusCheckmate, wantTurn: White, wantCheck: true, wantWinner: Black,
			wantSAN: []string{"f3", "e5", "g4", "Qh4#"},
		},
		{
			name: "Scholar's Mate", moves: scholarsMate,
			wantStatus: StatusCheckmate, wantTurn: Black, wantCheck: true, wantWinner: White,
			wantSAN: []string{"e4", "e5", "Bc4", "Nc6", "Qh5", "Nf6", "Qxf7#"},
		},
		{
			name: "checkmate on the hundredth half-move beats the fifty-move rule",
			fen:  "k7/8/1K6/8/8/8/8/7R w - - 99 80", moves: "h1h8",
			wantStatus: StatusCheckmate, wantTurn: Black, wantCheck: true, wantWinner: White,
			wantSAN: []string{"Rh8#"},
		},

		// Stalemate.
		{
			name: "Sam Loyd's ten-move stalemate", moves: samLoydStalemate,
			wantStatus: StatusStalemate, wantTurn: Black,
			wantSAN: []string{
				"e3", "a5", "Qh5", "Ra6", "Qxa5", "h5", "h4", "Rah6", "Qxc7", "f6",
				"Qxd7+", "Kf7", "Qxb7", "Qd3", "Qxb8", "Qh7", "Qxc8", "Kg6", "Qe6",
			},
		},

		// Insufficient material.
		{
			name: "king against king after the last capture",
			fen:  "4k3/8/8/8/8/8/3q4/4K3 w - - 0 1", moves: "e1d2",
			wantStatus: StatusInsufficientMaterial, wantTurn: Black,
			wantSAN: []string{"Kxd2"},
		},
		{
			name: "king and bishop against king",
			fen:  "4k3/8/8/8/8/8/3q4/4KB2 w - - 0 1", moves: "e1d2",
			wantStatus: StatusInsufficientMaterial, wantTurn: Black,
			wantSAN: []string{"Kxd2"},
		},
		{
			name: "bare kings are a draw before any move", fen: "4k3/8/8/8/8/8/8/4K3 w - - 0 1",
			wantStatus: StatusInsufficientMaterial, wantTurn: White,
		},
		{
			name: "king and rook against king is enough to play on", fen: "4k3/8/8/8/8/8/8/R3K3 w - - 0 1",
			wantStatus: StatusPlaying, wantTurn: White,
		},

		// Draws that end the game automatically, without a claim.
		{
			name: "threefold repetition ends the game", moves: threefoldLine,
			wantStatus: StatusThreefold, wantTurn: White,
			wantSAN: []string{"Nf3", "Nf6", "Ng1", "Ng8", "Nf3", "Nf6", "Ng1", "Ng8"},
		},
		{
			name: "the same position twice is not yet a draw", moves: "g1f3 g8f6 f3g1 f6g8 g1f3 g8f6 f3g1",
			wantStatus: StatusPlaying, wantTurn: Black,
		},
		{
			name: "fifty-move rule ends the game on the hundredth half-move",
			fen:  fiftyMoveEdge, moves: "a1a2",
			wantStatus: StatusFiftyMove, wantTurn: Black,
		},
		{
			name: "ninety-nine half-moves is not yet a draw",
			fen:  "4k3/8/8/8/8/8/8/R3K3 w - - 98 60", moves: "a1a2",
			wantStatus: StatusPlaying, wantTurn: Black,
		},
		{
			name: "a pawn move resets the fifty-move count",
			fen:  "4k3/8/8/8/8/8/P7/R3K3 w - - 99 60", moves: "a2a3",
			wantStatus: StatusPlaying, wantTurn: Black,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := replayCase(tt.fen, play(tt.moves))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got.Status != tt.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tt.wantStatus)
			}
			if got.Turn != tt.wantTurn {
				t.Errorf("Turn = %q, want %q", got.Turn, tt.wantTurn)
			}
			if got.Check != tt.wantCheck {
				t.Errorf("Check = %v, want %v", got.Check, tt.wantCheck)
			}
			if got.Winner != tt.wantWinner {
				t.Errorf("Winner = %q, want %q", got.Winner, tt.wantWinner)
			}

			// Invariants for every position.
			if got.LegalMoves == nil || got.SAN == nil {
				t.Errorf("LegalMoves and SAN must be non-nil (they become JSON arrays)")
			}
			if !slices.IsSorted(got.LegalMoves) {
				t.Errorf("LegalMoves are not sorted: %v", got.LegalMoves)
			}
			if got.Status != StatusPlaying && len(got.LegalMoves) != 0 {
				t.Errorf("game is over (%s) but LegalMoves = %v", got.Status, got.LegalMoves)
			}
			if len(got.SAN) != len(play(tt.moves)) {
				t.Errorf("len(SAN) = %d, want one per move (%d)", len(got.SAN), len(play(tt.moves)))
			}

			if tt.wantFEN != "" && got.FEN != tt.wantFEN {
				t.Errorf("FEN = %q, want %q", got.FEN, tt.wantFEN)
			}
			if tt.wantPlacement != "" && (got.FEN == "" || placement(got.FEN) != tt.wantPlacement) {
				t.Errorf("placement = %q, want %q", got.FEN, tt.wantPlacement)
			}
			if tt.wantSAN != nil && !slices.Equal(got.SAN, tt.wantSAN) {
				t.Errorf("SAN = %v, want %v", got.SAN, tt.wantSAN)
			}
			if tt.wantLegal != 0 && len(got.LegalMoves) != tt.wantLegal {
				t.Errorf("len(LegalMoves) = %d, want %d", len(got.LegalMoves), tt.wantLegal)
			}
			for _, m := range tt.legalIncludes {
				if !slices.Contains(got.LegalMoves, m) {
					t.Errorf("%s should be legal; LegalMoves = %v", m, got.LegalMoves)
				}
			}
			for _, m := range tt.legalExcludes {
				if slices.Contains(got.LegalMoves, m) {
					t.Errorf("%s should not be legal", m)
				}
			}
		})
	}
}

// promotionCase plays the promotion line and then gxh8 promoting to piece.
func promotionCase(piece, sanLetter string) replayTest {
	return replayTest{
		name:       "promotion to " + sanLetter,
		moves:      promotionLine + " g7h8" + piece,
		wantStatus: StatusPlaying, wantTurn: Black,
		wantPlacement: fmt.Sprintf("rnbqk1n%s/pppp1p2/4p3/8/8/8/PPPPPPP1/RNBQKBNR", sanLetter),
		wantSAN:       []string{"h4", "g5", "hxg5", "h6", "gxh6", "Bg7", "hxg7", "e6", "gxh8=" + sanLetter},
	}
}

func TestReplayErrors(t *testing.T) {
	tests := []struct {
		name       string
		fen        string
		moves      string
		wantIndex  int
		wantMove   string
		wantReason Reason
	}{
		// Plainly illegal moves.
		{name: "pawn cannot jump three squares", moves: "e2e5", wantIndex: 0, wantMove: "e2e5", wantReason: ReasonIllegal},
		{name: "black cannot move first", moves: "e7e5", wantIndex: 0, wantMove: "e7e5", wantReason: ReasonIllegal},
		{name: "queen cannot jump over pieces", moves: "e2e4 e7e5 d1d8", wantIndex: 2, wantMove: "d1d8", wantReason: ReasonIllegal},
		{name: "promotion needs a piece letter", moves: promotionLine + " g7h8", wantIndex: 8, wantMove: "g7h8", wantReason: ReasonIllegal},

		// Castling refused.
		{name: "no kingside castling out of check", fen: castleOutOfCheck, moves: "e1g1", wantIndex: 0, wantMove: "e1g1", wantReason: ReasonIllegal},
		{name: "no queenside castling out of check", fen: castleOutOfCheck, moves: "e1c1", wantIndex: 0, wantMove: "e1c1", wantReason: ReasonIllegal},
		{name: "no kingside castling through check", fen: castleThroughF1, moves: "e1g1", wantIndex: 0, wantMove: "e1g1", wantReason: ReasonIllegal},
		{name: "no queenside castling through check", fen: castleThroughD1, moves: "e1c1", wantIndex: 0, wantMove: "e1c1", wantReason: ReasonIllegal},
		{name: "no kingside castling into check", fen: castleIntoG1, moves: "e1g1", wantIndex: 0, wantMove: "e1g1", wantReason: ReasonIllegal},
		{name: "no queenside castling into check", fen: castleIntoC1, moves: "e1c1", wantIndex: 0, wantMove: "e1c1", wantReason: ReasonIllegal},
		{name: "no castling after the king has moved", fen: castleAll, moves: "e1f1 e8f8 f1e1 f8e8 e1g1", wantIndex: 4, wantMove: "e1g1", wantReason: ReasonIllegal},
		{name: "no kingside castling after that rook has moved", fen: castleAll, moves: "h1h2 a8a7 h2h1 a7a8 e1g1", wantIndex: 4, wantMove: "e1g1", wantReason: ReasonIllegal},
		{name: "no queenside castling after that rook has moved", fen: castleAll, moves: "a1a2 h8h7 a2a1 h7h8 e1c1", wantIndex: 4, wantMove: "e1c1", wantReason: ReasonIllegal},
		{name: "castling is not written king-takes-rook", fen: castleAll, moves: "e1h1", wantIndex: 0, wantMove: "e1h1", wantReason: ReasonIllegal},

		// En passant only straight away.
		{name: "en passant one move too late", moves: enPassantAvailable + " g1f3 b8c6 e5d6", wantIndex: 6, wantMove: "e5d6", wantReason: ReasonIllegal},

		// Malformed input.
		{name: "empty string", moves: "e2e4 _", wantIndex: 1, wantMove: "_", wantReason: ReasonMalformed},
		{name: "too short", moves: "e2", wantIndex: 0, wantMove: "e2", wantReason: ReasonMalformed},
		{name: "too long", moves: "e2e4e5", wantIndex: 0, wantMove: "e2e4e5", wantReason: ReasonMalformed},
		{name: "uppercase squares", moves: "E2E4", wantIndex: 0, wantMove: "E2E4", wantReason: ReasonMalformed},
		{name: "rank off the board", moves: "e2e9", wantIndex: 0, wantMove: "e2e9", wantReason: ReasonMalformed},
		{name: "SAN instead of UCI", moves: "e4", wantIndex: 0, wantMove: "e4", wantReason: ReasonMalformed},
		{name: "uppercase promotion letter", moves: promotionLine + " g7h8Q", wantIndex: 8, wantMove: "g7h8Q", wantReason: ReasonMalformed},
		{name: "promotion to a king", moves: promotionLine + " g7h8k", wantIndex: 8, wantMove: "g7h8k", wantReason: ReasonMalformed},
		// The library's decoder checks only the first square; a bad second square
		// wraps around to a real one ("e2m3" reads as e2e4, "e2i1" as e2a2).
		{name: "file off the board on the target square", moves: "e2m3", wantIndex: 0, wantMove: "e2m3", wantReason: ReasonMalformed},
		{name: "file off the board that wraps to an illegal move", moves: "e2i1", wantIndex: 0, wantMove: "e2i1", wantReason: ReasonMalformed},

		// Nothing can be played once the game has ended.
		{name: "no move after checkmate", moves: foolsMate + " a2a3", wantIndex: 4, wantMove: "a2a3", wantReason: ReasonGameOver},
		{name: "no move after stalemate", moves: samLoydStalemate + " g6g5", wantIndex: 19, wantMove: "g6g5", wantReason: ReasonGameOver},
		{name: "no move after insufficient material", fen: "4k3/8/8/8/8/8/3q4/4K3 w - - 0 1", moves: "e1d2 e8e7", wantIndex: 1, wantMove: "e8e7", wantReason: ReasonGameOver},
		{name: "no move after threefold repetition", moves: threefoldLine + " g1f3", wantIndex: 8, wantMove: "g1f3", wantReason: ReasonGameOver},
		{name: "no move after the fifty-move rule", fen: fiftyMoveEdge, moves: "a1a2 e8e7", wantIndex: 1, wantMove: "e8e7", wantReason: ReasonGameOver},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			moves := play(tt.moves)
			if tt.wantMove == "_" { // a real empty string cannot be written with strings.Fields
				moves[tt.wantIndex] = ""
				tt.wantMove = ""
			}

			_, err := replayCase(tt.fen, moves)

			var moveErr *MoveError
			if !errors.As(err, &moveErr) {
				t.Fatalf("error = %v, want a *MoveError", err)
			}
			if moveErr.Index != tt.wantIndex || moveErr.Move != tt.wantMove || moveErr.Reason != tt.wantReason {
				t.Errorf("got {Index:%d Move:%q Reason:%q}, want {Index:%d Move:%q Reason:%q}",
					moveErr.Index, moveErr.Move, moveErr.Reason, tt.wantIndex, tt.wantMove, tt.wantReason)
			}
		})
	}
}
