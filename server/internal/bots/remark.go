package bots

import (
	"strings"
	"unicode"
)

// MaxRemarkRunes caps a remark's length on the server, because strict tool
// schemas cannot express maxLength.
const MaxRemarkRunes = 140

// SanitizeRemark makes the model's remark safe to store and show: line breaks
// and tabs become single spaces, other control characters (which could move a
// terminal cursor or hide text) are dropped, and the result is cut to 140
// characters. HTML is left as text; the web page shows it as plain text.
func SanitizeRemark(s string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	cleaned = strings.Join(strings.Fields(cleaned), " ")

	runes := []rune(cleaned)
	if len(runes) > MaxRemarkRunes {
		cleaned = strings.TrimSpace(string(runes[:MaxRemarkRunes]))
	}
	return cleaned
}
