package auth

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestValidateHandle(t *testing.T) {
	tests := []struct {
		handle  string
		wantErr error
	}{
		{"Magnus", nil},
		{"abc", nil},
		{"a_1", nil},
		{"BoldBishop482", nil},
		{strings.Repeat("a", 20), nil},
		{"ab", ErrHandleFormat},                    // too short
		{strings.Repeat("a", 21), ErrHandleFormat}, // too long
		{"1Magnus", ErrHandleFormat},               // starts with a digit
		{"_magnus", ErrHandleFormat},               // starts with an underscore
		{"mag nus", ErrHandleFormat},               // space
		{"magnus!", ErrHandleFormat},               // punctuation
		{"mägnus", ErrHandleFormat},                // only ASCII letters
		{"", ErrHandleFormat},                      // empty
		{"admin", ErrHandleReserved},               // reserved...
		{"ADMIN", ErrHandleReserved},               // ...in any letter case
		{"Support", ErrHandleReserved},
		{"sYsTeM", ErrHandleReserved},
		{"admin1", nil}, // only the exact words are reserved
	}
	for _, tt := range tests {
		t.Run(tt.handle, func(t *testing.T) {
			if err := ValidateHandle(tt.handle); !errors.Is(err, tt.wantErr) {
				t.Errorf("ValidateHandle(%q) = %v, want %v", tt.handle, err, tt.wantErr)
			}
		})
	}
}

// Every adjective and piece combination, with the widest number, must be a
// valid handle of at most 20 characters.
func TestEveryGeneratedHandleFits(t *testing.T) {
	if len(adjectives) < 20 || len(pieces) != 6 {
		t.Fatalf("want at least 20 adjectives and the 6 pieces, got %d and %d", len(adjectives), len(pieces))
	}
	for _, adj := range adjectives {
		for _, piece := range pieces {
			h := adj + piece + "999"
			if len(h) > 20 {
				t.Errorf("%q is %d characters, more than 20", h, len(h))
			}
			if err := ValidateHandle(h); err != nil {
				t.Errorf("%q is not a valid handle: %v", h, err)
			}
		}
	}
}

func TestGenerateHandleShape(t *testing.T) {
	shape := regexp.MustCompile(`^(` + strings.Join(adjectives, "|") + `)(King|Queen|Rook|Bishop|Knight|Pawn)[0-9]{3}$`)
	seen := map[string]bool{}
	for range 200 {
		h, err := GenerateHandle()
		if err != nil {
			t.Fatal(err)
		}
		if !shape.MatchString(h) {
			t.Fatalf("%q is not adjective + piece + three digits", h)
		}
		seen[h] = true
	}
	// 200 draws from ~180,000 handles should almost never repeat much.
	if len(seen) < 190 {
		t.Errorf("only %d distinct handles in 200 draws: is it random?", len(seen))
	}
}

// With all-zero randomness the draw is the first word, the first piece and 000.
func TestGenerateHandleUsesItsRandomness(t *testing.T) {
	h, err := generateHandle(bytes.NewReader(make([]byte, 64)))
	if err != nil {
		t.Fatal(err)
	}
	if want := adjectives[0] + pieces[0] + "000"; h != want {
		t.Errorf("got %q, want %q", h, want)
	}
}

// If the randomness source fails, we get an error rather than a predictable handle.
func TestGenerateHandleRandomFailure(t *testing.T) {
	if _, err := generateHandle(bytes.NewReader(nil)); err == nil {
		t.Error("want an error when the random source is empty")
	}
}
