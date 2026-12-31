// Package prompts is what the agent is told: a system prompt that never changes (the API keeps a thinking block valid
// only while the prompt before it is the same, and caches it), with its memory's rules when it has its memory and
// LuxAlgo's when it has LuxAlgo's tools; the limits of each request in a note of its own at the request's start, and a
// note asking for the answer when one of them is near; its memory's list in the first words of a conversation, and what
// changed in it since in the first words of each later request; and the requests WATA writes by itself.
//
// The long texts are files under text/, held to Python's by the reference answers.
package prompts

import (
	"embed"
	"fmt"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

//go:embed text/*.txt
var files embed.FS

func text(name string) string {
	content, err := files.ReadFile("text/" + name + ".txt")
	if err != nil {
		return "" // every name read here is a file of the package: the tests read them all
	}
	return string(content)
}

// System is the system prompt, with the memory's rules when the agent has its memory, LuxAlgo's with its tools.
func System(memory, luxalgo bool) string {
	parts := []string{text("opening"), text("powers"), text("documentation"), text("work"), text("a_day")}
	if memory {
		parts = append(parts, text("memory"))
	}
	if luxalgo {
		parts = append(parts, text("luxalgo"))
	}
	// The bar a result must clear and the rules of Pine for WATA are the MCP endpoint's own words.
	parts = append(parts, text("do_not_believe"), text("pine_for_wata"), text("answer"))
	return strings.Join(parts, "\n\n") + "\n"
}

// The requests WATA writes by itself.

// Dossier asks a signal rule's go-live dossier.
func Dossier() string { return text("dossier_prompt") }

// Debrief asks the debrief of a trading day.
func Debrief() string { return text("debrief_prompt") }

// Briefing asks the morning briefing.
func Briefing() string { return text("briefing_prompt") }

// ConfigReview, RuleReview and DraftReview ask the review of a change before the operator saves it.
func ConfigReview() string { return text("config_review_prompt") }
func RuleReview() string   { return text("rule_review_prompt") }
func DraftReview() string  { return text("draft_review_prompt") }

// Limits are the limits of the request starting, said before it.
func Limits(toolCalls, backtests int, usd float64) string {
	said := "start no backtest (it reads and proposes only)"
	if backtests != 0 {
		said = fmt.Sprintf("start up to %d backtests (stress tests and checks included)", backtests)
	}
	return fmt.Sprintf("This request may make up to %d tool calls, %s, and cost up to $%s. Near one of them, answer "+
		"with what you have.", toolCalls, said, pynum.Fixed(usd, 2))
}

// WrapUp tells a request near one of its limits.
func WrapUp(what string) string {
	return "This request has used " + what + ": answer now with what you found, and start nothing more."
}

var (
	// What the agent is told of an entry's author in its memory's list.
	writtenBy = map[string]string{"operator": "the operator's", "agent": "yours", "claude": "Claude's, from outside WATA"}
	// What each change of the memory is said as, at a later request.
	changed = map[string]string{"created": "saved", "changed": "changed", "renamed": "renamed", "forgotten": "forgot",
		"restored": "brought back", "locked": "locked", "unlocked": "unlocked"}
)

// said is str(of.get(name)).
func said(of *pyjson.Object, name string) string { return pytext.Str(of.Get(name)) }

func or(value, otherwise any) string {
	if pyjson.Truthy(value) {
		return pytext.Str(value)
	}
	return pytext.Str(otherwise)
}

// MemoryIndex is the memory's list at a conversation's start: an entry a line, read whole with memory_read. paused is
// the operator's pause of its changes, or nil.
func MemoryIndex(entries []*pyjson.Object, paused *pyjson.Object) string {
	out := "Your memory is empty: save what a later conversation needs with memory_save."
	if len(entries) > 0 {
		var lines []string
		for _, entry := range entries {
			by, _ := entry.Get("created_by").(string)
			mark, known := writtenBy[by]
			if !known {
				mark = "yours"
			}
			marks := []string{mark}
			if pyjson.Truthy(entry.Get("locked")) {
				marks = append(marks, "locked")
			}
			marks = append(marks, "changed "+pytext.Head(or(entry.Get("updated_at"), ""), 10))
			lines = append(lines, fmt.Sprintf("- [%s] %s: %s (%s)", said(entry, "kind"), said(entry, "name"),
				said(entry, "description"), strings.Join(marks, ", ")))
		}
		noun := "entries"
		if len(entries) == 1 {
			noun = "entry"
		}
		out = fmt.Sprintf("Your memory, %d %s (read one whole with memory_read before relying on it):\n", len(entries), noun) +
			strings.Join(lines, "\n")
	}
	if paused.Len() > 0 {
		out += "\nThe operator paused its changes (since " + said(paused, "since") + "): read it, change nothing."
	}
	return out
}

// MemoryChanges is what the operator, Claude or other conversations changed in the memory since this conversation last
// saw it, from the journal's lines; empty when nothing did.
func MemoryChanges(lines []*pyjson.Object) string {
	var out []string
	for _, line := range lines {
		action, _ := line.Get("action").(string)
		name := line.Get("name")
		who := "another conversation"
		switch line.Get("by") {
		case "operator":
			who = "the operator"
		case "claude":
			who = "Claude, from outside WATA,"
		}
		verb, known := changed[action]
		switch {
		case action == "paused":
			out = append(out, "the operator paused its changes: read it, change nothing")
		case action == "resumed":
			out = append(out, "the operator resumed its changes")
		case known && pyjson.Truthy(name):
			after, _ := line.Get("after").(*pyjson.Object)
			what := ""
			if (action == "created" || action == "changed" || action == "restored") &&
				pyjson.Truthy(after.Get("description")) {
				what = ": " + said(after, "description")
			}
			renamed := ""
			if action == "renamed" && pyjson.Truthy(line.Get("from")) {
				renamed = " (from " + said(line, "from") + ")"
			}
			out = append(out, fmt.Sprintf("%s %s %s%s%s", who, verb, pytext.Str(name), renamed, what))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "Your memory changed since your last request:\n- " + strings.Join(out, "\n- ")
}
