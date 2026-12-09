package bots

import (
	"slices"
	"strings"
	"testing"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

func TestCostNanoUSD(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		in, out   int64
		want      int64
		wantKnown bool
	}{
		// Claude Haiku 5.5: $0.10 per million input tokens = 100 nano-dollars a token,
		// $0.50 per million output tokens = 500 nano-dollars a token.
		{"a typical move", "claude-haiku-5-5", 1200, 40, 1200*100 + 40*500, true},
		{"nothing used", "claude-haiku-5-5", 0, 0, 0, true},
		// Prompts over 100K tokens use the higher rate card ($0.50 / $2.50).
		{"a long prompt", "claude-haiku-5-5", 150_000, 10, 150_000*500 + 10*2500, true},
		{"unknown model", "some-other-model", 1000, 10, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, known := CostNanoUSD(tt.model, tt.in, tt.out)
			if got != tt.want || known != tt.wantKnown {
				t.Errorf("CostNanoUSD = %d, %v; want %d, %v", got, known, tt.want, tt.wantKnown)
			}
		})
	}
}

func TestMeterAddsUp(t *testing.T) {
	var m Meter
	m.Add(120_000)
	if total := m.Add(20_000); total != 140_000 || m.Total() != 140_000 {
		t.Errorf("total = %d (Total() %d), want 140000", total, m.Total())
	}
	if got := USD(140_000); got != 0.00014 {
		t.Errorf("USD(140000) = %v, want 0.00014", got)
	}
}

func TestSanitizeRemark(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain sentence", "Your king looks lonely.", "Your king looks lonely."},
		{"trimmed", "  Bold move!  ", "Bold move!"},
		{"newlines and tabs become spaces", "Line one.\n\tLine two.", "Line one. Line two."},
		{"control characters removed", "Hi\x00\x07 there\x1b[31m", "Hi there[31m"},
		{"HTML stays plain text (escaped when shown)", "<b>check</b>", "<b>check</b>"},
		{"cut at 140 characters", strings.Repeat("a", 200), strings.Repeat("a", 140)},
		{"counted in characters, not bytes", strings.Repeat("é", 150), strings.Repeat("é", 140)},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeRemark(tt.in); got != tt.want {
				t.Errorf("SanitizeRemark(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestBuildPromptHoldsOnlyServerData(t *testing.T) {
	pos, err := rules.Replay([]string{"e2e4", "e7e5", "g1f3"})
	if err != nil {
		t.Fatal(err)
	}
	p := BuildPrompt(StyleAttacker, pos)

	for _, want := range []string{
		pos.FEN,
		"1. e4 e5 2. Nf3",
		"black",
		strings.Join(pos.LegalMoves, " "),
	} {
		if !strings.Contains(p.User, want) {
			t.Errorf("user message lacks %q:\n%s", want, p.User)
		}
	}
	if !slices.Equal(p.LegalMoves, pos.LegalMoves) {
		t.Errorf("LegalMoves = %v, want the position's legal moves", p.LegalMoves)
	}
	if !strings.Contains(p.System, "play_move") || !strings.Contains(strings.ToLower(p.System), "attack") {
		t.Errorf("attacker system prompt should name play_move and attacking:\n%s", p.System)
	}
	if strings.Contains(strings.ToLower(p.System), "explain your reasoning") {
		t.Error("the prompt must ask for a remark, never for reasoning")
	}
}

func TestEachStyleHasItsOwnPrompt(t *testing.T) {
	pos, _ := rules.Replay(nil)
	seen := map[string]Style{}
	for _, s := range []Style{StyleAttacker, StyleDefender, StyleCoach} {
		p := BuildPrompt(s, pos)
		if p.System == "" {
			t.Fatalf("%s has no system prompt", s)
		}
		if other, dup := seen[p.System]; dup {
			t.Errorf("%s and %s share a system prompt", s, other)
		}
		seen[p.System] = s
	}
	if p := BuildPrompt(StyleAttacker, pos); !strings.Contains(p.User, "Moves so far: none") {
		t.Errorf("start position should say no moves yet:\n%s", p.User)
	}
}
