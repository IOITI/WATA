package marketdays_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The made-up index is quoted from 19 October 2026; 2 to 6 November is a week New York is five hours behind UTC.
const newYorkWindows = `{"trade": {"rules": [
	{"rule_type": "allowed_indices", "rule_config": {"indice_ids": {"us100": "1909050"}}},
	{"rule_type": "market_hours", "rule_config": {"timezone": "America/New_York", "trading_start_hour": 2, "trading_end_hour": 16}}],
	"config": {"general": {"timezone": "Europe/Paris"}, "capital_feed": {"enabled": true}}}}`

func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// kept is a service whose sessions are all computed, and the folder of its backtests.
func kept(t *testing.T, clock *time.Time, with func(*marketdays.Options)) (*marketdays.Service, string) {
	t.Helper()
	folder := t.TempDir()
	config := filepath.Join(folder, "config.json")
	if err := os.WriteFile(config, []byte(newYorkWindows), 0o600); err != nil {
		t.Fatal(err)
	}
	quoted := []any{at(t, "2026-10-19T00:00:00Z").Unix(), at(t, "2026-11-20T00:00:00Z").Unix()}
	options := marketdays.Options{
		Backtests: filepath.Join(folder, "backtests"), ConfigPath: config, Reader: prices{pyjson.Obj("US100", quoted)},
		Clock: func() time.Time { return *clock }, News: market.News(), Days: market.Days(),
		Log: slog.New(slog.DiscardHandler), Redact: func(text string) string { return text },
	}
	if with != nil {
		with(&options)
	}
	service := marketdays.New(options)
	for {
		left, err := service.CatchUp(t.Context(), 1000)
		if err != nil {
			t.Fatal(err)
		}
		if left == 0 {
			return service, options.Backtests
		}
	}
}

func TestTheSessionOfNow(t *testing.T) {
	for _, c := range []struct{ now, session, current, states, minutes string }{
		// Thursday 5 November: before the trading hours, at their first second, ten minutes in.
		{"2026-11-05T06:30:00Z", "not_started", "None", "not_started not_started not_started", "None None None"},
		{"2026-11-05T07:00:00Z", "under_way", "day", "under_way under_way not_started", "0 0 None"},
		{"2026-11-05T07:10:00Z", "under_way", "day", "under_way under_way not_started", "10 10 None"},
		// Of the windows under way, the one that began last.
		{"2026-11-05T15:30:00Z", "under_way", "us", "under_way over under_way", "510 None 60"},
		// Over at the very moment they end: of those that ended last, the one that began last.
		{"2026-11-05T21:00:00Z", "over", "us", "over over over", "None None None"},
		{"2026-11-07T16:00:00Z", "none", "None", "", ""},
	} {
		clock := at(t, c.now)
		service, _ := kept(t, &clock, nil)
		found, err := service.Today(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		states, minutes := "", ""
		for i, window := range listedIn(found, "windows") {
			if i > 0 {
				states, minutes = states+" ", minutes+" "
			}
			states += window.Text("state")
			if window.Get("minutes_in") == nil {
				minutes += "None"
			} else {
				minutes += fmt.Sprint(into(window))
			}
			if i == 0 && into(window) < 30 && window.Get("state") == "under_way" && window.Get("early") != nil {
				t.Errorf("%s: a look before the first cut", c.now)
			}
		}
		current := "None"
		if found.Get("current") != nil {
			current = found.Text("current")
		}
		got := []string{found.Text("session"), current, states, minutes}
		if want := []string{c.session, c.current, c.states, c.minutes}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %q, want %q", c.now, got, want)
		}
	}
}

func into(window *pyjson.Object) int64 {
	minutes, _ := pyjson.Whole(window.Get("minutes_in"))
	return minutes
}

func listedIn(found *pyjson.Object, key string) []*pyjson.Object {
	if typed, is := found.Get(key).([]*pyjson.Object); is {
		return typed
	}
	return found.Objects(key)
}

func TestTheSecondSessionKeptHasOneBeforeIt(t *testing.T) {
	clock := at(t, "2026-11-07T12:00:00Z")
	service, _ := kept(t, &clock, nil)
	day, err := pytime.ParseDate("2026-10-20")
	if err != nil {
		t.Fatal(err)
	}
	found, err := service.Day(t.Context(), marketdays.DayAsked{Day: day})
	if err != nil {
		t.Fatal(err)
	}
	if found.Get("earlier") != "2026-10-19" || found.Get("later") != "2026-10-21" {
		t.Errorf("between %v and %v", found.Get("earlier"), found.Get("later"))
	}
}

// paperless are runs of a world without any backtest, asked for the days on paper without their reports.
type paperless struct {
	runs
	t *testing.T
}

func (p paperless) Paper(withReports bool) *pyjson.Object {
	if withReports {
		p.t.Error("the reports on paper are read too")
	}
	return p.runs.Paper(withReports)
}

func TestALiveRulesOwnRows(t *testing.T) {
	db, err := postgres.Open("postgresql://nobody@127.0.0.1:1/nothing", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, down := db.RiskState(t.Context())

	// Live from the very first second of Monday's US session; the last session over ends at this very moment.
	rule := pyjson.Obj("id", "r1", "name", "Cross", "mode", "live", "mode_changed_at", "2026-11-02T14:30:00Z", "indice", "us100")
	position := func(opened, status string, percent any) *pyjson.Object {
		return pyjson.Obj("position_id", opened, "position_status", status, "execution_time_open", opened,
			"execution_time_close", opened, "position_total_performance_percent", percent)
	}
	positions := []*pyjson.Object{
		position("2026-11-02T14:30:00Z", "Closed", 2.0), // bought at the window's first second: of it
		position("2026-11-03T14:30:00Z", "Open", nil),   // not over, bought at its first second: the window waits
		position("2026-11-05T21:00:00Z", "Open", nil),   // bought as the window ends: not of it
	}
	for _, c := range []struct {
		name  string
		read  func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error)
		rows  string
		found map[string]string
	}{
		{"read", func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error) { return positions, nil },
			"real-r1 paper-r1", map[string]string{"2026-11-02": "1", "2026-11-03": "nothing", "2026-11-05": "0"}},
		{"the database is down", func(context.Context, []string, time.Time, time.Time) ([]*pyjson.Object, error) {
			return nil, down
		}, "real-r1 paper-r1", map[string]string{"2026-11-02": "nothing", "2026-11-05": "nothing"}},
		{"no database at all", nil, "paper-r1", map[string]string{"2026-11-02": "nothing"}},
	} {
		clock := at(t, "2026-11-05T21:00:00Z")
		service, _ := kept(t, &clock, func(o *marketdays.Options) {
			o.Rules = func() ([]*pyjson.Object, error) { return []*pyjson.Object{rule}, nil }
			o.Runs = paperless{runs{&pyjson.Object{}, &pyjson.Object{}}, t}
			o.Configurations = func(context.Context) (*pyjson.Object, error) { return pyjson.Obj("items", []any{}), nil }
			o.Positions = c.read
		})
		found, err := service.Overview(t.Context(), marketdays.Asked{Window: "us"})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ids := ""
		for i, row := range listedIn(found, "rules") {
			if i > 0 {
				ids += " "
			}
			ids += row.Text("id")
		}
		if ids != c.rows {
			t.Errorf("%s: the rows %q, want %q", c.name, ids, c.rows)
		}
		for _, session := range listedIn(found, "sessions") {
			want, asked := c.found[session.Text("day")]
			if !asked {
				continue
			}
			got := "nothing"
			if result, there := session.In("results").Get("real-r1").(*pyjson.Object); there {
				got = fmt.Sprint(result.Get("trades"))
			}
			if got != want {
				t.Errorf("%s, %s: %s trades, want %s", c.name, session.Text("day"), got, want)
			}
		}
	}
}

func TestAFileThatCannotBeReadIsSaidAndNeverWrittenOver(t *testing.T) {
	clock := at(t, "2026-11-07T12:00:00Z")
	service, backtests := kept(t, &clock, nil)
	files, err := filepath.Glob(filepath.Join(backtests, "market_days", "features", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatal("nothing kept", err)
	}
	// Both indices the rules of this world keep.
	files = append(files, filepath.Join(backtests, "market_days", "features", "dukascopy-us100.json"))
	for _, file := range files {
		if err := os.WriteFile(file, []byte("{ not json"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.CatchUp(t.Context(), 1000); !marketdays.IsUnreadable(err) {
		t.Errorf("computing: %v", err)
	}
	if _, err := service.Overview(t.Context(), marketdays.Asked{}); !marketdays.IsUnreadable(err) {
		t.Errorf("the page: %v", err)
	} else if !refuse.Is(err, refuse.NotPossible) { // what Claude's tools say in its words
		t.Errorf("Claude is not told why: %v", err)
	}
	first, last := pytime.DateOf(clock).Add(-12), pytime.DateOf(clock)
	if found, err := service.KindsBetween(t.Context(), first, last); found != nil || err != nil {
		t.Errorf("a backtest is handed %v, %v", found, err)
	}
	for _, file := range files {
		if content, err := os.ReadFile(file); err != nil || string(content) != "{ not json" {
			t.Errorf("%s written over: %v", file, err)
		}
	}
}
