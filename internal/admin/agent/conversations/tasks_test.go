package conversations

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// tended is an agent on a clock of the test's, its journal of ends and what it published.
type tended struct {
	*Agent
	w     *world
	root  string
	ended []string
	log   *bytes.Buffer
}

func tend(t *testing.T) *tended {
	t.Helper()
	root := t.TempDir()
	w := &world{now: 1_796_000_000}
	w.replies = []*pyjson.Object{pyjson.Obj("status", 500, "body", "no")}
	made := &tended{Agent: w.agent(t, root), w: w, root: root, log: new(bytes.Buffer)}
	made.Log = slog.New(slog.NewTextHandler(made.log, nil))
	made.OnTaskEnded(func(id string, task *pyjson.Object) error {
		made.ended = append(made.ended, id+" "+task.Text("state"))
		return nil
	})
	return made
}

// task is a new task's id, taken off the queue as if its first request were over.
func (a *tended) task(t *testing.T) string {
	t.Helper()
	meta, err := a.CreateTask(t.Context(), Task{Goal: "Find one.", By: "203.0.113.7",
		Budget: pyjson.Obj("usd", 2.0, "backtests", 1, "hours", 3.0), Hypothesis: pyjson.Obj("id", "q00000001",
			"title", "T", "family", "f", "extra", 1)})
	if err != nil {
		t.Fatal(err)
	}
	a.queue, a.queuedIDs = nil, map[string]bool{}
	id := meta.Text("id")
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", "idle")); err != nil {
		t.Fatal(err)
	}
	return id
}

func (a *tended) meta(t *testing.T, id string) *pyjson.Object {
	t.Helper()
	meta, err := a.Store.Meta(id)
	if err != nil {
		t.Fatal(err)
	}
	return meta
}

func (a *tended) asks(t *testing.T, id string) {
	t.Helper()
	meta := a.meta(t, id)
	request, _ := pyjson.Whole(meta.Get("request"))
	if err := a.Store.Append(id, store.Activity, pyjson.Obj("event", "question", "request", request,
		"question", "Which?", "choices", []any{"a"}, "why", "w")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.taskWentOn(id, int(request), loop.Done, "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestATaskThatAsks(t *testing.T) {
	a := tend(t)
	first, second := a.task(t), a.task(t)
	if said := a.meta(t, first).In("task").In("hypothesis"); said.Has("extra") || said.Text("family") != "f" {
		t.Fatalf("its hypothesis: %v", said)
	}
	a.asks(t, first)
	a.asks(t, second)
	want := []string{first, second}
	slices.Sort(want)
	found, err := a.WaitingQuestions(t.Context())
	if err != nil || len(found) != 2 || found[0].Text("conversation") != want[0] || found[1].Text("conversation") != want[1] {
		t.Fatalf("waiting: %v %v", found, err)
	}

	a.w.now += 600
	before := a.meta(t, first).In("task").Text("deadline")
	previous, _ := pyjson.Whole(a.meta(t, first).Get("request"))
	meta, err := a.AnswerQuestion(first, " the first ", "203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}
	task := meta.In("task")
	request, _ := pyjson.Whole(meta.Get("request"))
	moved, _ := seconds(task.Text("deadline"))
	was, _ := seconds(before)
	if request != previous+1 || task.Get("question") != nil || moved-was != 600 || meta.Text("status") != "queued" {
		t.Fatalf("answered: %v, request %d after %d, moved by %v", task, request, previous, moved-was)
	}
	if found, _ := a.WaitingQuestions(t.Context()); len(found) != 1 || found[0].Text("conversation") != second {
		t.Fatalf("still waiting: %v", found)
	}
	if _, err := a.AnswerQuestion(first, "again", ""); !refuse.Is(err, refuse.NotPossible) {
		t.Fatalf("a second answer: %v", err)
	}

	// The other waits its 48 hours, to the second, and no more.
	asked := a.meta(t, second).In("task").In("question").Text("asked_at")
	at, _ := seconds(asked)
	a.w.now = at + questionWaitHours*3600 - 1
	if ended, err := a.ExpireQuestions(); err != nil || len(ended) != 0 {
		t.Fatalf("too soon: %v %v", ended, err)
	}
	// One stopped or answered since it was listed is left as it is.
	if _, task, err := a.expireQuestion(second, "2020-01-01T00:00:00Z", "why"); task != nil || err != nil {
		t.Fatalf("another question: %v %v", task, err)
	}
	a.w.now++
	if ended, err := a.ExpireQuestions(); err != nil || !slices.Equal(ended, []string{second}) {
		t.Fatalf("after its wait: %v %v", ended, err)
	}
	if !slices.Equal(a.ended, []string{second + " " + taskEnded}) {
		t.Fatalf("told of the ends: %v", a.ended)
	}
	if found, _ := a.WaitingQuestions(t.Context()); len(found) != 0 {
		t.Fatalf("after its end: %v", found)
	}
	// A question of a conversation that is gone is forgotten.
	a.asking("20200101-000000-000000", true)
	if found, err := a.WaitingQuestions(t.Context()); err != nil || len(found) != 0 || len(a.questions) != 0 {
		t.Fatalf("gone: %v %v %v", found, err, a.questions)
	}
}

func TestAHandoverOfAStoppedRequest(t *testing.T) {
	for status, worker := range map[string]any{loop.Done: workerClaude, loop.Stopped: nil} {
		a := tend(t)
		id := a.task(t)
		task := a.meta(t, id).In("task").Clone()
		task.Set("handover", pyjson.Obj("via", "desktop"))
		if _, err := a.Store.UpdateMeta(id, pyjson.Obj("task", task)); err != nil {
			t.Fatal(err)
		}
		request, _ := pyjson.Whole(a.meta(t, id).Get("request"))
		if _, err := a.taskWentOn(id, int(request), status, "", ""); err != nil {
			t.Fatal(err)
		}
		if got := a.meta(t, id).In("task").Get("worker"); got != worker {
			t.Errorf("after %s: worked on by %v", status, got)
		}
	}
}

func TestTheQueueAndItsWorkers(t *testing.T) {
	a := tend(t)
	a.enqueue("one", false)
	a.enqueue("one", true)
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if one, more := a.next(ctx); !more || one.id != "one" || a.isQueued("one") {
		t.Fatalf("taken: %v %v", one, more)
	}
	short, done := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer done()
	if one, more := a.next(short); more {
		t.Fatalf("a second request of a conversation at work: %v", one)
	}

	// A conversation gone is passed over without a word; one that cannot be read through is said to have failed.
	a.workOn(t.Context(), queued{"20200101-000000-000000", false})
	if a.log.Len() != 0 {
		t.Fatalf("said: %s", a.log)
	}
	id := a.task(t)
	activity := filepath.Join(a.root, "conversations", id, "activity.jsonl")
	if err := os.RemoveAll(activity); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(activity, 0o700); err != nil {
		t.Fatal(err)
	}
	a.working[id] = true
	a.workOn(t.Context(), queued{id, false})
	if got := a.meta(t, id).Text("status"); got != loop.Failed || !strings.Contains(a.log.String(), "failed on conversation "+id) {
		t.Fatalf("failed: %s %s", got, a.log)
	}
	if a.working[id] {
		t.Fatal("still at work")
	}
}

func TestRunTakesUpTheQueue(t *testing.T) {
	a := tend(t)
	meta, err := a.Create(t.Context(), Ask{Prompt: "Why?"})
	if err != nil {
		t.Fatal(err)
	}
	a.queue, a.queuedIDs = nil, map[string]bool{}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { a.Run(ctx); close(ended) }()
	defer func() {
		stop()
		<-ended
	}()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		// What the stop left queued is taken up again, and worked on to its end: here the API's failure.
		if a.meta(t, meta.Text("id")).Text("status") == loop.Failed {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("never worked on: %v", a.meta(t, meta.Text("id")))
		}
	}
}

func TestPruneSaysWhatItRemoved(t *testing.T) {
	a := tend(t)
	a.task(t)
	a.w.now += float64(a.Settings.DaysKept+2) * 86400
	a.prune()
	if !strings.Contains(a.log.String(), "removed 1 conversation(s) older than 30 days") {
		t.Fatalf("said: %s", a.log)
	}
}

func TestWhatTheStateSays(t *testing.T) {
	a := tend(t)
	said := func() *pyjson.Object {
		t.Helper()
		state, err := a.State()
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	if said().Get("pause") != nil {
		t.Fatalf("paused from the start: %v", said())
	}
	if _, err := a.SetPause(true, "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if said().In("pause").Len() == 0 {
		t.Fatalf("no pause said: %v", said())
	}
	// What the Models API said of a model is kept, and the lock let go.
	a.RefreshModels(t.Context())
	if first := said().Objects("models")[0]; first.Get("available") != true {
		t.Fatalf("a model read: %v", first)
	}
	a.RefreshModels(t.Context())
}

func TestTheQuestionsInTheirOrder(t *testing.T) {
	a := tend(t)
	var want []string
	for range 6 {
		id := a.task(t)
		a.asks(t, id)
		want = append(want, id)
	}
	slices.Sort(want)
	for range 3 {
		found, err := a.WaitingQuestions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, one := range found {
			got = append(got, one.Text("conversation"))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("waiting: %v, not %v", got, want)
		}
	}
}

func TestAConversationNotWrittenIsNotCountedQueued(t *testing.T) {
	a := tend(t)
	if err := a.queuing("one", func() error { return errors.New("the disk is full") }); err == nil || a.isQueued("one") {
		t.Fatalf("counted: %v %v", err, a.queuedIDs)
	}
}
