package loop

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
)

type answers struct {
	said []*pyjson.Object
	err  error
}

func (a *answers) Stream(context.Context, *pyjson.Object, func(*pyjson.Object)) (*pyjson.Object, error) {
	if a.err != nil {
		return nil, a.err
	}
	next := a.said[0]
	if len(a.said) > 1 {
		a.said = a.said[1:]
	}
	return next, nil
}

func writes(n int) *pyjson.Object {
	var content []any
	for i := range n {
		content = append(content, pyjson.Obj("type", "tool_use", "id", "t"+string(rune('a'+i)), "name", "write_one",
			"input", pyjson.Obj("k", 0)))
	}
	return pyjson.Obj("model", "claude-sonnet-5-5", "content", content, "stop_reason", "tool_use")
}

const conversation = "20261224-090000-0a1b2c"

func aRun(t *testing.T, provider Provider, tools *scripted, logged *bytes.Buffer) *Run {
	log := slog.New(slog.NewTextHandler(logged, nil))
	files := store.New(t.TempDir(), log)
	if err := files.Create(pyjson.Obj("id", conversation)); err != nil {
		t.Fatal(err)
	}
	return &Run{Conversation: conversation, Store: files, Provider: provider, Tools: tools,
		Settings: admin.Settings{Model: "claude-sonnet-5-5", Effort: "high", ToolCalls: 60, Backtests: 8, Dollars: 5},
		Publish:  func(*pyjson.Object) {}, Stopping: tools.stopping, Clock: func() float64 { return 1_766_566_800 }, Log: log}
}

func TestARequestStoppedBeforeItStartsAsksNothing(t *testing.T) {
	tools := &scripted{tools: toolDefinitions(9), stopped: true}
	outcome, err := aRun(t, &answers{}, tools, &bytes.Buffer{}).Do(context.Background())
	if err != nil || outcome != (Outcome{Status: Stopped, Detail: "Stopped by the operator before it started"}) {
		t.Fatal(outcome, err)
	}
}

func TestAMissingKeyIsSaidAndNotWarnedAbout(t *testing.T) {
	var logged bytes.Buffer
	outcome, err := aRun(t, &answers{err: claude.ErrNoKey}, &scripted{tools: toolDefinitions(9)}, &logged).
		Do(context.Background())
	sentence, _ := claude.FailureOf(claude.ErrNoKey)
	if err != nil || outcome.Status != Failed || outcome.Detail != sentence || logged.Len() != 0 {
		t.Fatal(outcome, err, logged.String())
	}
}

// Each call left once the operator stopped is answered as not run, not only the next one.
func TestEveryCallAfterAStopIsAnsweredAsNotRun(t *testing.T) {
	tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{pyjson.Obj("text", "done", "stop", true)}}
	run := aRun(t, &answers{said: []*pyjson.Object{writes(3)}}, tools, &bytes.Buffer{})
	outcome, err := run.Do(context.Background())
	if err != nil || outcome.Status != Stopped {
		t.Fatal(outcome, err)
	}
	lines, err := run.Store.Read(conversation, store.Messages)
	if err != nil {
		t.Fatal(err)
	}
	said := string(pyjson.MustMarshal(lines[len(lines)-1], pyjson.Style{Compact: true, Unicode: true}))
	if found := strings.Count(said, "Not run: the operator stopped the request"); found != 2 {
		t.Fatal(found, said)
	}
}

// What a request used before a restart counts against its limits after it.
func TestTheCallsMadeBeforeARestartAreCounted(t *testing.T) {
	tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{pyjson.Obj("text", "done")}}
	end := pyjson.Obj("model", "claude-sonnet-5-5", "content", []any{}, "stop_reason", "end_turn")
	run := aRun(t, &answers{said: []*pyjson.Object{writes(3), end}}, tools, &bytes.Buffer{})
	if _, err := run.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := &Run{Conversation: conversation, Store: run.Store}
	if err := again.Resume(); err != nil {
		t.Fatal(err)
	}
	if again.Used.ToolCalls != 3 || again.Used.USD != run.Used.USD {
		t.Fatal(again.Used)
	}
}

// A run on several bar sizes is as many backtests, and a call that asks for more than are left is not run.
func TestEachBarSizeIsABacktest(t *testing.T) {
	sizes := func(names ...any) *pyjson.Object { return pyjson.Obj("kind", "bar_sizes", "sizes", names) }
	for _, one := range []struct {
		tool  string
		input any
		want  int
	}{
		{"backtest_start", pyjson.Obj(), 1}, {"backtest_derive", pyjson.Obj("kind", "stress"), 1}, {"backtest_derive", sizes("R30", "R45", "R90"), 3},
		{"backtest_derive", sizes(), 1}, {"backtest_derive", "cut", 1}, {"backtest_result", sizes("R30"), 0},
	} {
		if got := BacktestsOf(one.tool, one.input); got != one.want {
			t.Errorf("%s %v: %d backtests, not %d", one.tool, one.input, got, one.want)
		}
	}
	run := aRun(t, &counted{}, &scripted{tools: toolDefinitions(9)}, &bytes.Buffer{})
	run.Used.Backtests = 5
	if said := run.refusal("backtest_derive", false, false, 0, 0, 3); said != "" {
		t.Errorf("three of the three left: %s", said)
	}
	if said := run.refusal("backtest_derive", false, false, 1, 1, 3); !strings.Contains(said, "may start 2 more of its 8 backtests, and this call asks for 3") {
		t.Errorf("three of the two left: %q", said)
	}
}

// A restart cut the request between an answer and its tools' results; its turn comes again, and it is not taken up. Without them
// the API would refuse whatever is asked next in the conversation.
func TestACutRequestThatIsNotTakenUpLeavesItsCallsAnswered(t *testing.T) {
	const spent = "This month's budget is spent"
	for name, c := range map[string]struct {
		task, stopped bool
		want          Outcome
	}{
		"a question":             {want: Outcome{Status: Failed, Detail: spent, Retry: true}},
		"a research task":        {task: true, want: Outcome{Status: Limit, Detail: spent}},
		"one the operator stops": {stopped: true, want: Outcome{Status: Stopped, Detail: "Stopped by the operator before it started"}},
	} {
		tools := &scripted{tools: toolDefinitions(9), stopped: c.stopped}
		run := aRun(t, &answers{}, tools, &bytes.Buffer{})
		run.Task, run.Room = c.task, func() (string, error) { return spent, nil }
		if err := run.message("assistant", writes(2).Get("content")); err != nil {
			t.Fatal(err)
		}
		outcome, err := run.Do(context.Background())
		if err != nil || outcome != c.want {
			t.Errorf("%s: %v %v", name, outcome, err)
		}
		lines, err := run.Store.Read(conversation, store.Messages)
		if err != nil || len(lines) != 2 || lines[1].Get("role") != "user" {
			t.Fatalf("%s: %v %v", name, lines, err)
		}
		for i, one := range lines[1].Objects("content") {
			if id := "t" + string(rune('a'+i)); one.Get("tool_use_id") != id || one.Get("is_error") != true {
				t.Errorf("%s: the call %s is answered %v", name, id, one)
			}
		}
	}
}
