package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"testing"
)

// 32 bytes in unpadded base64url is 43 characters from the URL-safe alphabet.
var tokenShape = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func TestNewSessionToken(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if !tokenShape.MatchString(token) {
		t.Errorf("token %q is not 43 base64url characters", token)
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != TokenBytes {
		t.Fatalf("token decodes to %d bytes (err %v), want %d", len(raw), err, TokenBytes)
	}
	want := sha256.Sum256(raw)
	if !bytes.Equal(hash, want[:]) {
		t.Error("hash is not the SHA-256 of the token's bytes")
	}
	if bytes.Contains(hash, raw) || strings.Contains(string(hash), token) {
		t.Error("the hash contains the token")
	}
}

func TestNewSessionTokenIsRandom(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		token, _, err := NewSessionToken()
		if err != nil {
			t.Fatal(err)
		}
		if seen[token] {
			t.Fatalf("token %q came up twice", token)
		}
		seen[token] = true
	}
}

func TestHashToken(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	got, err := HashToken(token)
	if err != nil {
		t.Fatalf("HashToken(own token): %v", err)
	}
	if !bytes.Equal(got, hash) {
		t.Error("HashToken does not match the hash from NewSessionToken")
	}

	bad := map[string]string{
		"empty":                 "",
		"standard base64 chars": strings.Repeat("+", 43),
		"padded":                token + "=",
		"too short":             token[:42],
		"too long":              token + "A",
		"not base64 at all":     "' OR 1=1 --",
	}
	for name, value := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := HashToken(value); !errors.Is(err, ErrBadToken) {
				t.Errorf("HashToken(%q) error = %v, want ErrBadToken", value, err)
			}
		})
	}
}
