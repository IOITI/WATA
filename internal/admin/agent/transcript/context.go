package transcript

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

var (
	thinkingTypes = []string{"thinking", "redacted_thinking"}
	sentAs        = []string{"image", "document"}
)

// length is len(json.dumps(value)).
func length(value any) int {
	written, err := pyjson.Marshal(value, pyjson.Style{})
	if err != nil {
		return 0 // what a line of JSON gave can be written again
	}
	return len(written)
}

// resultLength is a tool result's characters: its picture's are not (the files are counted apart, by the API).
func resultLength(content any) int {
	if text, is := content.(string); is {
		return pytext.Len(text)
	}
	total := 0
	for _, block := range Blocks(content) {
		switch kind, _ := block.Get("type").(string); {
		case kind == "text":
			total += pytext.Len(block.Text("text"))
		case !slices.Contains(sentAs, kind):
			total += length(block)
		}
	}
	return total
}

// Composition is the characters of a conversation as the API is sent it, by kind (asked, calls, results, answers), its
// thinking aside.
func Composition(messages []any) *pyjson.Object {
	sizes := map[string]int{}
	for _, message := range Blocks(messages) {
		for _, block := range Blocks(message.Get("content")) {
			switch kind := block.Get("type"); {
			case kind == "text":
				where := "asked"
				if message.Get("role") == "assistant" {
					where = "answers"
				}
				sizes[where] += pytext.Len(block.Text("text"))
			case kind == "tool_use" || kind == serverToolUse:
				input := block.Get("input")
				if !pyjson.Truthy(input) {
					input = &pyjson.Object{}
				}
				sizes["calls"] += pytext.Len(block.Text("name")) + length(input)
			case hasResultSuffix(block):
				sizes["results"] += resultLength(block.Get("content"))
			}
		}
	}
	said := &pyjson.Object{}
	for _, kind := range kinds {
		said.Set(kind, sizes[kind])
	}
	return said
}

func hasResultSuffix(block *pyjson.Object) bool {
	kind := typeOf(block)
	return len(kind) >= len("tool_result") && kind[len(kind)-len("tool_result"):] == "tool_result"
}

func message(of *pyjson.Object, content []any) *pyjson.Object {
	changed := of.Clone()
	changed.Set("content", content)
	return changed
}

var dot = pyjson.Obj("type", "text", "text", ".")

// EndingWithOperator is the conversation as its next request would end it, with the operator's words (block for them).
func EndingWithOperator(messages []any, block *pyjson.Object) []any {
	if len(messages) > 0 {
		if last, is := messages[len(messages)-1].(*pyjson.Object); is && last.Get("role") == "user" {
			content := append(list(Blocks(last.Get("content"))), block)
			return append(slices.Clone(messages[:len(messages)-1]), message(last, content))
		}
	}
	return append(slices.Clone(messages), pyjson.Obj("role", "user", "content", []any{block}))
}

func isSentAs(value any) bool {
	block, is := value.(*pyjson.Object)
	if !is {
		return false
	}
	kind, _ := block.Get("type").(string)
	return slices.Contains(sentAs, kind)
}

// WithoutFiles is the conversation without its files, the tools' pictures too: what tells how many tokens they hold.
func WithoutFiles(messages []any) []any {
	stripped := []any{}
	for _, one := range Blocks(messages) {
		if content, is := one.Get("content").([]any); is && one.Get("role") == "user" {
			kept := []any{}
			for _, block := range Blocks(content) {
				if isSentAs(block) {
					continue
				}
				if inside, is := parts(block); is {
					left := slices.DeleteFunc(slices.Clone(inside), isSentAs)
					if len(left) == 0 {
						left = []any{dot}
					}
					block = message(block, left)
				}
				kept = append(kept, block)
			}
			if len(kept) == 0 {
				kept = []any{dot}
			}
			one = message(one, kept)
		}
		stripped = append(stripped, one)
	}
	return stripped
}

func isThinking(block *pyjson.Object) bool {
	kind, _ := block.Get("type").(string)
	return slices.Contains(thinkingTypes, kind)
}

// WithoutThinking is the conversation without its thinking blocks: what tells how many tokens its thinking holds.
func WithoutThinking(messages []any) []any {
	stripped := []any{}
	for _, one := range Blocks(messages) {
		if content, is := one.Get("content").([]any); is && one.Get("role") == "assistant" {
			kept := list(slices.DeleteFunc(Blocks(content), isThinking))
			if len(kept) == 0 {
				kept = []any{dot}
			}
			one = message(one, kept)
		}
		stripped = append(stripped, one)
	}
	return stripped
}

// ThinkingWriters are the models whose thinking the transcript holds, sorted.
func ThinkingWriters(lines []*pyjson.Object) []string {
	var writers []string
	for _, line := range lines {
		if line.Get("role") == "assistant" && pyjson.Truthy(line.Get("model")) &&
			slices.ContainsFunc(Echoed(Blocks(line.Get("content"))), isThinking) {
			writers = append(writers, line.Text("model"))
		}
	}
	slices.Sort(writers)
	return slices.Compact(writers)
}

func object(of *pyjson.Object, name string) *pyjson.Object {
	value, _ := of.Get(name).(*pyjson.Object)
	return value
}

// count is "value or 0" of a token count.
func count(of *pyjson.Object, name string) int64 {
	if whole, is := pyjson.Whole(of.Get(name)); is {
		return whole
	}
	return 0
}

// ThinkingWritten is the thinking the answers wrote, as their usage says, of the models reads names.
func ThinkingWritten(lines []*pyjson.Object, reads []string) int64 {
	var total int64
	for _, line := range lines {
		model, _ := line.Get("model").(string)
		if line.Get("role") == "assistant" && slices.Contains(reads, model) {
			total += count(object(object(line, "usage"), "output_tokens_details"), "thinking_tokens")
		}
	}
	return total
}

// CallSize is the conversation's size an answer leaves: its prompt and its output, which the next request carries on.
func CallSize(usage *pyjson.Object, model any, at string) *pyjson.Object {
	tokens := count(usage, "input_tokens") + count(usage, "cache_read_input_tokens") +
		count(usage, "cache_creation_input_tokens") + count(usage, "output_tokens")
	return pyjson.Obj("tokens", tokens, "model", model, "at", at)
}

func orNil(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

// LastCall is what the last answer of the API used: its prompt, cached or not, its output, what context editing cleared.
// Nil while no answer has come.
func LastCall(lines []*pyjson.Object) *pyjson.Object {
	for _, line := range slices.Backward(lines) {
		usage := object(line, "usage")
		if line.Get("role") != "assistant" || usage.Len() == 0 {
			continue
		}
		uncached := count(usage, "input_tokens")
		read, written := count(usage, "cache_read_input_tokens"), count(usage, "cache_creation_input_tokens")
		var clearedTokens, clearedUses int64
		for _, edit := range object(line, "context_management").Objects("applied_edits") {
			clearedTokens += count(edit, "cleared_input_tokens")
			clearedUses += count(edit, "cleared_tool_uses")
		}
		var dropped *pyjson.Object
		changes, _ := line.Get("input_transformations").([]any)
		for _, change := range Blocks(changes) {
			if change.Get("type") != "thinking_dropped" {
				continue
			}
			reason := "unknown"
			if pyjson.Truthy(change.Get("reason")) {
				reason = change.Text("reason")
			}
			if dropped == nil {
				dropped = &pyjson.Object{}
			}
			dropped.Set(reason, count(dropped, reason)+1)
		}
		var notes any
		if dropped != nil {
			notes = dropped
		}
		return pyjson.Obj("at", line.Get("at"), "model", line.Get("model"), "usd", line.Get("usd"),
			"prompt", uncached+read+written, "uncached", uncached, "cache_read", read, "cache_write", written,
			"output", count(usage, "output_tokens"),
			"thinking", object(usage, "output_tokens_details").Get("thinking_tokens"),
			"cleared_tokens", orNil(clearedTokens), "cleared_tool_uses", orNil(clearedUses), "dropped_notes", notes)
	}
	return nil
}

// shares splits tokens as sizes are, in whole numbers that add up to it.
func shares(tokens int64, sizes *pyjson.Object) map[string]int64 {
	split := map[string]int64{}
	var whole int64
	for name := range sizes.Keys() {
		whole += count(sizes, name)
	}
	if tokens <= 0 || whole <= 0 {
		return split
	}
	exact := map[string]float64{}
	var names []string
	left := tokens
	for name := range sizes.Keys() {
		exact[name] = float64(tokens*count(sizes, name)) / float64(whole)
		split[name] = int64(exact[name])
		left -= split[name]
		names = append(names, name)
	}
	slices.SortStableFunc(names, func(a, b string) int {
		return cmp.Compare(exact[b]-float64(split[b]), exact[a]-float64(split[a]))
	})
	for _, name := range names[:min(max(left, 0), int64(len(names)))] {
		split[name]++
	}
	return split
}

// View is what ContextView is given.
type View struct {
	Model, Label       string
	Window, AnswerRoom any
	Tools              int
	// Counted is the API's counts of the conversation (conversation, thinking, cleared, files), Base those of the
	// system prompt and of the tools (system, tools): nil without the API.
	Counted, Base   *pyjson.Object
	Composition     *pyjson.Object
	Last            *pyjson.Object // LastCall's, or nil
	ThinkingWritten int64
	Unread          []string
	Clearing        *pyjson.Object
	Files           int
}

func part(id string, tokens int64, more ...any) *pyjson.Object {
	return pyjson.Obj(append([]any{"id", id, "tokens", tokens}, more...)...)
}

// ContextView is the next request in the model's context window, part by part. The system prompt, the tools and the
// conversation's thinking are counted by the API (Base, Counted); the rest of the conversation is split by its length
// (estimated), the files attached apart, counted by the API too. Without the API's counts, the last answer's prompt and
// output stand for the conversation, and its thinking for what the answers wrote.
func ContextView(v View) *pyjson.Object {
	parts := []*pyjson.Object{}
	if v.Base != nil {
		parts = append(parts, pyjson.Obj("id", "system", "tokens", v.Base.Get("system")),
			pyjson.Obj("id", "tools", "tokens", v.Base.Get("tools"), "count", v.Tools))
	}
	var how, cleared any
	var conversation, thinking, inFiles int64
	known := false
	if v.Counted != nil && v.Base != nil {
		how, known = "counted", true
		conversation, thinking = count(v.Counted, "conversation"), count(v.Counted, "thinking")
		if pyjson.Truthy(v.Counted.Get("cleared")) {
			cleared = v.Counted.Get("cleared")
		}
		inFiles = count(v.Counted, "files")
	} else if v.Last != nil {
		how, known = "estimated", true
		conversation = count(v.Last, "prompt") + count(v.Last, "output")
		if v.Base != nil {
			conversation -= count(v.Base, "system") + count(v.Base, "tools")
		}
		thinking, cleared = v.ThinkingWritten, v.Last.Get("cleared_tokens")
	}
	switch {
	case known && v.Base != nil:
		thinking = max(0, min(thinking, conversation))
		inFiles = max(0, min(inFiles, conversation-thinking))
		rest := shares(max(conversation-thinking-inFiles, 0), v.Composition)
		if inFiles != 0 {
			parts = append(parts, part("files", inFiles, "count", v.Files))
		}
		parts = append(parts, part("asked", rest["asked"], "estimated", true),
			part("thinking", thinking, "estimated", how == "estimated"),
			part("calls", rest["calls"], "estimated", true),
			part("results", rest["results"], "estimated", true),
			part("answers", rest["answers"], "estimated", true))
	case known:
		// Only the whole is known: the last answer's prompt and output.
		parts = []*pyjson.Object{part("conversation", max(conversation, 0), "estimated", true)}
	}
	if how == nil && v.Base != nil {
		how = "counted"
	}
	var total any
	if len(parts) > 0 {
		var sum int64
		for _, one := range parts {
			sum += count(one, "tokens")
		}
		total = sum
	}
	var last any
	if v.Last != nil {
		last = v.Last
	}
	unread := v.Unread
	if unread == nil {
		unread = []string{}
	}
	return pyjson.Obj("model", v.Model, "label", v.Label, "window", v.Window, "answer_room", v.AnswerRoom, "how", how,
		"total", total, "parts", list(parts), "cleared", cleared, "clearing", v.Clearing, "last", last, "unread", unread)
}
