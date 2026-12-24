package conversations

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	aRun     = "20261029-080000-aaaaaa"
	noSuch   = "20261028-080000-ffffff"
	claudeAt = "claude-mac"
)

// claudesTask is a task Claude made and works on.
func (a *tended) claudesTask(t *testing.T, asked ClaudeNew) string {
	t.Helper()
	if asked.Goal == "" {
		asked.Goal = "Reach 3 % a day"
	}
	if asked.Backtests == nil {
		asked.Backtests = 2
	}
	if asked.Hours == nil {
		asked.Hours = 1
	}
	asked.Via = claudeAt
	made, err := a.NewClaudeTask(t.Context(), asked)
	if err != nil {
		t.Fatal(err)
	}
	return made.Text("id")
}

// refusedAs holds a call refused in words, of that kind.
func refusedAs(t *testing.T, err error, kind refuse.Kind, said string) {
	t.Helper()
	if !refuse.Is(err, kind) || !strings.Contains(err.Error(), said) {
		t.Errorf("want %q, got %v", said, err)
	}
}

func written(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true}))
}

func (a *tended) activityOf(t *testing.T, id string) string {
	t.Helper()
	events, err := a.Store.Read(id, store.Activity)
	if err != nil {
		t.Fatal(err)
	}
	return written(anys(events))
}

func TestANoteAndAConclusionAreHeldToTheirSizes(t *testing.T) {
	a := tend(t)
	id := a.claudesTask(t, ClaudeNew{})
	_, err := a.ClaudeNote(id, strings.Repeat("x", maxNote+1), claudeAt)
	refusedAs(t, err, refuse.Invalid, "4,000 characters at most")
	if _, err := a.ClaudeNote(id, strings.Repeat("é", maxNote), claudeAt); err != nil {
		t.Error("a note of its most:", err)
	}
	for range maxNotes - 2 {
		if err := a.Store.Append(id, store.Claude, pyjson.Obj("event", "note", "text", "n")); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := a.ClaudeNote(id, "the last", claudeAt); err != nil || left.Get("notes") != maxNotes {
		t.Error("the last note:", left.Get("notes"), err)
	}
	_, err = a.ClaudeNote(id, "one more", claudeAt)
	refusedAs(t, err, refuse.NotPossible, "200 notes at most")
	kept := make([]any, maxRunsKept+1)
	for i := range kept {
		kept[i] = fmt.Sprintf("20261029-080000-%06x", i)
	}
	_, err = a.ClaudeDone(id, Done{Conclusion: "Found.", RunsKept: kept})
	refusedAs(t, err, refuse.Invalid, "runs_kept: up to 20")
	if a.meta(t, id).In("task").Get("state") != taskWorking {
		t.Error("ended by a conclusion with a fault")
	}
}

func TestPastItsDeadlineOrItsBacktestsNoneIsAsked(t *testing.T) {
	a := tend(t)
	id := a.claudesTask(t, ClaudeNew{Backtests: 1})
	if _, err := a.ClaudeRan(id, aRun, "backtest_start", claudeAt); err != nil {
		t.Fatal(err)
	}
	_, err := a.ClaudeRoom(id, true)
	refusedAs(t, err, refuse.NotPossible, "1 backtests are used")
	if left, err := a.ClaudeRoom(id, false); err != nil || left.Get("backtests_left") != 0 {
		t.Error("an experiment opened for it:", err)
	}

	late := a.claudesTask(t, ClaudeNew{})
	a.w.now += 3600
	_, err = a.ClaudeRoom(late, true)
	refusedAs(t, err, refuse.NotPossible, "is past")
	a.w.now += claudeGrace - 1
	if ended, err := a.ExpireClaudeTasks(); err != nil || len(ended) != 0 {
		t.Error("ended within its grace:", ended, err)
	}
	_, err = a.HandToAgent(t.Context(), late, 2.0, "203.0.113.7", "", "")
	refusedAs(t, err, refuse.NotPossible, "is past")
	a.w.now++
	if ended, err := a.ExpireClaudeTasks(); err != nil || !slices.Contains(ended, late) {
		t.Error("after its grace:", ended, err)
	}
}

func TestClaudeTakesATaskBetweenTwoRequests(t *testing.T) {
	a := tend(t)

	// While a request works, then at its end: a question it asked is Claude's to ask, nobody else.
	id := a.task(t)
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", "running")); err != nil {
		t.Fatal(err)
	}
	took, err := a.ClaudeTake(id, claudeAt)
	if err != nil || took.Get("now") != false || !strings.Contains(took.Text("next"), "once the agent's request under way ends") {
		t.Fatal(written(took), err)
	}
	a.asks(t, id)
	task := a.meta(t, id).In("task")
	if workerOf(task) != workerClaude || task.Has("handover") || task.Get("question") != nil {
		t.Error("handed over:", written(task))
	}
	read, err := a.ClaudeTask(t.Context(), id, "task", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := written(read.Get("agent_asked")); got != `{"question":"Which?","choices":["a"],"why":"w"}` {
		t.Error("what the agent asked:", got)
	}

	// A task that waits for the operator's answer is not taken.
	waiting := a.task(t)
	a.asks(t, waiting)
	_, err = a.ClaudeTake(waiting, claudeAt)
	refusedAs(t, err, refuse.NotPossible, "waits for the operator's answer")

	// One whose request failed is taken at once, and that request is not asked again.
	failed := a.task(t)
	if _, err := a.Store.UpdateMeta(failed, pyjson.Obj("status", loop.Failed, "retry", true, "error", "no key")); err != nil {
		t.Fatal(err)
	}
	if took, err := a.ClaudeTake(failed, claudeAt); err != nil || took.Get("now") != true {
		t.Fatal(written(took), err)
	}
	meta := a.meta(t, failed)
	if meta.Text("status") != "idle" || meta.Get("error") != nil || meta.Get("retry") != false {
		t.Error("taken after a failure:", written(meta))
	}
	_, err = a.Retry(failed)
	refusedAs(t, err, refuse.NotPossible, "Only a request that failed")
}

func TestATaskOfClaudesFollowsAnEndedOneAndTheyAreFew(t *testing.T) {
	a := tend(t)
	first := a.claudesTask(t, ClaudeNew{})
	_, err := a.NewClaudeTask(t.Context(), ClaudeNew{Goal: "g", Backtests: 1, Hours: 1, Follows: first})
	refusedAs(t, err, refuse.NotPossible, "still works")
	_, err = a.NewClaudeTask(t.Context(), ClaudeNew{Goal: "g", Backtests: 1, Hours: 1, Follows: noSuch})
	refusedAs(t, err, refuse.Invalid, "No research task")
	if _, err := a.ClaudeNote(first, "The trailing stop loses.", claudeAt); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ClaudeDone(first, Done{Conclusion: "A wider stop holds.", RunsKept: []any{aRun}}); err != nil {
		t.Fatal(err)
	}
	second := a.claudesTask(t, ClaudeNew{Follows: first})
	if a.meta(t, first).In("task").Get("followed_by") != second || a.meta(t, second).In("task").Get("follows") != first {
		t.Error("not linked")
	}
	_, err = a.NewClaudeTask(t.Context(), ClaudeNew{Goal: "g", Backtests: 1, Hours: 1, Follows: first})
	refusedAs(t, err, refuse.NotPossible, "followed already")

	// Handed to the agent, its first request says what the one before found.
	if _, err := a.ClaudeNote(second, "A stop of -8 % halves the fall.", claudeAt); err != nil {
		t.Fatal(err)
	}
	meta, err := a.HandToAgent(t.Context(), second, 2.0, "203.0.113.7", "", "")
	if err != nil {
		t.Fatal(err)
	}
	asked := a.activityOf(t, second)
	for _, said := range []string{"goes on from another on the same brief, " + first, "A wider stop holds.",
		"The trailing stop loses.", "A stop of -8 % halves the fall.", "$2.00 and 2 backtests"} {
		if !strings.Contains(asked, said) {
			t.Errorf("the agent is not told %q: %s", said, asked)
		}
	}
	lines, err := a.claudeLines(second)
	if err != nil || len(untold(meta, lines)) != 0 {
		t.Error("told all of it, and the hand-over:", written(meta.Get("claude_told")), len(lines), err)
	}
	if followed, err := a.followed(t.Context(), noSuch); followed != "" || err != nil {
		t.Error("a task removed:", followed, err)
	}

	for range maxClaudeWorking - 1 { // the second is the agent's now
		a.claudesTask(t, ClaudeNew{})
	}
	a.claudesTask(t, ClaudeNew{})
	_, err = a.NewClaudeTask(t.Context(), ClaudeNew{Goal: "g", Backtests: 1, Hours: 1})
	refusedAs(t, err, refuse.NotPossible, "works on 5 tasks already")
}

func TestTheAgentsDollarsAreAddedToWhatIsSpent(t *testing.T) {
	a := tend(t)
	id := a.claudesTask(t, ClaudeNew{})
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("cost_usd", 1.25)); err != nil {
		t.Fatal(err)
	}
	meta, err := a.HandToAgent(t.Context(), id, 2.0, "203.0.113.7", "", "")
	if err != nil {
		t.Fatal(err)
	}
	task := meta.In("task")
	if got := written(task.In("budget").Get("usd")); got != "3.25" {
		t.Error("the task's budget:", got)
	}
}

// A note reaches the agent; a task it works on is noted only once taken.
func TestANoteHoldsNoSecretAndOnlyATaskTakenIsNoted(t *testing.T) {
	a := tend(t)
	_, err := a.ClaudeNote(a.task(t), "found", claudeAt)
	refusedAs(t, err, refuse.NotPossible, "take it first")
	id := a.claudesTask(t, ClaudeNew{})
	_, err = a.ClaudeNote(id, "Authorization: Bearer abcdef0123456789abcdef", claudeAt)
	refusedAs(t, err, refuse.Invalid, "nothing shaped like a key")
}
