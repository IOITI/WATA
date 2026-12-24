package tools

import (
	"log/slog"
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

// Claude's own entries are kept under its token's name: created at revision 0, changed from the revision read, never in
// an entry the operator locked nor while the operator paused the memory's changes.
func TestClaudeKeepsItsOwnEntriesThroughTheStoresChecks(t *testing.T) {
	b := newBench(t)
	held := memory.New(t.TempDir(), b.research.Now, func(text string) string {
		return strings.ReplaceAll(text, "sk-ant-", "***")
	}, slog.New(slog.DiscardHandler))
	b.research.Memory = held
	finding := func(body string, more ...any) *pyjson.Object {
		given := pyjson.Obj("name", "late-entries", "kind", "finding", "description", "Late entries lose", "body", body)
		for i := 0; i < len(more); i += 2 {
			given.Set(more[i].(string), more[i+1])
		}
		return given
	}
	review := pyjson.Obj("status", "holds", "new_days", int64(12))
	if made := b.answer("memory_write", finding("On 14 days.", "review", review)); made.Get("created") != "late-entries" || made.Get("revision") != int64(1) {
		t.Error(string(pyjson.MustMarshal(made, pyjson.Style{})))
	}
	b.refuses("already", "memory_write", finding("On 14 days."))
	b.refuses("changed since it was read", "memory_write", finding("Older.", "revision", int64(4)))
	if said := b.answer("memory_write", finding("On 20 days.", "revision", int64(1))); said.Get("changed") != "late-entries" || said.Get("revision") != int64(2) {
		t.Error(string(pyjson.MustMarshal(said, pyjson.Style{})))
	}
	if said := b.answer("memory_write", finding("On 20 days.", "revision", int64(2))); said.Get("unchanged") != "late-entries" {
		t.Error(string(pyjson.MustMarshal(said, pyjson.Style{})))
	}
	read := b.answer("memory_read", pyjson.Obj("names", []any{"late-entries"})).List("entries")[0].(*pyjson.Object)
	if read.Get("created_by") != "claude" || read.Get("updated_via") != "claude-mac" || read.In("review").Get("status") != "holds" {
		t.Error("the last review kept, under Claude's name:", string(pyjson.MustMarshal(read, pyjson.Style{})))
	}
	b.refuses("looks like a secret", "memory_write", finding("The key is sk-ant-api03-xxxx", "revision", int64(2)))
	b.refuses("Only a finding has a review", "memory_write", finding("Text.", "name", "a-lesson", "kind", "lesson", "review", review))
	operator := memory.Operator("10.77.0.2")
	if _, err := held.SetLock(operator, "late-entries", true); err != nil {
		t.Fatal(err)
	}
	b.refuses("locked by the operator", "memory_write", finding("New.", "revision", int64(3)))
	if _, err := held.SetPause(operator, true); err != nil {
		t.Fatal(err)
	}
	b.refuses("paused", "memory_write", finding("Another.", "name", "another"))
}
