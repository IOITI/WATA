package conversations

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not: a request that waits its turn was made, and paid for, whatever the operator's
// pause and the month's budget said once it had been asked.

// taken is what a worker takes up within a moment, "" when it takes nothing.
func (a *tended) taken(t *testing.T) string {
	t.Helper()
	short, done := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer done()
	one, _ := a.next(short)
	return one.id
}

func (a *tended) pauses(t *testing.T, paused bool) {
	t.Helper()
	if _, err := a.SetPause(paused, "me"); err != nil {
		t.Fatal(err)
	}
}

// waits is a conversation whose first request waits its turn.
func (a *tended) waits(t *testing.T) string {
	t.Helper()
	meta, err := a.Create(t.Context(), Ask{Prompt: "Why?"})
	if err != nil {
		t.Fatal(err)
	}
	return meta.Text("id")
}

// spends is the month's budget spent to its last cent.
func (a *tended) spends(t *testing.T) {
	t.Helper()
	if err := a.Store.AddSpend(pyjson.Obj("at", a.stamp(), "usd", a.Settings.MonthsDollars)); err != nil {
		t.Fatal(err)
	}
}

func TestThePauseHoldsWhatWaitsUntilTheResume(t *testing.T) {
	a := tend(t)
	id := a.waits(t)
	a.pauses(t, true)
	if one := a.taken(t); one != "" {
		t.Fatal("taken up while the agent is paused:", one)
	}
	if status := a.meta(t, id).Text("status"); status != "queued" || a.UnderWay() != 0 {
		t.Errorf("held, it is %s, and %d requests put a restart off", status, a.UnderWay())
	}
	// A restart meanwhile holds it as well.
	again := tend(t)
	again.Store = a.Store
	if err := again.recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if one := again.taken(t); one != "" || len(again.queue) != 1 {
		t.Errorf("after a restart, %q is taken up and %d wait", one, len(again.queue))
	}
	a.pauses(t, false)
	if one := a.taken(t); one != id || a.UnderWay() != 1 {
		t.Errorf("resumed, %q is taken up, and %d are under way", one, a.UnderWay())
	}
}

// A worker that waits hears the resume, and a stop, without waiting for anything else to happen.
func TestAWorkerThatThePauseHoldsIsWoken(t *testing.T) {
	for what, wakes := range map[string]func(a *tended, id string) error{
		"the resume": func(a *tended, _ string) error { _, err := a.SetPause(false, "me"); return err },
		"a stop":     func(a *tended, id string) error { _, err := a.Stop(id); return err },
	} {
		synctest.Test(t, func(t *testing.T) {
			a := tend(t)
			id := a.waits(t)
			a.pauses(t, true)
			ctx, done := context.WithCancel(t.Context())
			defer done()
			var took string
			go func() {
				one, _ := a.next(ctx)
				took = one.id
			}()
			synctest.Wait()
			if took != "" {
				t.Fatal("taken up while the agent is paused")
			}
			if err := wakes(a, id); err != nil {
				t.Fatal(err)
			}
			if synctest.Wait(); took != id {
				t.Errorf("%s does not wake the worker", what)
			}
		})
	}
}

func TestAPauseThatCannotBeReadHoldsWhatWaits(t *testing.T) {
	a := tend(t)
	a.waits(t)
	a.pauses(t, true)
	if err := os.WriteFile(filepath.Join(a.root, "pause.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if one := a.taken(t); one != "" || !strings.Contains(a.log.String(), "pause could not be read") {
		t.Errorf("%q is taken up: %s", one, a.log)
	}
}

func TestWhatThePauseHoldsIsStoppedAtOnce(t *testing.T) {
	a := tend(t)
	id := a.waits(t)
	a.pauses(t, true)
	if _, err := a.Stop(id); err != nil {
		t.Fatal(err)
	}
	if one := a.taken(t); one != id {
		t.Fatal("the stop waits for the resume")
	}
	a.workOn(t.Context(), queued{id: id})
	if meta := a.meta(t, id); meta.Get("status") != "idle" || meta.Get("outcome") != loop.Stopped || len(a.w.bodies) != 0 {
		t.Errorf("stopped, it is %s (%v), the API asked %d times", meta.Get("status"), meta.Get("outcome"), len(a.w.bodies))
	}
}

// A pause ended the task of the request under way, for good.
func TestAPauseHoldsAResearchTaskAndItsHours(t *testing.T) {
	a := tend(t)
	id := a.task(t) // three hours
	began := a.meta(t, id).In("task").Text("deadline")
	a.pauses(t, true)
	a.w.now += 600 // its request under way ends ten minutes after the pause
	if _, err := a.taskWentOn(id, 0, loop.Done, "", ""); err != nil {
		t.Fatal(err)
	}
	meta := a.meta(t, id)
	if meta.In("task").Get("state") != taskWorking || meta.Get("status") != "queued" || a.taken(t) != "" {
		t.Fatalf("while the agent is paused, its next request: %v", meta)
	}
	a.w.now += 5 * 3600
	a.pauses(t, false)
	meta = a.meta(t, id)
	deadline := meta.In("task").Text("deadline")
	before, _ := seconds(began)
	after, _ := seconds(deadline)
	if after-before != 5*3600 {
		t.Errorf("held for five hours, its deadline went from %s to %s", began, deadline)
	}
	if one := a.taken(t); one != id {
		t.Errorf("resumed, %q is taken up", one)
	}
	opening, err := a.opening(meta, 1, a.Settings)
	if err != nil || !strings.Contains(opening.Prompt, began) || !strings.HasSuffix(opening.Prompt, "until "+deadline+" (UTC).") {
		t.Errorf("its request is told: %s (%v)", opening.Prompt, err)
	}
	// Another one, asked and never held, is told its deadline once.
	other := a.task(t)
	if opening, err = a.opening(a.meta(t, other), 0, a.Settings); err != nil || strings.Contains(opening.Prompt, "paused") {
		t.Errorf("never held, it is told: %s (%v)", opening.Prompt, err)
	}
}

func TestClaudeTakesAtOnceATaskThatThePauseHolds(t *testing.T) {
	a := tend(t)
	id, cut := a.task(t), a.task(t)
	a.pauses(t, true)
	if _, err := a.taskWentOn(id, 0, loop.Done, "", ""); err != nil {
		t.Fatal(err)
	}
	said, err := a.ClaudeTake(id, "desktop")
	if err != nil || said.Get("now") != true {
		t.Fatal("taken:", said, err)
	}
	meta := a.meta(t, id)
	if workerOf(meta.In("task")) != workerClaude || meta.Get("status") != "idle" || len(a.queue) != 0 || a.isQueued(id) {
		t.Errorf("%v, and %d requests wait", meta, len(a.queue))
	}
	conversation, err := a.Conversation(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if last := conversation.Objects("requests")[1]; last.Get("status") != loop.Stopped || last.Get("detail") != "Claude took the task before it started" {
		t.Errorf("its request is %v", last)
	}
	// One that a restart cut has begun: it ends first, as before.
	if _, err := a.taskWentOn(cut, 0, loop.Done, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Append(cut, store.Messages, pyjson.Obj("request", 1, "role", "user", "content", "x")); err != nil {
		t.Fatal(err)
	}
	if said, err := a.ClaudeTake(cut, "desktop"); err != nil || said.Get("now") != false || !a.isQueued(cut) {
		t.Errorf("begun, it is taken: %v %v", said, err)
	}
}

func TestNothingThatWaitsStartsOnceTheMonthIsSpent(t *testing.T) {
	a := tend(t)
	id := a.waits(t)
	a.spends(t)
	one, _ := a.next(t.Context())
	a.workOn(t.Context(), one)
	meta := a.meta(t, id)
	if why := meta.Text("error"); meta.Get("status") != loop.Failed || !strings.HasPrefix(why, "This month's budget of $") || len(a.w.bodies) != 0 {
		t.Fatalf("with nothing left, it is %s (%s), the API asked %d times", meta.Get("status"), why, len(a.w.bodies))
	}
	// Once there is room again, it is taken up from its page.
	if _, err := a.Retry(id); err == nil {
		t.Error("taken up again with nothing left")
	}
	a.Settings.MonthsDollars *= 2
	if _, err := a.Retry(id); err != nil {
		t.Fatal(err)
	}
	one, _ = a.next(t.Context())
	a.workOn(t.Context(), one)
	if len(a.w.bodies) == 0 {
		t.Error("taken up again, it asks nothing of the API")
	}
}

func TestAResearchTaskWhoseTurnComesOnceTheMonthIsSpentEnds(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	if _, err := a.taskWentOn(id, 0, loop.Done, "", ""); err != nil {
		t.Fatal(err)
	}
	a.spends(t)
	one, _ := a.next(t.Context())
	a.workOn(t.Context(), one)
	task := a.meta(t, id).In("task")
	if task.Get("state") != taskEnded || !strings.HasPrefix(task.Text("ended_because"), "This month's budget of $") || len(a.w.bodies) != 0 {
		t.Errorf("it is %v, the API asked %d times", task, len(a.w.bodies))
	}
	if len(a.ended) != 1 {
		t.Errorf("its end is told %d times", len(a.ended))
	}
}
