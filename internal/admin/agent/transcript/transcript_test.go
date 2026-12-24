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

// A study that waits says how far it is and the request waits with it; a call still running when the request ends was cut
// short, and is never shown running.
func TestAWaitingStepAndACallCutShortAreSaidSo(t *testing.T) {
	activity := []*pyjson.Object{
		pyjson.Obj("request", int64(0), "event", "started", "at", "2026-10-13T07:00:00Z"),
		pyjson.Obj("request", int64(0), "event", "tool", "id", "t1", "tool", "pine_run", "at", "2026-10-13T07:00:01Z"),
		pyjson.Obj("request", int64(0), "event", "waiting", "id", "t1", "detail", "day 2 of 3"),
	}
	shown := func() (status any, step *pyjson.Object) {
		asked := Project(pyjson.Obj("id", "c"), activity, &pyjson.Object{}, nil).Objects("requests")[0]
		return asked.Get("status"), asked.Objects("steps")[0]
	}
	if status, step := shown(); status != "waiting" || step.Get("progress") != "day 2 of 3" || step.Get("state") != "running" {
		t.Error(status, step)
	}
	activity = append(activity, pyjson.Obj("request", int64(0), "event", "ended", "status", "stopped", "at", "2026-10-13T07:00:09Z"))
	if status, step := shown(); status != "stopped" || step.Get("state") != "cancelled" {
		t.Error(status, step)
	}
}

// Files count apart from what was asked and what the tools answered, and what was not counted is an empty list.
func TestTheContextViewCountsTheFilesApart(t *testing.T) {
	found := ContextView(View{Model: "m", Counted: pyjson.Obj("conversation", int64(1000), "thinking", int64(100), "files", int64(300)),
		Base: pyjson.Obj("system", int64(10), "tools", int64(20)), Composition: pyjson.Obj("asked", int64(1), "results", int64(1)), Files: 2})
	for _, part := range found.Objects("parts") {
		if part.Get("id") == "files" {
			if part.Get("tokens") != int64(300) || part.Get("count") != 2 {
				t.Error(part)
			}
			return
		}
	}
	t.Error("no files", string(pyjson.MustMarshal(found, pyjson.Style{})))
}
