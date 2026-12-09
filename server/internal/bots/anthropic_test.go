package bots

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const fakeKey = "sk-ant-test-not-a-real-key"

// fakeAPI is a stand-in for the Messages API: it records each request and
// answers with status and body.
func fakeAPI(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32, *map[string]any, *http.Header) {
	t.Helper()
	var calls atomic.Int32
	var gotBody map[string]any
	var gotHeader http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		gotHeader = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &gotBody, &gotHeader
}

func message(stopReason, content string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",` +
		`"content":[` + content + `],"stop_reason":"` + stopReason + `","stop_sequence":null,` +
		`"usage":{"input_tokens":1234,"output_tokens":42}}`
}

const playMove = `{"type":"tool_use","id":"toolu_1","name":"play_move","input":{"move":"e2e4","remark":"The centre is mine."}}`

var testPrompt = Prompt{System: "You are a chess bot.", User: "Position (FEN): ...", LegalMoves: []string{"d2d4", "e2e4", "g1f3"}}

func newFakeClient(srv *httptest.Server) *AnthropicClient {
	return NewAnthropicClient(fakeKey, "claude-haiku-5-5", option.WithBaseURL(srv.URL))
}

func TestAnthropicClientRequestShape(t *testing.T) {
	srv, _, body, header := fakeAPI(t, 200, message("tool_use", playMove))
	if _, err := newFakeClient(srv).Ask(context.Background(), testPrompt); err != nil {
		t.Fatal(err)
	}
	b := *body

	if b["model"] != "claude-haiku-5-5" || b["max_tokens"] != float64(200) {
		t.Errorf("model %v, max_tokens %v; want claude-haiku-5-5, 200", b["model"], b["max_tokens"])
	}
	for _, banned := range []string{"temperature", "top_p", "top_k", "thinking"} {
		if _, ok := b[banned]; ok {
			t.Errorf("request sends %q; Claude Haiku 5.5 must not get it", banned)
		}
	}
	if !strings.Contains(mustJSON(b["system"]), "You are a chess bot.") {
		t.Errorf("system = %v", b["system"])
	}
	if !strings.Contains(mustJSON(b["messages"]), "Position (FEN): ...") {
		t.Errorf("messages = %v", b["messages"])
	}

	// One strict tool whose move is an enum of exactly the legal moves.
	tools, _ := b["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v, want exactly play_move", b["tools"])
	}
	tool := tools[0].(map[string]any)
	schema := tool["input_schema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	enum := toStrings(props["move"].(map[string]any)["enum"])
	if tool["name"] != "play_move" || tool["strict"] != true || schema["additionalProperties"] != false {
		t.Errorf("tool = %v; want play_move, strict, additionalProperties false", tool)
	}
	if !slices.Equal(enum, testPrompt.LegalMoves) {
		t.Errorf("move enum = %v, want %v", enum, testPrompt.LegalMoves)
	}
	if !slices.Equal(toStrings(schema["required"]), []string{"move", "remark"}) {
		t.Errorf("required = %v, want [move remark]", schema["required"])
	}
	if mustJSON(b["tool_choice"]) != `{"name":"play_move","type":"tool"}` {
		t.Errorf("tool_choice = %s, want the forced play_move tool", mustJSON(b["tool_choice"]))
	}
	// SDK v2 sends the key as "Authorization: Bearer"; older versions used x-api-key.
	if header.Get("X-Api-Key") != fakeKey && header.Get("Authorization") != "Bearer "+fakeKey {
		t.Error("the API key was not sent (neither Authorization nor x-api-key)")
	}
	if header.Get("X-Stainless-Retry-Count") != "0" {
		t.Errorf("retry count header = %q, want 0", header.Get("X-Stainless-Retry-Count"))
	}
}

func TestAnthropicClientReadsTheAnswer(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantMove   string
		wantErr    error // nil: success; errAny: any error
		wantTokens bool
	}{
		{name: "a play_move call", status: 200, body: message("tool_use", playMove), wantMove: "e2e4", wantTokens: true},
		{name: "a refusal", status: 200, body: message("refusal", ""), wantErr: ErrRefusal, wantTokens: true},
		{name: "text instead of a tool call", status: 200, body: message("end_turn", `{"type":"text","text":"I play e4."}`), wantErr: ErrNoMove, wantTokens: true},
		{name: "a different tool", status: 200, body: message("tool_use", `{"type":"tool_use","id":"t","name":"resign","input":{}}`), wantErr: ErrNoMove, wantTokens: true},
		{name: "cut off at max_tokens", status: 200, body: message("max_tokens", `{"type":"text","text":"Let me th"}`), wantErr: ErrNoMove, wantTokens: true},
		{name: "a server error", status: 500, body: `{"type":"error","error":{"type":"api_error","message":"boom"}}`, wantErr: errAny},
		{name: "a bad key", status: 401, body: `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, wantErr: errAny},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _, _, _ := fakeAPI(t, tt.status, tt.body)
			ans, err := newFakeClient(srv).Ask(context.Background(), testPrompt)

			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr == errAny && err == nil:
				t.Fatal("want an error")
			case tt.wantErr != nil && tt.wantErr != errAny && !errors.Is(err, tt.wantErr):
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if ans.Move != tt.wantMove {
				t.Errorf("Move = %q, want %q", ans.Move, tt.wantMove)
			}
			if tt.wantTokens && (ans.InputTokens != 1234 || ans.OutputTokens != 42) {
				t.Errorf("tokens = %d/%d, want 1234/42 (billed even when unusable)", ans.InputTokens, ans.OutputTokens)
			}
			if err != nil && strings.Contains(err.Error(), fakeKey) {
				t.Errorf("the error text contains the API key: %v", err)
			}
		})
	}
}

// The SDK would retry 429 and 5xx twice on its own; our Player owns the one
// retry, so the client must make exactly one HTTP request per Ask.
func TestAnthropicClientNeverRetriesOnItsOwn(t *testing.T) {
	for _, status := range []int{429, 500, 529} {
		srv, calls, _, _ := fakeAPI(t, status, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`)
		_, _ = newFakeClient(srv).Ask(context.Background(), testPrompt)
		if got := calls.Load(); got != 1 {
			t.Errorf("status %d: %d HTTP requests, want 1", status, got)
		}
	}
}

var errAny = errors.New("any error")

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
