// Package claude is the Claude API as the AI agent uses it: the models it may choose, what each accepts and costs, and
// the calls it makes, a request's body written by us byte for byte and the answers kept as Python's SDK writes them.
//
// Prices are Anthropic's list prices, per million tokens, as of PricesOf: what a request costs is an estimate, and the
// pages say so. A cache write costs 1.25 times the input price for five minutes and twice for an hour; a cache read is
// each model's own price.
package claude

import (
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	// PricesOf is when the prices were read.
	PricesOf = "2026-11"
	// Above this many tokens of prompt, Haiku 5.5 bills its second rate.
	longPromptTokens = 100_000
	cacheWrite5m     = 1.25
	cacheWrite1h     = 2.0
	// MaxOutput is the answer's length at most: thinking counts in it, and a long tool call (a script) too.
	MaxOutput = 64_000
)

// The betas a request may use.
const (
	FallbackBeta = "server-side-fallback-2026-07-01"
	UpdatesBeta  = "thinking-display-updates-2026-08-18"
	ContextBeta  = "context-management-2025-06-27"
	BindingBeta  = "thinking-binding-controls-2026-08-01"
)

// Model is one of the Claude API's.
type Model struct {
	ID, Label                string
	Input, Output, CacheRead float64
	// Haiku 5.5's second rate, above 100,000 tokens of prompt; zero without one.
	LongInput, LongOutput, LongCacheRead float64
	// Anthropic's server-side fallback when its classifiers decline a request (fallbacks: "default").
	Fallbacks bool
	// Its notes between tool calls returned as they come (thinking display "updates"); "summarized" otherwise.
	Updates bool
	// Its context window and its longest answer, until the Models API says them for the key (ModelInfo).
	Window, MaxOutput int
	// The models whose thinking it reads: a note another model wrote that it cannot read is left out of its requests by
	// the API, which answers without that reasoning.
	Reads []string
}

func model(id, label string, input, output, cacheRead float64, reads ...string) Model {
	return Model{ID: id, Label: label, Input: input, Output: output, CacheRead: cacheRead, Fallbacks: true,
		Updates: true, Window: 1_000_000, MaxOutput: 128_000, Reads: reads}
}

// Models are what a request may choose, then the models a fallback may answer with.
func Models() []Model {
	haiku := model("claude-haiku-5-5", "Claude Haiku 5.5", 0.10, 0.50, 0.01,
		"claude-haiku-5-5", "claude-sonnet-5", "claude-opus-4-8")
	haiku.LongInput, haiku.LongOutput, haiku.LongCacheRead = 0.50, 2.50, 0.05
	haiku.Fallbacks, haiku.Updates = false, false
	return []Model{
		model("claude-opus-5-5", "Claude Opus 5.5", 4.0, 20.0, 0.20,
			"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-opus-5", "claude-opus-4-8", "claude-sonnet-5"),
		model("claude-sonnet-5-5", "Claude Sonnet 5.5", 2.0, 10.0, 0.20,
			"claude-sonnet-5-5", "claude-haiku-5-5", "claude-sonnet-5", "claude-opus-4-8"),
		haiku,
		// It reads every current model's thinking, and no other model reads its own.
		model("claude-fable-5-2", "Claude Fable 5.2", 8.0, 40.0, 0.20, "claude-fable-5-2", "claude-fable-5-1",
			"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-opus-5", "claude-opus-4-8", "claude-sonnet-5"),
		model("claude-fable-5-1", "Claude Fable 5.1", 10.0, 50.0, 0.25,
			"claude-fable-5-1", "claude-opus-5-5", "claude-opus-5", "claude-opus-4-8"),
		model("claude-opus-5", "Claude Opus 5", 5.0, 25.0, 0.50),
		model("claude-opus-4-8", "Claude Opus 4.8", 5.0, 25.0, 0.50),
		model("claude-sonnet-5", "Claude Sonnet 5", 2.0, 10.0, 0.20),
	}
}

// A model the table does not know is priced as the dearest of the Opus line, never as nothing.
const unknownPricedAs = "claude-opus-5"

// ModelOf is the model of an id, and whether the table knows it.
func ModelOf(id string) (Model, bool) {
	for _, one := range Models() {
		if one.ID == id {
			return one, true
		}
	}
	return Model{}, false
}

// LabelOf is how a model is named; an unknown one by its id.
func LabelOf(id string) string {
	if one, known := ModelOf(id); known {
		return one.Label
	}
	return id
}

// UnreadBy is, of the models that wrote a conversation's notes, those whose notes a model cannot read, sorted.
func UnreadBy(id string, writers []string) []string {
	one, _ := ModelOf(id)
	unread := []string{}
	for _, writer := range writers {
		if !slices.Contains(one.Reads, writer) {
			unread = append(unread, writer)
		}
	}
	slices.Sort(unread)
	return unread
}

// CostOf is what an answer cost, in dollars: per model of its iterations when a fallback answered part of it.
func CostOf(usage *pyjson.Object, id string) float64 {
	var costs []float64
	iterations, _ := usage.Get("iterations").([]any)
	for _, value := range iterations {
		if entry, is := value.(*pyjson.Object); is && entry.Has("input_tokens") {
			of := entry.Text("model")
			if of == "" {
				of = id
			}
			costs = append(costs, cost(entry, of))
		}
	}
	if len(costs) > 0 {
		return pynum.Sum(costs)
	}
	return cost(usage, id)
}

func tokens(of *pyjson.Object, name string) float64 {
	x, _ := pyjson.Number(of.Get(name))
	return x
}

func cost(usage *pyjson.Object, id string) float64 {
	one, known := ModelOf(id)
	if !known {
		one, _ = ModelOf(unknownPricedAs)
	}
	uncached, written := tokens(usage, "input_tokens"), tokens(usage, "cache_creation_input_tokens")
	read, output := tokens(usage, "cache_read_input_tokens"), tokens(usage, "output_tokens")
	written5m, written1h := written, 0.0
	if split, is := usage.Get("cache_creation").(*pyjson.Object); is && split.Len() > 0 {
		written5m, written1h = tokens(split, "ephemeral_5m_input_tokens"), tokens(split, "ephemeral_1h_input_tokens")
	}
	input, out, cached := one.Input, one.Output, one.CacheRead
	if one.LongInput != 0 && uncached+written+read > longPromptTokens {
		input, out, cached = one.LongInput, one.LongOutput, one.LongCacheRead
	}
	// Each product rounded by itself, added from the left, as Python does.
	dollars := float64(uncached * input)
	dollars = float64(dollars + float64(float64(written5m*input)*cacheWrite5m))
	dollars = float64(dollars + float64(float64(written1h*input)*cacheWrite1h))
	dollars = float64(dollars + float64(read*cached))
	dollars = float64(dollars + float64(output*out))
	return dollars / 1_000_000
}
