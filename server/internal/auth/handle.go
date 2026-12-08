package auth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strings"
)

var (
	ErrHandleFormat   = errors.New("A handle is 3 to 20 letters, digits or underscores, starting with a letter.")
	ErrHandleReserved = errors.New("That handle is reserved.")
)

// handleFormat matches the database's users_handle_format check.
var handleFormat = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{2,19}$`)

// reserved handles could be mistaken for the site itself. Compared in lower case.
var reserved = []string{"admin", "support", "system"}

// ValidateHandle checks a handle someone chose.
func ValidateHandle(handle string) error {
	if !handleFormat.MatchString(handle) {
		return ErrHandleFormat
	}
	for _, word := range reserved {
		if strings.EqualFold(handle, word) {
			return ErrHandleReserved
		}
	}
	return nil
}

// Word lists for generated handles. The longest adjective (11) plus the longest
// piece (6) plus three digits is exactly 20; a test checks every combination.
var adjectives = []string{
	"Bold", "Brave", "Bright", "Brilliant", "Calm", "Clever", "Cunning", "Daring",
	"Dashing", "Eager", "Fearless", "Fierce", "Gallant", "Gentle", "Happy", "Keen",
	"Lucky", "Mighty", "Nimble", "Noble", "Patient", "Proud", "Quick", "Quiet",
	"Royal", "Sharp", "Silent", "Steady", "Swift", "Valiant", "Wise", "Witty",
}

var pieces = []string{"King", "Queen", "Rook", "Bishop", "Knight", "Pawn"}

// GenerateHandle picks a default handle such as BoldBishop482, using
// crypto/rand so handles cannot be predicted from one another.
func GenerateHandle() (string, error) {
	return generateHandle(rand.Reader)
}

// generateHandle draws its randomness from r so tests can control it.
func generateHandle(r io.Reader) (string, error) {
	adjective, err := pick(r, len(adjectives))
	if err != nil {
		return "", err
	}
	piece, err := pick(r, len(pieces))
	if err != nil {
		return "", err
	}
	number, err := pick(r, 1000)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%s%03d", adjectives[adjective], pieces[piece], number), nil
}

// pick returns a uniformly random number in [0, n). rand.Int avoids the bias
// a plain "random % n" would have.
func pick(r io.Reader, n int) (int, error) {
	v, err := rand.Int(r, big.NewInt(int64(n)))
	if err != nil {
		return 0, fmt.Errorf("reading randomness: %w", err)
	}
	return int(v.Int64()), nil
}
