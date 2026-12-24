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
