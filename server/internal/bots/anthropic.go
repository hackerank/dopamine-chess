package bots

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	toolName = "play_move"
	// maxTokens leaves room for one tool call with a short remark. A forced
	// tool call on Claude Haiku 5.5 skips thinking, so nothing else needs room.
	maxTokens = 200
)

// AnthropicClient asks a Claude model for a move through the Messages API.
// The model must accept a forced tool_choice (Claude Haiku 5.5 does; Claude
// Opus 5.5, Sonnet 5.5 and Fable return 400, which ends in fallback moves).
type AnthropicClient struct {
	sdk   anthropic.Client
	model string
}

// NewAnthropicClient returns the real client. opts lets tests point it at a
// fake server. The SDK's own retries are off: the Player makes the one retry,
// so a turn's time budget stays two attempts of AttemptTimeout.
func NewAnthropicClient(apiKey, model string, opts ...option.RequestOption) *AnthropicClient {
	base := []option.RequestOption{option.WithAPIKey(apiKey), option.WithMaxRetries(0)}
	return &AnthropicClient{sdk: anthropic.NewClient(append(base, opts...)...), model: model}
}

// Ask makes one Messages API call. The only tool is play_move, forced and
// strict, with the move as an enum of exactly the legal moves, so a valid
// answer cannot name anything else.
func (c *AnthropicClient) Ask(ctx context.Context, p Prompt) (Answer, error) {
	tool := anthropic.ToolParam{
		Name:        toolName,
		Description: anthropic.String("Play your move: one of the legal moves, with a one-sentence remark in character."),
		Strict:      anthropic.Bool(true),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"move": map[string]any{
					"type":        "string",
					"enum":        p.LegalMoves,
					"description": "Your move in UCI notation, exactly as it appears in the list of legal moves.",
				},
				"remark": map[string]any{
					"type":        "string",
					"description": "One short sentence, under 140 characters, said in character to your opponent.",
				},
			},
			Required:    []string{"move", "remark"},
			ExtraFields: map[string]any{"additionalProperties": false},
		},
	}

	resp, err := c.sdk.Messages.New(ctx, anthropic.MessageNewParams{
		Model:      c.model,
		MaxTokens:  maxTokens,
		System:     []anthropic.TextBlockParam{{Text: p.System}},
		Messages:   []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(p.User))},
		Tools:      []anthropic.ToolUnionParam{{OfTool: &tool}},
		ToolChoice: anthropic.ToolChoiceParamOfTool(toolName),
	})
	if err != nil {
		return Answer{Model: c.model}, describeError(err)
	}

	// Usage is billed whatever the answer holds, so report it every time.
	ans := Answer{Model: c.model, InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	if resp.StopReason == anthropic.StopReasonRefusal {
		return ans, ErrRefusal
	}
	for _, block := range resp.Content {
		call, ok := block.AsAny().(anthropic.ToolUseBlock)
		if !ok || call.Name != toolName {
			continue
		}
		var in struct {
			Move   string `json:"move"`
			Remark string `json:"remark"`
		}
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return ans, fmt.Errorf("%w: unreadable input", ErrNoMove)
		}
		ans.Move, ans.Remark = in.Move, in.Remark
		return ans, nil
	}
	return ans, fmt.Errorf("%w (stop_reason %s)", ErrNoMove, resp.StopReason)
}

// describeError keeps an API error to its status code. The SDK's own text
// includes the response body; a status is all the logs need.
func describeError(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return fmt.Errorf("messages API returned status %d", apiErr.StatusCode)
	}
	return fmt.Errorf("calling the messages API: %w", err)
}
