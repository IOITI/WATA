// Package loop is one request of a conversation, from the operator's prompt to the answer: the Claude API's tool use, as
// a loop written here because each step is kept as it happens (the transcript, its activity, what it cost) and must
// outlive the process. A request goes on after a restart from what was kept, waits for backtests without calling the API,
// and stops between two tool calls, never in the middle of one that writes.
//
// Each answer is streamed: its text, the model's notes between tool calls and the growth of a tool call's input are told
// as they come, for the page that follows the conversation. The request's limits (tool calls, backtests, dollars) are said
// to the model when it starts, again near one of them, and held here whatever it does.
//
// A tool's picture is kept as a file of the conversation, as a file the operator attaches is, and the tool's result holds
// it: the model is sent its bytes with each later answer, the page shows it under the step.
package loop

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/pyjson"
)

// The names of the tools the loop knows.
const (
	MemorySave  = "memory_save"
	LuxAlgoCall = "luxalgo_call"
)

// BacktestsOf is how many backtests a call starts, which a request may do so often only: one, or one for each bar size.
func BacktestsOf(tool string, input any) int {
	if tool != "backtest_start" && tool != "backtest_derive" {
		return 0
	}
	asked, _ := input.(*pyjson.Object)
	if tool == "backtest_derive" && asked.Get("kind") == "bar_sizes" {
		return max(1, len(asked.List("sizes")))
	}
	return 1
}

const (
	// Server-side context editing: the oldest tool results cleared once a request's prompt passes this, the last few kept.
	ClearFromTokens    = 150_000
	KeepToolUses       = 8
	ClearAtLeastTokens = 30_000
)

// PromptFor is the system prompt that goes with these tools: the memory's rules with the memory's tools, LuxAlgo's with
// its.
func PromptFor(tools []*pyjson.Object) string {
	memory, luxalgo := false, false
	for _, tool := range tools {
		switch tool.Get("name") {
		case MemorySave:
			memory = true
		case LuxAlgoCall:
			luxalgo = true
		}
	}
	return prompts.System(memory, luxalgo)
}

func listed(objects []*pyjson.Object) []any {
	out := make([]any, len(objects))
	for i, one := range objects {
		out[i] = one
	}
	return out
}

// DigestOf names the prompt and tools a conversation was begun with: another one means its thinking blocks are
// another's.
func DigestOf(tools []*pyjson.Object) string {
	written, err := pyjson.Marshal([]any{PromptFor(tools), listed(tools)}, pyjson.Style{SortKeys: true})
	if err != nil {
		return "" // what the tools' definitions hold can be written
	}
	sum := sha256.Sum256(written)
	return hex.EncodeToString(sum[:])[:16]
}

func hour() *pyjson.Object { return pyjson.Obj("type", "ephemeral", "ttl", "1h") }

func tokensOf(kind string, value int) *pyjson.Object { return pyjson.Obj("type", kind, "value", value) }

// RequestParams is the request to the API: the prompt and tools cached for an hour, the conversation's tail too.
// dropBlock is for a conversation begun under another prompt or tools (an upgrade): its earlier thinking blocks are
// dropped, not refused.
func RequestParams(model claude.Model, effort string, tools []*pyjson.Object, messages []any, dropBlock bool) *pyjson.Object {
	display := "summarized"
	if model.Updates {
		display = "updates"
	}
	thinking := pyjson.Obj("type", "adaptive", "display", display)
	betas := []any{claude.ContextBeta}
	if model.Updates {
		betas = append(betas, claude.UpdatesBeta)
	}
	if dropBlock {
		thinking.Set("block_binding", pyjson.Obj("prefix_mismatch_behavior", "drop_block"))
		betas = append(betas, claude.BindingBeta)
	}
	sent := make([]any, len(tools))
	for i, tool := range tools {
		one := tool.Clone()
		one.Set("eager_input_streaming", true)
		sent[i] = one
	}
	params := pyjson.Obj(
		"model", model.ID,
		"max_tokens", claude.MaxOutput,
		"system", []any{pyjson.Obj("type", "text", "text", PromptFor(tools), "cache_control", hour())},
		"tools", sent,
		"messages", messages,
		"thinking", thinking,
		"output_config", pyjson.Obj("effort", effort),
		// Waits for backtests outlast five minutes: an hour's cache, then.
		"cache_control", hour(),
		"context_management", pyjson.Obj("edits", []any{pyjson.Obj(
			"type", "clear_tool_uses_20250919",
			"trigger", tokensOf("input_tokens", ClearFromTokens),
			"keep", tokensOf("tool_uses", KeepToolUses),
			"clear_at_least", tokensOf("input_tokens", ClearAtLeastTokens))}),
		"betas", betas,
	)
	if model.Fallbacks {
		params.Set("fallbacks", "default")
		params.Set("betas", append(betas, claude.FallbackBeta))
	}
	return params
}

// CountedParams is a request as the token count takes it: what only concerns the answer (its length, a fallback) left
// out. The tools stay as they are sent, streaming flag included: the thinking blocks are bound to them, and a count of
// tools written otherwise is refused as another conversation's.
func CountedParams(params *pyjson.Object) *pyjson.Object {
	counted := params.Clone()
	counted.Delete("max_tokens")
	counted.Delete("fallbacks")
	betas := params.List("betas")
	kept := []any{}
	for _, beta := range betas {
		if beta != claude.FallbackBeta {
			kept = append(kept, beta)
		}
	}
	counted.Set("betas", kept)
	return counted
}
