package conversations

import (
	"context"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

func TestWhyATaskAsksNoNextRequest(t *testing.T) {
	a := tend(t)
	id := a.task(t) // $2, one backtest, three hours
	began := a.w.now
	for name, c := range map[string]struct {
		status   string
		spent    float64
		later    float64
		requests int
		paused   bool
		want     string
	}{
		"it goes on":                       {status: loop.Done, spent: 1.89, later: 3*3600 - 1, requests: 29},
		"the operator stopped it":          {status: loop.Stopped, want: "stopped by the operator"},
		"the model would not":              {status: loop.Declined, want: "the model declined to go on"},
		"too little is left for a request": {status: loop.Done, spent: 1.9, want: "its budget of $2.00 is spent"},
		"its hours are over":               {status: loop.Done, later: 3 * 3600, want: "its 3 hours are over"},
		"the most requests a task makes":   {status: loop.Done, requests: 30, want: "it made 30 requests, the most a task makes"},
		"the agent was paused between two": {status: loop.Done, paused: true}, // its next request waits for the resume
	} {
		a.w.now = began
		if _, err := a.Store.SetPause(c.paused, "me", a.w.now); err != nil {
			t.Fatal(err)
		}
		task := a.meta(t, id).In("task").Clone().Set("spent_usd", c.spent).Set("requests", c.requests)
		a.w.now += c.later
		why, err := a.taskEnds(task, c.status, a.stamp())
		if err != nil || (why == "") != (c.want == "") || !strings.HasPrefix(why, c.want) {
			t.Errorf("%s: %q, %v", name, why, err)
		}
	}
}

func TestARequestThatFailedOfATaskWaitsForItsRetry(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", loop.Failed)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.taskWentOn(id, 0, loop.Failed, "", ""); err != nil {
		t.Fatal(err)
	}
	// Nor does a start ask it anything.
	if err := a.recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if task := a.meta(t, id).In("task"); task.Get("state") != taskWorking || len(a.queue) != 0 {
		t.Error("it is", task.Get("state"), "and", len(a.queue), "requests wait")
	}
}

func TestAStartQueuesOnceWhatWasQueuedAsItRead(t *testing.T) {
	a := tend(t)
	meta, err := a.CreateTask(t.Context(), Task{Goal: "Find one.", By: "me",
		Budget: pyjson.Obj("usd", 2.0, "backtests", 1, "hours", 3.0)})
	if err != nil {
		t.Fatal(err)
	}
	// Made while the start was reading the conversations: its request is counted as queued already.
	if err := a.recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(a.queue) != 1 || a.queue[0].id != meta.Text("id") || a.queue[0].resumed {
		t.Error("its request waits", len(a.queue), "times:", a.queue)
	}
}

func TestAStopIsThatOfTheRequestThatWaits(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	// A request ends as the next one of the task is queued, and Stop comes: the worker that finishes must leave it.
	a.enqueue(id, false)
	a.stopping[id] = true
	a.workOnNothing(id)
	if !a.stopping[id] {
		t.Error("the stop asked for the request that waits was forgotten")
	}
	a.queue, a.queuedIDs = nil, map[string]bool{}
	a.workOnNothing(id)
	if a.stopping[id] {
		t.Error("a stop outlives the requests it was asked for")
	}
}

// workOnNothing is a worker that takes up a request of a conversation that is gone, then lets go of it.
func (a *tended) workOnNothing(id string) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.workOn(ctx, queued{id: id})
}

func TestStoppingATaskStopsTheRequestUnderWay(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", "running")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StopTask(id, "me"); err != nil {
		t.Fatal(err)
	}
	if !a.stopping[id] {
		t.Error("the request under way goes on")
	}
}

// sessions is a toolbox that writes down how each request opened its tools.
type sessions struct {
	fakeTools
	readOnly *[]bool
}

func (s sessions) Session(ctx context.Context, conversation string, task, readOnly bool) (loop.Session, error) {
	*s.readOnly = append(*s.readOnly, readOnly)
	return s.fakeTools.Session(ctx, conversation, task, readOnly)
}

func TestWhatIsAskedByItselfHasItsOwnLimitsForItsFirstRequestAlone(t *testing.T) {
	for name, c := range map[string]struct {
		job      *pyjson.Object
		readOnly bool
		dollars  float64 // 0 for the agent's own
	}{
		"a review that only reads":        {job: pyjson.Obj("max_usd", 0.25, "read_only", true), readOnly: true, dollars: 0.25},
		"never more than the agent's own": {job: pyjson.Obj("max_usd", 900.0)},
	} {
		a := tend(t)
		var opened []bool
		a.Tools = sessions{fakeTools{a.w}, &opened}
		meta, err := a.Create(t.Context(), Ask{Prompt: "Look.", By: "skeptic", Job: c.job})
		if err != nil {
			t.Fatal(err)
		}
		id := meta.Text("id")
		a.queue, a.queuedIDs = nil, map[string]bool{}
		if err := a.work(t.Context(), id, false); err != nil {
			t.Fatal(err)
		}
		// A question asked of it afterwards has the agent's limits, and may act.
		if _, err := a.Store.UpdateMeta(id, pyjson.Obj("request", 1)); err != nil {
			t.Fatal(err)
		}
		if err := a.work(t.Context(), id, false); err != nil {
			t.Fatal(err)
		}
		if len(opened) != 2 || opened[0] != c.readOnly || opened[1] {
			t.Errorf("%s: its tools opened read-only: %v", name, opened)
		}
		own := "$" + pynum.Fixed(a.Settings.Dollars, 2)
		first := own
		if c.dollars > 0 {
			first = "$" + pynum.Fixed(c.dollars, 2)
		}
		lines, err := a.Store.Read(id, store.Messages)
		if err != nil {
			t.Fatal(err)
		}
		said := map[int64]string{}
		for _, line := range lines {
			if line.Get("role") == "system" {
				request, _ := pyjson.Whole(line.Get("request"))
				said[request] += string(pyjson.MustMarshal(line, pyjson.Style{Unicode: true}))
			}
		}
		if !strings.Contains(said[0], first) || !strings.Contains(said[1], own) {
			t.Errorf("%s: told %s then %s", name, said[0], said[1])
		}
	}
}

func TestAMonthSpentToItsLastCentStartsNothing(t *testing.T) {
	a := tend(t)
	spend := func(usd float64) error {
		if err := a.Store.AddSpend(pyjson.Obj("at", a.stamp(), "usd", usd)); err != nil {
			t.Fatal(err)
		}
		return a.checkRoom()
	}
	if err := spend(a.Settings.MonthsDollars - 0.01); err != nil {
		t.Fatal("with a cent left:", err)
	}
	if err := spend(0.01); err == nil || !strings.HasPrefix(err.Error(), "This month's budget of $") {
		t.Error("with nothing left:", err)
	}
}

func TestWhatAConversationHoldsCountsAmongTheFive(t *testing.T) {
	a := tend(t)
	held := []*pyjson.Object{pyjson.Obj("kind", "run", "id", "r0"), pyjson.Obj("kind", "run", "id", "r9"),
		pyjson.Obj("kind", "rule", "id", "k1"), pyjson.Obj("kind", "day", "id", "2026-12-01")}
	two := []*pyjson.Object{pyjson.Obj("kind", "position", "id", "p1"), pyjson.Obj("kind", "position", "id", "p2")}
	if _, err := a.attached(t.Context(), two, held); !refuse.Is(err, refuse.Invalid) ||
		!strings.Contains(err.Error(), "5 things attached at most") {
		t.Error("six:", err)
	}
	if found, err := a.attached(t.Context(), two[:1], held); err != nil || len(found) != 1 {
		t.Error("five:", found, err)
	}
}

func TestNothingIsAttachedTwiceAndAScriptsVersionsAreEachTheirOwn(t *testing.T) {
	a := tend(t)
	day := func(id, at string) *pyjson.Object { return pyjson.Obj("kind", "incident", "id", id, "at", at) }
	if identity(day("trader", "09:00")) == identity(day("trader", "10:00")) {
		t.Error("an incident's moments are one")
	}
	if identity(pyjson.Obj("kind", "script", "id", "s1", "day", "1")) == identity(pyjson.Obj("kind", "script", "id", "s1", "day", "2")) {
		t.Error("a run's days are one")
	}
	position := pyjson.Obj("kind", "position", "id", "p1")
	for name, c := range map[string][2][]*pyjson.Object{
		"held already":       {{position}, {pyjson.Obj("kind", "position", "id", "p1", "label", "p")}},
		"twice in a message": {{position, position.Clone()}, nil},
	} {
		if _, err := a.attached(t.Context(), c[0], c[1]); !refuse.Is(err, refuse.Invalid) ||
			!strings.Contains(err.Error(), "is attached already") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAModelIsSentNeitherWhatItCannotRead(t *testing.T) {
	a := tend(t)
	a.models = map[string]*pyjson.Object{"claude-sonnet-5-5": pyjson.Obj("images", false, "pdfs", false)}
	for kind, said := range map[string]string{"image": "does not read images", "pdf": "does not read PDFs", "text": ""} {
		err := a.checkReadable("claude-sonnet-5-5", []*pyjson.Object{pyjson.Obj("kind", "file", "type", kind)})
		if said == "" && err != nil || said != "" && (err == nil || !strings.Contains(err.Error(), said)) {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestAModelOrAnEffortTheKeyCannotUseStartsNothing(t *testing.T) {
	a := tend(t)
	a.models = map[string]*pyjson.Object{"claude-sonnet-5-5": pyjson.Obj("efforts", []any{"low"}),
		"claude-opus-5-5": pyjson.Obj("available", false)}
	for said, asked := range map[string][2]string{
		"cannot be used with this Claude API key": {"claude-opus-5-5", "low"},
		"takes the effort low":                    {"claude-sonnet-5-5", "high"},
		"The model is one of":                     {"gpt", "low"},
	} {
		if _, _, err := a.choice(asked[0], asked[1], &pyjson.Object{}); err == nil || !strings.Contains(err.Error(), said) {
			t.Errorf("%v: %v", asked, err)
		}
	}
}

func TestATasksBudgetIsBoundedByTheSettings(t *testing.T) {
	a := tend(t)
	a.Settings.TaskDollars, a.Settings.TaskBacktests, a.Settings.TaskHours = 5, 10, 4
	for said, budget := range map[string]*pyjson.Object{
		"dollars":   pyjson.Obj("usd", 5.01, "backtests", 10, "hours", 4.0),
		"backtests": pyjson.Obj("usd", 5.0, "backtests", 11, "hours", 4.0),
		"hours":     pyjson.Obj("usd", 5.0, "backtests", 10, "hours", 4.1),
	} {
		if _, err := a.CreateTask(t.Context(), Task{Goal: "Find one.", Budget: budget}); !refuse.Is(err, refuse.Invalid) {
			t.Errorf("%s past the settings': %v", said, err)
		}
	}
}

func TestATitleSaysALinksWordsAlone(t *testing.T) {
	if got := titleOf("Why did [run 4](/backtests/4) lose?\nMore."); got != "Why did run 4 lose?" {
		t.Error(got)
	}
}
