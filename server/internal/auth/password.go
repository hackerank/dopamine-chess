package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinPasswordLength = 8
	// MaxPasswordLength stops someone sending megabytes for us to hash.
	MaxPasswordLength = 128
)

var (
	ErrPasswordTooShort = errors.New("Use at least 8 characters for your password.")
	ErrPasswordTooLong  = errors.New("Use at most 128 characters for your password.")
	// ErrMalformedHash means a stored hash could not be read: a bug or bad data, never user input.
	ErrMalformedHash = errors.New("malformed password hash")
)

// argonParams are the argon2id settings stored inside each hash.
type argonParams struct {
	memoryKiB uint32
	time      uint32
	threads   uint8
	saltLen   int
	keyLen    uint32
}

// defaultParams is OWASP's minimum recommendation for argon2id:
// 19 MiB of memory, 2 passes, 1 thread; a 16-byte salt and a 32-byte key.
var defaultParams = argonParams{memoryKiB: 19456, time: 2, threads: 1, saltLen: 16, keyLen: 32}

// Limits on parameters read back from a stored hash, so a corrupted row cannot
// make us allocate gigabytes or spin for minutes.
const (
	maxMemoryKiB = 256 * 1024
	maxTime      = 10
	maxThreads   = 16
)

// ValidatePassword checks a new password's length in characters. There are no
// composition rules: length is what makes a password hard to guess.
func ValidatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < MinPasswordLength:
		return ErrPasswordTooShort
	case n > MaxPasswordLength:
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword returns an argon2id PHC string for password, such as
// $argon2id$v=19$m=19456,t=2,p=1$<salt>$<key>.
func HashPassword(password string) (string, error) {
	return hashWith(password, defaultParams)
}

// hashWith hashes with explicit parameters (tests use it to prove Verify reads them).
func hashWith(password string, p argonParams) (string, error) {
	salt := make([]byte, p.saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("reading salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, p.time, p.memoryKiB, p.threads, p.keyLen)

	// The PHC format uses standard base64 without padding.
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.memoryKiB, p.time, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

var paramsFormat = regexp.MustCompile(`^m=([0-9]+),t=([0-9]+),p=([0-9]+)$`)

// VerifyPassword reports whether password matches the stored PHC string. It
// re-derives the key with the hash's own parameters and compares in constant
// time, so the comparison leaks nothing about how many bytes matched.
func VerifyPassword(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, ErrMalformedHash
	}

	match := paramsFormat.FindStringSubmatch(parts[3])
	if match == nil {
		return false, ErrMalformedHash
	}
	memory, errM := strconv.ParseUint(match[1], 10, 32)
	passes, errT := strconv.ParseUint(match[2], 10, 32)
	threads, errP := strconv.ParseUint(match[3], 10, 8)
	if errM != nil || errT != nil || errP != nil ||
		threads < 1 || threads > maxThreads || passes < 1 || passes > maxTime ||
		memory < 8*threads || memory > maxMemoryKiB {
		return false, ErrMalformedHash
	}

	b64 := base64.RawStdEncoding
	salt, errS := b64.DecodeString(parts[4])
	key, errK := b64.DecodeString(parts[5])
	if errS != nil || errK != nil || len(salt) < 8 || len(key) < 16 || len(key) > 64 {
		return false, ErrMalformedHash
	}

	got := argon2.IDKey([]byte(password), salt, uint32(passes), uint32(memory), uint8(threads), uint32(len(key)))
	return subtle.ConstantTimeCompare(got, key) == 1, nil
}

// dummyHash is computed once, on first use, with the default parameters.
var dummyHash = sync.OnceValue(func() string {
	hash, err := HashPassword("not a real account, only here to spend time")
	if err != nil {
		panic("auth: computing the dummy hash: " + err.Error())
	}
	return hash
})

// DummyVerify does the work of VerifyPassword against a throwaway hash, so a
// log-in for an unknown account takes as long as one for a known account.
func DummyVerify(password string) {
	_, _ = VerifyPassword(password, dummyHash())
}
