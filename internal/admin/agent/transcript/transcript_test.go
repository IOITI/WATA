package transcript

import (
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func block(kind string, more ...any) *pyjson.Object {
	return pyjson.Obj(append([]any{"type", kind}, more...)...)
}

// Where another model took over, what the one that declined wrote stays, and what it asked to do is never done.
func TestAfterAFallback(t *testing.T) {
	thought, partial, declined := block("thinking", "thinking", "…"), block("text", "text", "Partial"), block("tool_use", "id", "t0")
	searched, found := block("server_tool_use", "id", "s1"), block("web_search_tool_result", "tool_use_id", "s1")
	unanswered, stray := block("server_tool_use", "id", "s2"), block("web_search_tool_result", "tool_use_id", "s3")
	over, again := block("fallback"), block("fallback")
	call, after := block("tool_use", "id", "t1"), block("text", "text", "Going on.")
	type blocks = []*pyjson.Object
	for name, c := range map[string]struct {
		content, echoed, run blocks
		says                 string
	}{
		"none":           {blocks{thought, partial, call}, blocks{thought, partial, call}, blocks{call}, "Partial"},
		"one":            {blocks{thought, partial, declined, unanswered, over, call, after}, blocks{partial, over, call, after}, blocks{call}, "Going on."},
		"a search":       {blocks{searched, found, unanswered, stray, over, after}, blocks{searched, found, over, after}, nil, "Going on."},
		"two":            {blocks{partial, over, declined, again, call}, blocks{partial, again, call}, blocks{call}, ""},
		"from the start": {blocks{over, call}, blocks{over, call}, blocks{call}, ""},
	} {
		if echoed := Echoed(c.content); !slices.Equal(echoed, c.echoed) {
			t.Errorf("%s: sent back as %s", name, pyjson.MustMarshal(list(echoed), pyjson.Style{}))
		}
		if run := Runnable(c.content); !slices.Equal(run, c.run) {
			t.Errorf("%s: runs %s", name, pyjson.MustMarshal(list(run), pyjson.Style{}))
		}
		if says := AnswerText(c.content); says != c.says {
			t.Errorf("%s: says %q", name, says)
		}
	}
}

func TestTheThinkingWrittenIsThatOfTheModelsRead(t *testing.T) {
	line := func(role, model string, tokens int) *pyjson.Object {
		return pyjson.Obj("role", role, "model", model, "usage", pyjson.Obj("output_tokens_details", pyjson.Obj("thinking_tokens", int64(tokens))))
	}
	lines := []*pyjson.Object{line("assistant", "a", 500), line("user", "a", 7), line("assistant", "b", 11), line("assistant", "a", 50),
		pyjson.Obj("role", "assistant", "model", "a")}
	if got := ThinkingWritten(lines, []string{"a"}); got != 550 {
		t.Error(got)
	}
	if got := ThinkingWritten(lines, []string{"a", "b", "c"}); got != 561 {
		t.Error(got)
	}
}
