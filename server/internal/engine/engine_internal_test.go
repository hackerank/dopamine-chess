package engine

import (
	"errors"
	"testing"
	"time"
)

func TestIsUCIMove(t *testing.T) {
	good := []string{"e2e4", "a7a8q", "h2h1n", "b7b8r", "c2c1b"}
	bad := []string{"", "e2", "e2e4 ", "e2e4\n", "e2e4q\nquit", "E2E4", "e9e4", "i2i4", "e2e4k", "e7e8qq", "0000", "(none)"}
	for _, m := range good {
		if !isUCIMove(m) {
			t.Errorf("isUCIMove(%q) = false, want true", m)
		}
	}
	for _, m := range bad {
		if isUCIMove(m) {
			t.Errorf("isUCIMove(%q) = true, want false", m)
		}
	}
}

func TestPositionCommand(t *testing.T) {
	tests := []struct {
		moves   []string
		want    string
		wantErr bool
	}{
		{nil, "position startpos", false},
		{[]string{"e2e4", "e7e5"}, "position startpos moves e2e4 e7e5", false},
		{[]string{"e2e4", "e7e5\nquit"}, "", true}, // a newline could start a second command
		{[]string{"e2e4", "go infinite"}, "", true},
	}
	for _, tt := range tests {
		got, err := positionCommand(tt.moves)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("positionCommand(%q) = %q, %v; want %q, error %v", tt.moves, got, err, tt.want, tt.wantErr)
		}
		if tt.wantErr && !errors.Is(err, ErrBadMove) {
			t.Errorf("error %v is not ErrBadMove", err)
		}
	}
}

func TestGoCommand(t *testing.T) {
	tests := []struct {
		limit Limit
		want  string
	}{
		{Limit{MoveTime: 1500 * time.Millisecond}, "go movetime 1500"},
		{Limit{Depth: 3}, "go depth 3"},
		{Limit{Nodes: 1}, "go nodes 1"},
	}
	for _, tt := range tests {
		if got := tt.limit.GoCommand(); got != tt.want {
			t.Errorf("%+v.GoCommand() = %q, want %q", tt.limit, got, tt.want)
		}
	}
}
