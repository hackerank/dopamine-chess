package bots

import "sync/atomic"

// price is a model's rate card in nano-dollars (1e-9 USD) per token. Integers
// keep the sums exact: a float would drift after thousands of small calls.
type price struct {
	input, output int64
	// longInput and longOutput apply when the prompt is over longPrompt tokens.
	longPrompt            int64
	longInput, longOutput int64
}

// prices are Anthropic's first-party API rates (as published 2026-11-03).
// Update this table when prices change; a model missing here is logged with
// cost_known=false rather than guessed.
var prices = map[string]price{
	// Claude Haiku 5.5: $0.10 / $0.50 per million tokens up to 100K prompt
	// tokens, $0.50 / $2.50 above that.
	"claude-haiku-5-5": {input: 100, output: 500, longPrompt: 100_000, longInput: 500, longOutput: 2500},
}

// CostNanoUSD returns the cost of one call in nano-dollars, and false when
// the model's price is unknown.
func CostNanoUSD(model string, inputTokens, outputTokens int64) (int64, bool) {
	p, ok := prices[model]
	if !ok {
		return 0, false
	}
	in, out := p.input, p.output
	if p.longPrompt > 0 && inputTokens > p.longPrompt {
		in, out = p.longInput, p.longOutput
	}
	return inputTokens*in + outputTokens*out, true
}

// Meter adds up what the bots have spent since the process started. It is
// safe to use from many requests at once.
type Meter struct {
	total atomic.Int64
}

// Add records one call's cost and returns the new total, in nano-dollars.
func (m *Meter) Add(nano int64) int64 { return m.total.Add(nano) }

// Total is everything spent so far, in nano-dollars.
func (m *Meter) Total() int64 { return m.total.Load() }

// USD formats nano-dollars as dollars for logs.
func USD(nano int64) float64 { return float64(nano) / 1e9 }
