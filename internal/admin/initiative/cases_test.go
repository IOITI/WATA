package initiative

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const paris = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 9, "trading_end_hour": 21}}]}}`

// made is what starts itself over a made-up agent, in Paris's hours, on a clock of the test's.
func made(t *testing.T, at *time.Time) (Jobs, *madeAgent) {
	t.Helper()
	folder := t.TempDir()
	config := filepath.Join(folder, "config.json")
	if err := os.WriteFile(config, []byte(paris), 0o600); err != nil {
		t.Fatal(err)
	}
	asked := &madeAgent{ready: true, conversations: map[string]*pyjson.Object{}}
	return Jobs{Agent: asked, Config: config, Folder: folder, Now: func() time.Time { return *at }}, asked
}

func TestAnAlertIsTriagedOnceAnHourAndADayHasItsMost(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) // a Tuesday
	jobs, asked := made(t, &at)
	jobs.Settings.Triage.On, jobs.Settings.PerDay = true, 2
	busy, seen := false, []int{}
	triage := &Triage{Jobs: jobs, Log: slog.New(slog.DiscardHandler), Busy: func() bool { return busy },
		Prompt: func(_ string, _ *pyjson.Object, again int) string { seen = append(seen, again); return "look" }}
	down := func(id string) *pyjson.Object {
		return pyjson.Obj("type", "service_status", "id", id, "status", "down")
	}
	// look gives whether the event started a triage, the one before being over.
	look := func(event *pyjson.Object, want bool, what string) {
		t.Helper()
		for _, conversation := range asked.conversations {
			conversation.Set("status", "idle")
		}
		got, err := triage.Look(t.Context(), event)
		if err != nil || (got != "") != want {
			t.Errorf("%s: %q, %v", what, got, err)
		}
	}
	busy = true
	look(down("trader"), false, "while a deploy applies")
	busy = false
	at = at.Add(quietAfter - time.Second)
	look(down("trader"), false, "just after it")
	at = at.Add(time.Second)
	look(down("trader"), true, "once it has been quiet")
	at = at.Add(onceEvery - time.Second)
	look(down("trader"), false, "again within the hour")
	look(down("trader"), false, "and once more")
	at = at.Add(time.Second)
	look(down("trader"), true, "an hour after")
	look(down("scheduler"), false, "a third of a day of two")
	if len(seen) != 2 || seen[0] != 0 || seen[1] != 2 {
		t.Error("told it came again", seen, "times")
	}
	at = at.Add(24 * time.Hour)
	look(down("scheduler"), true, "the next day")
}

func TestABriefingIsWrittenFromItsMinutesBeforeUntilAnHourAfter(t *testing.T) {
	config, err := pyjson.UnmarshalString(paris)
	if err != nil {
		t.Fatal(err)
	}
	// The start is 09:00 in Paris, 08:00 UTC in December.
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		from time.Duration
		want bool
	}{{-31 * time.Minute, false}, {-30*time.Minute - time.Second, false}, {-30 * time.Minute, true}, {time.Hour - time.Second, true}, {time.Hour, false}} {
		if _, _, got, err := window(config.(*pyjson.Object), start.Add(c.from), 30); err != nil || got != c.want {
			t.Errorf("%v from the start: %v, %v", c.from, got, err)
		}
	}
}

// The journal's own review holds another back, whatever this admin's files remember.
func TestAReviewedConclusionIsNotAskedAgain(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) // a Saturday
	jobs, asked := made(t, &at)
	jobs.Settings.Skeptic.On = true
	journal := experiments.Open(filepath.Join(jobs.Folder, "journal.jsonl"), filepath.Join(jobs.Folder, "lockbox.json"), jobs.Now)
	opened, err := journal.New(experiments.Opening{Title: "A stop", Hypothesis: "Tighter is better", Family: "stops"})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Text("experiment")
	if _, err := journal.Conclude(id, "kept", "It held.", "r1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.RecordReview(id, "c0", nil, nil); err != nil {
		t.Fatal(err)
	}
	skeptic := NewSkeptic(jobs, journal, func(*pyjson.Object) string { return "review" }, slog.New(slog.DiscardHandler))

	if got, err := skeptic.CatchUp(t.Context()); err != nil || got != "" || len(asked.asked) != 0 {
		t.Error(got, err, asked.asked)
	}
}

func TestADebriefIsNotToldWhileTellingItIsOff(t *testing.T) {
	at := time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC)
	jobs, asked := made(t, &at)
	jobs.Settings.Debrief.On = true
	jobs.Teller = teller.New(filepath.Join(jobs.Folder, "told"), nil, jobs.Now, func(s string) string { return s },
		slog.New(slog.DiscardHandler))
	debrief := NewDebrief(jobs, "debrief", func(context.Context, pytime.Date) (bool, error) { return false, nil },
		slog.New(slog.DiscardHandler))

	entry, err := debrief.CatchUp(t.Context())

	if err != nil || len(asked.asked) != 1 || entry.Get("said") != true || len(jobs.Teller.Notes()) != 0 {
		t.Error(entry, err, jobs.Teller.Notes())
	}
}

// The TA engine and the feed matter while a rule is live; a triage is told while telling is on, and none is made while
// triage is off.
func TestWhatATriageNeedsSwitchedOnOrLive(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	down := pyjson.Obj("type", "service_status", "id", "ta_engine", "status", "down")
	for _, c := range []struct {
		on, live, want bool
	}{{true, false, false}, {false, true, false}, {true, true, true}} {
		jobs, _ := made(t, &at)
		jobs.Settings.Triage.On, jobs.Settings.PerDay = c.on, 2
		jobs.Teller = teller.New(filepath.Join(jobs.Folder, "told"), nil, jobs.Now, func(s string) string { return s },
			slog.New(slog.DiscardHandler))
		triage := &Triage{Jobs: jobs, Log: slog.New(slog.DiscardHandler), LiveRules: func() (bool, error) { return c.live, nil },
			Prompt: func(string, *pyjson.Object, int) string { return "look" }}
		got, err := triage.Look(t.Context(), down)
		if err != nil || (got != "") != c.want || len(jobs.Teller.Notes()) != 0 {
			t.Errorf("%+v: %q, %v, told %v", c, got, err, jobs.Teller.Notes())
		}
	}
}

// A dossier costs a request: asked once for what a rule runs, and none while they are off.
func TestADossierIsAskedOnceAndOnlyWhileOn(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) // a Saturday
	jobs, asked := made(t, &at)
	rule := pine.Rule{Kept: pyjson.Obj("id", "r1", "name", "Cross", "mode", "shadow")}
	dossiers := NewDossiers(jobs, "judge", func() ([]pine.Rule, error) { return []pine.Rule{rule}, nil },
		func(context.Context, *pine.Rule) ([]string, error) { return nil, nil }, slog.New(slog.DiscardHandler))
	for _, on := range []bool{false, true, true} {
		dossiers.Settings.Dossier = on
		if _, err := dossiers.CatchUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1}[on]; len(asked.asked) != want {
			t.Errorf("on %v: %d asked", on, len(asked.asked))
		}
	}
}

// A portfolio kept is reviewed as one, and the verdict set on it is the review's.
func TestAPortfolioKeptIsReviewedAsOne(t *testing.T) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) // a Saturday
	jobs, asked := made(t, &at)
	jobs.Settings.Skeptic.On = true
	journal := experiments.Open(filepath.Join(jobs.Folder, "journal.jsonl"), filepath.Join(jobs.Folder, "lockbox.json"), jobs.Now)
	opened, err := journal.New(experiments.Opening{Title: "Together", Hypothesis: "They lose on different days", Family: "together"})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Text("experiment")
	if _, err := journal.Conclude(id, "kept", "It held.", "p0123abcd", nil); err != nil {
		t.Fatal(err)
	}
	skeptic := NewSkeptic(jobs, journal, func(*pyjson.Object) string { return "review" }, slog.New(slog.DiscardHandler))
	conversation, err := skeptic.CatchUp(t.Context())
	if err != nil || conversation == "" {
		t.Fatal(conversation, err)
	}
	if subject := asked.asked[0].(*pyjson.Object).In("subject"); subject.Get("kind") != "portfolio" || subject.Get("id") != "p0123abcd" {
		t.Errorf("%v", subject)
	}
	set := `{"portfolio:p0123abcd": {"conversation": "` + conversation + `", "tone": "negative", "line": "Two sessions."}}`
	if err := os.WriteFile(filepath.Join(jobs.Folder, "verdicts.json"), []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	asked.conversations[conversation] = pyjson.Obj("status", "done")
	if _, err := skeptic.Settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if found, err := journal.Get(id); err != nil || found.Review.Get("tone") != "negative" {
		t.Errorf("%v, %v", found.Review, err)
	}
}
