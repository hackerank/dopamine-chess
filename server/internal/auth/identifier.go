// Package auth holds the pure building blocks of accounts: identifiers,
// handles, passwords and session tokens. Nothing here touches the network or
// the database, so every rule is easy to test on its own.
package auth

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
)

// IdentifierKind says how a person identifies themselves.
type IdentifierKind string

const (
	KindEmail IdentifierKind = "email"
	KindPhone IdentifierKind = "phone"
)

// Identifier is a normalised email address or E.164 phone number.
type Identifier struct {
	Kind  IdentifierKind
	Value string
}

// DefaultCountryCode is used when the client sends none.
const DefaultCountryCode = "+91"

// Errors whose text is shown to the person as it is.
var (
	ErrEmptyIdentifier    = errors.New("Enter an email address or a mobile number.")
	ErrInvalidEmail       = errors.New("Enter a valid email address.")
	ErrInvalidPhone       = errors.New("Enter a valid mobile number.")
	ErrInvalidCountryCode = errors.New("Choose a valid country code.")
)

// e164 is the international phone format: +, a non-zero digit, 8 to 15 digits
// in all. The database checks the same pattern.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// countryCode is a + and one to four digits, not starting with 0.
var countryCode = regexp.MustCompile(`^\+[1-9][0-9]{0,3}$`)

// maxEmailLength is the longest address SMTP can deliver to (RFC 5321).
const maxEmailLength = 254

// NormalizeIdentifier turns what the person typed (plus the country code from
// the picker) into one canonical email or phone number. It checks the format
// only: nobody has proved they own the address or the number.
func NormalizeIdentifier(input, code string) (Identifier, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return Identifier{}, ErrEmptyIdentifier
	}
	if strings.Contains(input, "@") {
		return normalizeEmail(input)
	}
	return normalizePhone(input, code)
}

func normalizeEmail(input string) (Identifier, error) {
	email := strings.ToLower(input)
	if len(email) > maxEmailLength {
		return Identifier{}, ErrInvalidEmail
	}
	// ParseAddress also accepts "Name <addr>"; a bare address parses back to itself.
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email {
		return Identifier{}, ErrInvalidEmail
	}
	return Identifier{Kind: KindEmail, Value: email}, nil
}

func normalizePhone(input, code string) (Identifier, error) {
	// People type spaces, dashes, dots and brackets; none of them matter.
	digits := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '.', '(', ')':
			return -1
		}
		return r
	}, input)

	var phone string
	if rest, ok := strings.CutPrefix(digits, "+"); ok {
		phone = "+" + rest // typed in full: the picker does not apply
	} else {
		if code == "" {
			code = DefaultCountryCode
		}
		if !countryCode.MatchString(code) {
			return Identifier{}, ErrInvalidCountryCode
		}
		// A trunk prefix ("098123 45678" in India) is not part of the number.
		phone = code + strings.TrimPrefix(digits, "0")
	}

	if !e164.MatchString(phone) {
		return Identifier{}, ErrInvalidPhone
	}
	return Identifier{Kind: KindPhone, Value: phone}, nil
}
