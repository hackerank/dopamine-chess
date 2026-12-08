package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeIdentifier(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		countryCode string
		want        Identifier
		wantErr     error
	}{
		// Emails: anything with an @.
		{name: "plain email", input: "magnus@example.com", want: Identifier{KindEmail, "magnus@example.com"}},
		{name: "email is trimmed and lower-cased", input: "  Magnus@Example.COM ", want: Identifier{KindEmail, "magnus@example.com"}},
		{name: "country code is ignored for email", input: "a@b.co", countryCode: "+44", want: Identifier{KindEmail, "a@b.co"}},
		{name: "plus addressing is kept", input: "magnus+chess@example.com", want: Identifier{KindEmail, "magnus+chess@example.com"}},
		{name: "display name is not a bare address", input: "Magnus <magnus@example.com>", wantErr: ErrInvalidEmail},
		{name: "angle brackets are not a bare address", input: "<magnus@example.com>", wantErr: ErrInvalidEmail},
		{name: "two @ signs", input: "a@b@example.com", wantErr: ErrInvalidEmail},
		{name: "nothing before the @", input: "@example.com", wantErr: ErrInvalidEmail},
		{name: "nothing after the @", input: "magnus@", wantErr: ErrInvalidEmail},
		{name: "space inside", input: "mag nus@example.com", wantErr: ErrInvalidEmail},
		{name: "SQL in an email", input: "' OR 1=1 --@x.com", wantErr: ErrInvalidEmail},
		{name: "longer than 254 characters", input: strings.Repeat("a", 250) + "@x.co", wantErr: ErrInvalidEmail},

		// The three spellings from the brief: one account.
		{name: "local number with a space", input: "98123 45678", want: Identifier{KindPhone, "+919812345678"}},
		{name: "local number with a trunk 0", input: "098123 45678", want: Identifier{KindPhone, "+919812345678"}},
		{name: "international number typed in full", input: "+91 98123 45678", want: Identifier{KindPhone, "+919812345678"}},

		// More phones.
		{name: "default country code is +91", input: "9812345678", countryCode: "", want: Identifier{KindPhone, "+919812345678"}},
		{name: "chosen country code", input: "20 7946 0958", countryCode: "+44", want: Identifier{KindPhone, "+442079460958"}},
		{name: "own + wins over the picker", input: "+44 20 7946 0958", countryCode: "+91", want: Identifier{KindPhone, "+442079460958"}},
		{name: "dashes, dots and brackets", input: "(98123) 456-78", want: Identifier{KindPhone, "+919812345678"}},
		{name: "dots", input: "98123.45678", want: Identifier{KindPhone, "+919812345678"}},
		{name: "only one leading 0 is dropped", input: "0098123 45678", want: Identifier{KindPhone, "+9109812345678"}},
		{name: "too short", input: "12345", wantErr: ErrInvalidPhone},
		{name: "too long", input: "+1234567890123456", wantErr: ErrInvalidPhone},
		{name: "letters", input: "98123abcde", wantErr: ErrInvalidPhone},
		{name: "+ in the middle", input: "98123+45678", wantErr: ErrInvalidPhone},
		{name: "+0 is not a country code", input: "+0 98123 45678", wantErr: ErrInvalidPhone},
		{name: "SQL in a phone", input: "1' OR '1'='1", wantErr: ErrInvalidPhone},
		{name: "bad country code", input: "98123 45678", countryCode: "91", wantErr: ErrInvalidCountryCode},
		{name: "country code too long", input: "98123 45678", countryCode: "+12345", wantErr: ErrInvalidCountryCode},

		// Nothing at all.
		{name: "empty", input: "", wantErr: ErrEmptyIdentifier},
		{name: "only spaces", input: "   ", wantErr: ErrEmptyIdentifier},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeIdentifier(tt.input, tt.countryCode)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
