package auth

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{"empty", "", ErrPasswordTooShort},
		{"seven characters", "1234567", ErrPasswordTooShort},
		{"eight characters", "12345678", nil},
		{"no composition rules: all lower case", "correcthorsebatterystaple", nil},
		{"spaces are fine", "four words in a row", nil},
		{"counted in characters, not bytes", "пароль12", nil}, // 8 characters, 14 bytes
		{"seven non-ASCII characters", "пароль1", ErrPasswordTooShort},
		{"128 characters", strings.Repeat("a", 128), nil},
		{"129 characters", strings.Repeat("a", 129), ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidatePassword(tt.password); !errors.Is(err, tt.wantErr) {
				t.Errorf("ValidatePassword(%q) = %v, want %v", tt.password, err, tt.wantErr)
			}
		})
	}
}

// OWASP's minimum argon2id settings, a 16-byte salt (22 base64 characters) and
// a 32-byte key (43 base64 characters), in PHC string format.
var phcShape = regexp.MustCompile(`^\$argon2id\$v=19\$m=19456,t=2,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`)

func TestHashPasswordFormat(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !phcShape.MatchString(hash) {
		t.Errorf("hash %q is not an argon2id PHC string with the expected parameters", hash)
	}
	if strings.Contains(hash, "correct horse") {
		t.Error("the hash contains the password")
	}
}

func TestHashPasswordSaltsEveryHash(t *testing.T) {
	a, errA := HashPassword("same password")
	b, errB := HashPassword("same password")
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a == b {
		t.Error("two hashes of the same password are identical: the salt is not random")
	}
}

func TestVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	// Change one character of the key part to simulate a different hash.
	tampered := hash[:len(hash)-2] + flip(hash[len(hash)-2]) + hash[len(hash)-1:]

	tests := []struct {
		name     string
		password string
		hash     string
		want     bool
	}{
		{"right password", "correct horse", hash, true},
		{"wrong password", "wrong horse", hash, false},
		{"different letter case", "Correct horse", hash, false},
		{"extra space", "correct horse ", hash, false},
		{"empty password", "", hash, false},
		{"tampered hash", "correct horse", tampered, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := VerifyPassword(tt.password, tt.hash)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("VerifyPassword = %v, want %v", got, tt.want)
			}
		})
	}
}

// The parameters live inside the hash, so they can be raised later without
// breaking existing accounts.
func TestVerifyPasswordReadsParametersFromTheHash(t *testing.T) {
	stronger := argonParams{memoryKiB: 32 * 1024, time: 3, threads: 2, saltLen: 16, keyLen: 32}
	hash, err := hashWith("correct horse", stronger)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=32768,t=3,p=2$") {
		t.Fatalf("hash %q does not record its parameters", hash)
	}
	if ok, err := VerifyPassword("correct horse", hash); err != nil || !ok {
		t.Errorf("VerifyPassword = %v, %v; want true, nil", ok, err)
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	good, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	join := func(p ...string) string { return strings.Join(p, "$") }

	tests := map[string]string{
		"empty":             "",
		"plain text":        "correct horse",
		"bcrypt":            "$2a$10$abcdefghijklmnopqrstuv",
		"argon2i, not 2id":  join("", "argon2i", parts[2], parts[3], parts[4], parts[5]),
		"wrong version":     join("", "argon2id", "v=16", parts[3], parts[4], parts[5]),
		"unreadable params": join("", "argon2id", parts[2], "m=lots,t=2,p=1", parts[4], parts[5]),
		"zero memory":       join("", "argon2id", parts[2], "m=0,t=2,p=1", parts[4], parts[5]),
		"absurd memory":     join("", "argon2id", parts[2], "m=99999999,t=2,p=1", parts[4], parts[5]),
		"salt not base64":   join("", "argon2id", parts[2], parts[3], "!!!", parts[5]),
		"key not base64":    join("", "argon2id", parts[2], parts[3], parts[4], "!!!"),
		"missing key":       join("", "argon2id", parts[2], parts[3], parts[4]),
		"extra section":     good + "$extra",
	}
	for name, hash := range tests {
		t.Run(name, func(t *testing.T) {
			ok, err := VerifyPassword("correct horse", hash)
			if ok || !errors.Is(err, ErrMalformedHash) {
				t.Errorf("VerifyPassword = %v, %v; want false, ErrMalformedHash", ok, err)
			}
		})
	}
}

func flip(c byte) string {
	if c == 'A' {
		return "B"
	}
	return "A"
}
