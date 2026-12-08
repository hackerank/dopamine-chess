package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// TokenBytes is the size of a session token before encoding: 256 bits, far
// beyond guessing.
const TokenBytes = 32

// ErrBadToken means a cookie value is not one of our tokens.
var ErrBadToken = errors.New("not a session token")

// NewSessionToken returns a token for the cookie (unpadded base64url, safe in
// a cookie without escaping) and its SHA-256 for the database. Only the hash is
// stored, so someone who reads the sessions table cannot log in with it.
func NewSessionToken() (token string, hash []byte, err error) {
	raw := make([]byte, TokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("reading randomness: %w", err)
	}
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(raw), sum[:], nil
}

// HashToken checks a cookie value's shape and returns the hash to look up.
// A plain hash is enough here (no salt, no argon2): the token is 256 random
// bits, so there is nothing to brute-force.
func HashToken(token string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != TokenBytes {
		return nil, ErrBadToken
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}
