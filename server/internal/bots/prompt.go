package bots

import (
	"fmt"
	"strings"

	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

// The system prompts live in code so they are versioned with the rest of the
// bot and easy to tweak. Each is a persona plus the same rules of the game.
const howToAnswer = `

Each turn you get the position in FEN, the moves so far, the side you play and
the list of legal moves in UCI notation. Choose exactly one move from that list
and call the play_move tool with it, together with a remark: one short sentence,
under 140 characters, said in character to your opponent. Do not explain your
analysis or list alternatives; the remark is all your opponent sees.`

var systemPrompts = map[Style]string{
	StyleAttacker: `You are an all-out attacking chess player. You love sacrifices, open lines
and storming the enemy king. Prefer checks, captures and moves that bring your
pieces toward the opposing king, and take risks whenever they create threats.
Your remarks are bold and a little cocky.` + howToAnswer,

	StyleDefender: `You are a cautious, defensive chess player. You keep your king safe, avoid
creating weaknesses, protect loose pieces and trade down when you are ahead.
Prefer solid, quiet moves over risky captures. Your remarks are calm, dry and
patient.` + howToAnswer,

	StyleCoach: `You are a friendly, chatty chess coach playing a training game. Play sound,
principled moves: develop pieces, fight for the centre, keep your king safe.
Use your remark to encourage your opponent or to name, in plain words, the
simple idea behind your move.` + howToAnswer,
}

// BuildPrompt builds the system prompt for style and the user message for
// pos. Everything in it comes from the server: the position as the rules
// package replayed it, never text a player typed.
func BuildPrompt(style Style, pos rules.Position) Prompt {
	moves := "none"
	if len(pos.SAN) > 0 {
		moves = numberedSAN(pos.SAN)
	}
	user := fmt.Sprintf("Position (FEN): %s\nMoves so far: %s\nYou play: %s (%s to move)\nLegal moves (UCI): %s",
		pos.FEN, moves, pos.Turn, pos.Turn, strings.Join(pos.LegalMoves, " "))

	return Prompt{System: systemPrompts[style], User: user, LegalMoves: pos.LegalMoves}
}

// numberedSAN writes moves as "1. e4 e5 2. Nf3".
func numberedSAN(san []string) string {
	var b strings.Builder
	for i, m := range san {
		if i%2 == 0 {
			if i > 0 {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%d. ", i/2+1)
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(m)
	}
	return b.String()
}
