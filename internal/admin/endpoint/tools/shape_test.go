package tools

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
)

type asked struct {
	Given string `json:"given"`
	Said  string `json:"said"`
}

func readObject(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return read.(*pyjson.Object)
}

func gave(value any, err error) *pyjson.Object {
	if err != nil {
		return pyjson.Obj("refused", err.Error())
	}
	return pyjson.Obj("gave", value)
}

func text(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true}))
}

func date(t *testing.T, value any) pytime.Date {
	t.Helper()
	day, err := pytime.ParseDate(value.(string))
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func rowsOf(values []any) [][]any {
	rows := [][]any{}
	for _, row := range values {
		rows = append(rows, row.([]any))
	}
	return rows
}

func TestAnswersAreShapedAsPythonShapesThem(t *testing.T) {
	reference.Each(t, "shape", func(c asked) error {
		given := readObject(t, c.Given)
		var last *pytime.Date
		if said := given.Get("last"); said != nil {
			day := date(t, said)
			last = &day
		}
		offset, _ := pyjson.Whole(given.Get("offset"))
		limit, _ := pyjson.Whole(given.Get("limit"))
		longest, _ := pyjson.Whole(given.Get("longest"))
		columns := []string{}
		for _, one := range given.List("columns") {
			columns = append(columns, one.(string))
		}
		page, pageErr := pageOf(given.List("items"), offset, limit)
		first, end, periodErr := periodOf(date(t, given.Get("first")), last, int(longest))
		got := pyjson.Obj("compacted", compacted(given.Get("value")), "page", gave(page, pageErr),
			"csv", csvText(columns, rowsOf(given.List("rows"))), "period", gave([]any{first.String(), end.String()}, periodErr))
		if got, want := text(got), text(readObject(t, c.Said)); got != want {
			return reference.Different(c.Given, got, want)
		}
		return nil
	})
}

// line is Claude's place in the backtests' line, made up.
type line struct {
	Backtests
	waiting int
	ids     []string
	closed  []string
}

func (l line) WaitingOf(string) int          { return l.waiting }
func (l line) IDs(backtests.Filter) []string { return l.ids }
func (l line) Live(*float64) (settings.Settings, error) {
	return settings.Settings{ClosedDates: l.closed}, nil
}

func TestTheRoomForARunIsPythons(t *testing.T) {
	reference.Each(t, "guards", func(c asked) error {
		given := readObject(t, c.Given)
		whole := func(key string) int {
			n, _ := pyjson.Whole(given.Get(key))
			return int(n)
		}
		listed := func(key string) (found []string) {
			for _, one := range given.List(key) {
				found = append(found, one.(string))
			}
			return found
		}
		now, _ := pyjson.Real(given.Get("now"))
		free, known := pyjson.Real(given.Get("free"))
		r := &Research{
			Backtests: line{waiting: whole("waiting"), ids: listed("ids"), closed: listed("closed")},
			Limits:    endpoint.Limits{WaitingRuns: whole("most_waiting"), RunsPerDay: whole("a_day"), DaySimulations: whole("most_days"), FreeDisk: whole("disk_kept")},
			Now:       func() time.Time { return time.Unix(int64(now), 0) },
			FreeDisk:  func() (float64, bool) { return free, known },
		}
		days, err := r.tradingDays(date(t, given.Get("first")), date(t, given.Get("last")))
		if err != nil {
			return err
		}
		room := gave(nil, r.checkRoom(int64(whole("cost"))))
		got := pyjson.Obj("days", days, "cost", costOf(given.In("body"), days), "room", room)
		if got, want := text(got), text(readObject(t, c.Said)); got != want {
			return reference.Different(c.Given, got, want)
		}
		return nil
	})
}

func research(t *testing.T) *Research {
	t.Helper()
	folder := t.TempDir()
	rules := pine.NewRules(pine.NewScripts(folder))
	return &Research{
		Journal: experiments.Open(filepath.Join(folder, "journal.jsonl"), filepath.Join(folder, "lockbox.json"), time.Now),
		Rules:   &rulehistory.Store{Rules: rules, History: rulehistory.New(folder, slog.New(slog.DiscardHandler))},
	}
}

// The lock box's days are looked at only as a candidate's final check.
func TestTheLockBoxIsKeptOff(t *testing.T) {
	r := research(t)
	day := func(text string) pytime.Date { return date(t, text) }
	first, last := day("2026-10-19"), day("2026-10-23")
	if box, err := r.lockBoxOf(first, last, false); box != nil || err != nil || refuseLockBox(r.Journal, first, last) != nil {
		t.Fatal("no lock box, and refused", box, err)
	}
	journal := r.Journal.(*experiments.Journal)
	for _, c := range []struct {
		to           *pytime.Date
		looked, days string
		final        string
	}{
		{&last, "(from 2026-10-19 to 2026-10-23)", "The days from 2026-10-19 to 2026-10-23 are the lock box",
			`{"final":true,"from":"2026-10-19","to":"2026-10-23"}`},
		{nil, "(from 2026-10-19)", "The days from 2026-10-19 on are the lock box", `{"final":true,"from":"2026-10-19","to":null}`},
	} {
		journal.ClearLockBox()
		if _, err := journal.SetLockBox(first, c.to, nil, false); err != nil {
			t.Fatal(err)
		}
		if _, err := r.lockBoxOf(day("2026-10-12"), first, false); err == nil || !strings.Contains(err.Error(), c.looked) {
			t.Error(err)
		}
		if err := refuseLockBox(r.Journal, last, last); err == nil || !strings.HasPrefix(err.Error(), c.days) {
			t.Error(err)
		}
		box, err := r.lockBoxOf(first, last, true)
		if err != nil || text(box) != c.final {
			t.Error(text(box), err)
		}
		if box, err := r.lockBoxOf(day("2026-10-12"), day("2026-10-16"), false); box != nil || err != nil {
			t.Error("before it", box, err)
		}
	}
}

func TestWhatARunMayReplay(t *testing.T) {
	r := research(t)
	for body, refused := range map[string]string{
		`{}`:                                        "Claude's runs replay",
		`{"source": {"kind": "ta_signals"}}`:        "Claude's runs replay",
		`{"source": {"kind": "pine"}}`:              "",
		`{"source": {"kind": "journal"}}`:           "",
		`{"source": {"kind": "pine"}, "paper": {}}`: "Paper runs are the admin's own",
		`{"source": {"kind": "pine", "from_rule": {"id": "none"}}}`: "No rule",
	} {
		err := r.checkSource(readObject(t, body))
		if (err == nil) != (refused == "") || err != nil && !strings.Contains(err.Error(), refused) {
			t.Error(body, err)
		}
	}
}

func TestAConcludedExperimentTakesNoRun(t *testing.T) {
	r := research(t)
	if _, err := r.openExperiment("nothing"); err == nil {
		t.Error("an experiment that is not there")
	}
}

func TestARequestNamesItsPeriod(t *testing.T) {
	for body, held := range map[string]bool{
		`{"from": "2026-10-13", "to": "2026-10-16"}`: true, `{"from": "2026-10-13"}`: false, `{"to": "2026-10-16"}`: false,
		`{"from": "monday", "to": "2026-10-16"}`: false, `{"from": 1, "to": "2026-10-16"}`: false, `{"from": "2026-10-13", "to": null}`: false,
	} {
		if _, _, err := periodOfBody(readObject(t, body)); (err == nil) != held {
			t.Error(body, err)
		}
	}
}
