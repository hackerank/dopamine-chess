package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// movesBody builds {"moves": [...]} from space-separated UCI moves.
func movesBody(moves string) string {
	b, _ := json.Marshal(map[string][]string{"moves": strings.Fields(moves)})
	return string(b)
}

// repeatMoves returns {"moves": [...]} holding n copies of move.
func repeatMoves(move string, n int) string {
	moves := make([]string, n)
	for i := range moves {
		moves[i] = move
	}
	b, _ := json.Marshal(map[string][]string{"moves": moves})
	return string(b)
}

func TestPosition(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		// wantFields are compared with the decoded JSON body
		// (JSON numbers decode as float64, null as nil).
		wantFields map[string]any
		// absentFields must not appear in the body.
		absentFields []string
		// wantLegalMoves, when non-zero, is the expected length of "legalMoves".
		wantLegalMoves int
	}{
		{
			name:       "empty move list is the start position",
			body:       `{"moves": []}`,
			wantStatus: http.StatusOK,
			wantFields: map[string]any{
				"fen": startFEN, "turn": "white", "san": []any{},
				"check": false, "status": "playing", "winner": nil,
			},
			wantLegalMoves: 20,
		},
		{
			name:           "missing moves field is the start position",
			body:           `{}`,
			wantStatus:     http.StatusOK,
			wantFields:     map[string]any{"fen": startFEN, "status": "playing"},
			wantLegalMoves: 20,
		},
		{
			name:       "a legal sequence",
			body:       movesBody("e2e4 e7e5 g1f3"),
			wantStatus: http.StatusOK,
			wantFields: map[string]any{
				"turn": "black", "san": []any{"e4", "e5", "Nf3"},
				"check": false, "status": "playing", "winner": nil,
			},
		},
		{
			name:       "Scholar's Mate: checkmate, white wins",
			body:       movesBody("e2e4 e7e5 f1c4 b8c6 d1h5 g8f6 h5f7"),
			wantStatus: http.StatusOK,
			wantFields: map[string]any{
				"turn": "black", "check": true, "status": "checkmate", "winner": "white",
				"legalMoves": []any{},
			},
		},

		// Bad moves: 400 with the index and the move.
		{
			name:       "illegal move reports its index",
			body:       movesBody("e2e4 e7e5 e1e3"),
			wantStatus: http.StatusBadRequest,
			wantFields: map[string]any{"error": "illegal move", "index": float64(2), "move": "e1e3"},
		},
		{
			name:       "malformed move reports its index",
			body:       movesBody("e2e4 zz"),
			wantStatus: http.StatusBadRequest,
			wantFields: map[string]any{"error": "malformed move", "index": float64(1), "move": "zz"},
		},
		{
			name:       "null inside the list is a malformed move, not a crash",
			body:       `{"moves": ["e2e4", null]}`,
			wantStatus: http.StatusBadRequest,
			wantFields: map[string]any{"error": "malformed move", "index": float64(1), "move": ""},
		},
		{
			name:       "move after checkmate",
			body:       movesBody("f2f3 e7e5 g2g4 d8h4 a2a3"),
			wantStatus: http.StatusBadRequest,
			wantFields: map[string]any{"error": "game is over", "index": float64(4), "move": "a2a3"},
		},

		// Bad requests: a plain {"error"} with no index or move.
		{
			name:         "malformed JSON",
			body:         `{"moves": [`,
			wantStatus:   http.StatusBadRequest,
			absentFields: []string{"index", "move"},
		},
		{
			name:         "empty body",
			body:         ``,
			wantStatus:   http.StatusBadRequest,
			absentFields: []string{"index", "move"},
		},
		{
			name:         "moves is not a list",
			body:         `{"moves": "e2e4"}`,
			wantStatus:   http.StatusBadRequest,
			absentFields: []string{"index", "move"},
		},
		{
			name:         "unknown field",
			body:         `{"moves": [], "fen": "8/8/8/8/8/8/8/8 w - - 0 1"}`,
			wantStatus:   http.StatusBadRequest,
			absentFields: []string{"index", "move"},
		},
		{
			name:         "two JSON objects in one body",
			body:         `{"moves": []} {"moves": []}`,
			wantStatus:   http.StatusBadRequest,
			absentFields: []string{"index", "move"},
		},
		{
			name:         "too many moves",
			body:         repeatMoves("e2e4", maxMoves+1),
			wantStatus:   http.StatusBadRequest,
			wantFields:   map[string]any{"error": "too many moves: the limit is 600"},
			absentFields: []string{"index", "move"},
		},
		{
			// 600 is allowed: the list is replayed, and the second "e2e4" is illegal.
			name:       "exactly the move limit is replayed",
			body:       repeatMoves("e2e4", maxMoves),
			wantStatus: http.StatusBadRequest,
			wantFields: map[string]any{"error": "illegal move", "index": float64(1)},
		},
		{
			name:         "body over 16 KB",
			body:         `{"moves": ["` + strings.Repeat("a", maxPositionBody) + `"]}`,
			wantStatus:   http.StatusRequestEntityTooLarge,
			absentFields: []string{"index", "move"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/position", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", testOrigin)
			newTestHandler(nil, &logs).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}

			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("body is not a JSON object: %v (%s)", err, rec.Body.String())
			}
			if rec.Code != http.StatusOK {
				if msg, _ := got["error"].(string); msg == "" {
					t.Errorf("error responses need a non-empty \"error\": %s", rec.Body.String())
				}
			}
			for key, want := range tt.wantFields {
				if !reflect.DeepEqual(got[key], want) {
					t.Errorf("%s = %#v, want %#v", key, got[key], want)
				}
			}
			for _, key := range tt.absentFields {
				if _, ok := got[key]; ok {
					t.Errorf("%q should be absent: %s", key, rec.Body.String())
				}
			}
			if tt.wantLegalMoves != 0 {
				legal, _ := got["legalMoves"].([]any)
				if len(legal) != tt.wantLegalMoves {
					t.Errorf("len(legalMoves) = %d, want %d", len(legal), tt.wantLegalMoves)
				}
			}
		})
	}
}

// Every 200 response carries all seven fields, even when they are empty or null.
func TestPositionResponseShape(t *testing.T) {
	var logs bytes.Buffer
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/position", strings.NewReader(`{"moves": []}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testOrigin)
	newTestHandler(nil, &logs).ServeHTTP(rec, req)

	var got map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	for _, key := range []string{"fen", "turn", "legalMoves", "san", "check", "status", "winner"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %q in %s", key, rec.Body.String())
		}
	}
	if len(got) != 7 {
		t.Errorf("got %d fields, want exactly 7: %s", len(got), rec.Body.String())
	}
}
