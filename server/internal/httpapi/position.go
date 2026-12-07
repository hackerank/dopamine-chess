package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

const (
	// maxMoves bounds the work one request can ask for. 600 half-moves is far
	// longer than real games, which rarely pass 200.
	maxMoves = 600
	// maxPositionBody caps the request body. 600 moves of JSON need about 4.2 KB.
	maxPositionBody = 16 << 10
)

type positionRequest struct {
	Moves []string `json:"moves"`
}

type positionResponse struct {
	FEN        string   `json:"fen"`
	Turn       string   `json:"turn"`
	LegalMoves []string `json:"legalMoves"`
	SAN        []string `json:"san"`
	Check      bool     `json:"check"`
	Status     string   `json:"status"`
	Winner     *string  `json:"winner"` // null unless the game ended in checkmate
}

type moveErrorResponse struct {
	Error string `json:"error"`
	Index int    `json:"index"`
	Move  string `json:"move"`
}

// position replays the move history in the request and describes the result.
// It is stateless: the client sends the whole game every time, which is also
// what lets the rules see repetitions.
func (a *api) position(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPositionBody)

	req, err := decodePositionRequest(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			a.writeJSON(w, http.StatusRequestEntityTooLarge,
				errorResponse{Error: fmt.Sprintf("request body too large: the limit is %d bytes", maxPositionBody)})
			return
		}
		a.writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body: " + err.Error()})
		return
	}
	if len(req.Moves) > maxMoves {
		a.writeJSON(w, http.StatusBadRequest, errorResponse{Error: fmt.Sprintf("too many moves: the limit is %d", maxMoves)})
		return
	}

	pos, err := rules.Replay(req.Moves)
	if err != nil {
		var moveErr *rules.MoveError
		if errors.As(err, &moveErr) {
			a.writeJSON(w, http.StatusBadRequest, moveErrorResponse{
				Error: string(moveErr.Reason),
				Index: moveErr.Index,
				Move:  moveErr.Move,
			})
			return
		}
		// Replay promises only *MoveError, so this is a bug on our side.
		a.logger.ErrorContext(r.Context(), "replaying moves", "err", err)
		a.writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal error"})
		return
	}

	a.writeJSON(w, http.StatusOK, toPositionResponse(pos))
}

// decodePositionRequest reads exactly one JSON object with no unknown fields.
func decodePositionRequest(body io.Reader) (positionRequest, error) {
	var req positionRequest
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return positionRequest{}, err
	}
	// Anything after the object (a second object, stray text) is an error.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("unexpected data after the JSON object")
		}
		return positionRequest{}, err
	}
	return req, nil
}

func toPositionResponse(pos rules.Position) positionResponse {
	var winner *string
	if pos.Winner != "" {
		w := string(pos.Winner)
		winner = &w
	}
	return positionResponse{
		FEN:        pos.FEN,
		Turn:       string(pos.Turn),
		LegalMoves: pos.LegalMoves,
		SAN:        pos.SAN,
		Check:      pos.Check,
		Status:     string(pos.Status),
		Winner:     winner,
	}
}
