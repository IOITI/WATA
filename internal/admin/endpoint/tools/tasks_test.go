package tools

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// one is a research task with room for one backtest.
type one struct {
	TaskWork
	ran []string
}

func (o *one) Room(string, string, bool) (*pyjson.Object, error) {
	if len(o.ran) > 0 {
		return nil, refuse.NotPossiblef("The task has no backtest left")
	}
	return pyjson.Obj(), nil
}

func (o *one) Ran(_, run, tool, via string) (*pyjson.Object, error) {
	o.ran = append(o.ran, tool+" "+run+" "+via)
	return pyjson.Obj("backtests_left", int64(0)), nil
}

// A task's run is asked while no other can be (two at once never pass its budget), and counted only once queued.
func TestATasksBacktestsStayWithinItsBudget(t *testing.T) {
	b, l, id := writing(t)
	work := &one{}
	b.research.Tasks = work
	l.during = func() {
		if b.research.asking.TryLock() {
			b.research.asking.Unlock()
			t.Error("another run of a task could be asked meanwhile")
		}
	}
	l.waiting = 3
	b.refuses("wait already", "backtest_start", runOf(id).Set("task_id", "20261019-200000-abcdef"))
	if len(work.ran) != 0 {
		t.Fatal("a refused run counted", work.ran)
	}
	l.waiting = 0
	answer := b.answer("backtest_derive", pyjson.Obj("run_id", "20261019-200000-abcdef", "kind", "stress", "experiment_id", id,
		"task_id", "20261019-200000-abcdef"))
	if len(work.ran) != 1 || work.ran[0] != "backtest_derive 20261019-210000-abcdef claude-mac" || answer.In("task").Get("backtests_left") == nil {
		t.Error(work.ran, string(pyjson.MustMarshal(answer, pyjson.Style{})))
	}
	b.refuses("no backtest left", "backtest_start", runOf(id).Set("task_id", "20261019-200000-abcdef"))
	if len(l.asked) != 0 {
		t.Error("asked past the budget")
	}
	// Without a task, a run is asked as before.
	l.during = nil
	if answer := b.answer("backtest_start", runOf(id)); answer.Has("task") {
		t.Error("counted in a task")
	}
}

func TestTheTasksAreNeitherThereWithoutTheAgentNorTheAgentsThroughTheseTools(t *testing.T) {
	b, _, _ := writing(t)
	id := pyjson.Obj("task_id", "20261019-200000-abcdef")
	b.refuses("need WATA's AI agent switched on", "task_get", pyjson.Obj())
	b.refuses("need WATA's AI agent switched on", "task_take", id)
	b.research.Tasks = &one{}
	agents := endpoint.WithCaller(t.Context(), endpoint.Caller{Name: "agent:20261019-200000-abcdef"})
	for tool, given := range map[string]*pyjson.Object{
		"task_take": id, "task_new": pyjson.Obj("goal", "Reach the goal", "backtests", int64(1), "hours", int64(1)),
		"task_note": pyjson.Obj("task_id", "20261019-200000-abcdef", "text", "n"),
		"task_done": pyjson.Obj("task_id", "20261019-200000-abcdef", "conclusion", "c"),
	} {
		answer := b.server.Call(agents, tool, given)
		if !answer.IsError || !strings.Contains(answer.Content[0].Text, "its own tasks with its own tools") {
			t.Error(tool, answer.Content[0].Text)
		}
	}
}

// keptMemory is a memory of one entry, paused by the operator.
type keptMemory struct {
	Memory
	read   []string
	reader string
}

func (k *keptMemory) Entries(string) ([]*pyjson.Object, error) {
	return []*pyjson.Object{pyjson.Obj("name", "range-ticks", "kind", "lesson", "description", "d", "body", "the text", "locked", true)}, nil
}

func (k *keptMemory) Pause() (any, error) {
	return pyjson.Obj("since", "2026-10-19T08:00:00Z", "by", "10.77.0.2"), nil
}

func (k *keptMemory) MarkRead(names []string, reader string) error {
	k.read, k.reader = append(k.read, names...), reader
	return nil
}

func (k *keptMemory) Save(memory.Author, string, memory.Change) (*pyjson.Object, string, error) {
	panic("written")
}

func TestTheMemoryIsListedWithoutItsTextAndReadByName(t *testing.T) {
	b := newBench(t)
	b.refuses("memory is not kept", "memory_list", pyjson.Obj())
	held := &keptMemory{}
	b.research.Memory = held
	listed, _ := b.call("memory_list", pyjson.Obj())
	if !strings.Contains(listed, "2026-10-19T08:00:00Z") || strings.Contains(listed, "10.77.0.2") || strings.Contains(listed, "the text") {
		t.Error("the pause says since when, never by whom, and no text is listed:", listed)
	}
	b.refuses("A kind is one of", "memory_list", pyjson.Obj("kind", "secret"))
	b.refuses("Read 1 to 10 entries", "memory_read", pyjson.Obj("names", []any{}))
	many := []any{}
	for range 11 {
		many = append(many, "range-ticks")
	}
	b.refuses("Read 1 to 10 entries", "memory_read", pyjson.Obj("names", many))
	if len(held.read) != 0 {
		t.Error("noted as read by a listing or a refusal")
	}
	found := b.answer("memory_read", pyjson.Obj("names", []any{"range-ticks", "nothing", "range-ticks"}))
	if len(found.List("entries")) != 1 || len(found.List("unknown")) != 1 || len(held.read) != 1 || held.reader != "claude-mac" {
		t.Error(string(pyjson.MustMarshal(found, pyjson.Style{})), held.read, held.reader)
	}
	b.refuses("revision is 0", "memory_write", pyjson.Obj("name", "x", "kind", "lesson", "description", "d", "body", "b", "revision", int64(-1)))
}
