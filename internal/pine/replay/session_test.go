package replay

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
)

// at is a moment of October 2026, in UTC.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 10, day, hour, minute, 0, 0, time.UTC)
}

// TestARuleIsMappedOtherwiseWithoutBeingRunAgain runs a rule over the two days of the engine that hold the 14th, then again
// with nothing changed, with its alerts mapped otherwise, and with another input: the last alone asks the runner anything.
func TestARuleIsMappedOtherwiseWithoutBeingRunAgain(t *testing.T) {
	folder := t.TempDir()
	rows := walk{3, at(13, 6, 0).Unix(), 5040, 1000, 4000, 0}.rows() // 06:00 to 20:00
	rows.Append(walk{4, at(14, 6, 0).Unix(), 5760, 1000, 4000, 0}.rows())
	fetched(t, folder, rows)
	log := slog.New(slog.DiscardHandler)
	prices, err := history.Open(nil, pine.Dukascopy, folder, "", log)
	if err != nil {
		t.Fatal(err)
	}
	defer prices.Close()

	raised := func(title string, when time.Time) map[string]any {
		return map[string]any{"type": "alertcondition", "title": title, "message": "", "time": when.UnixMilli()}
	}
	steps := func(answer map[string]any) []any {
		text, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		return []any{[]any{"say", `{"id": @id, ` + string(text[1:])}}
	}
	// What the script raises over both days: at a bar of the history, then at those of the 14th, one of which ends as the
	// first day does.
	answer := map[string]any{"ok": true, "milliseconds": 2, "plots": map[string]any{}, "alerts": []any{
		raised("Up", at(13, 7, 0)), raised("Up", at(14, 6, 0)), raised("Out", at(14, 6, 0)), raised("Out", at(14, 6, 45)), raised("Down", at(14, 21, 14)), raised("Up", at(14, 21, 15)),
	}}
	part, err := json.Marshal([]any{steps(map[string]any{"ok": true, "pinets": "0", "node": "v24"}), steps(answer), steps(answer)})
	if err != nil {
		t.Fatal(err)
	}
	command, _ := runnertest.Playing(t, string(part))

	rule := pine.Rule{
		ID: "0123456789ab", Asset: pine.Asset{Provider: pine.Dukascopy, Key: "us100"}, Side: "bid", Bars: pine.Bars{Kind: pine.TimeBars, Timeframe: "1"},
		Inputs: []pine.Input{{ID: "in_0", Value: int64(12)}}, AlertCalls: pine.Ignore,
		Alerts: []pine.Mapping{{Title: "Up", Action: pine.Long}, {Title: "Down", Action: pine.Short}, {Title: "Out", Action: pine.Close}},
	}
	within := Span{at(14, 0, 0).Unix(), at(15, 0, 0).Unix()}
	run := func(rule pine.Rule, ran, back int, want ...string) {
		t.Helper()
		s, err := New(&pine.Program{Rule: rule, Source: "//@version=6"}, prices, Options{Command: command, HistoryDays: 1, Kept: filepath.Join(folder, "kept"), Log: log})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer s.Stop()
		var got []string
		for i, one := range EngineDays(within, 21*60+15) {
			day, err := s.Run(t.Context(), one, &within)
			if err != nil {
				t.Fatal(err)
			}
			for _, alert := range day.Alerts {
				said := fmt.Sprint(i, time.UnixMilli(alert.Bar.OpenTime).UTC().Format(" 15:04 "), *alert.Title)
				if made := alert.Candidate; made != nil {
					said += " " + cmp.Or(string(made.Action), made.Detail)
				}
				got = append(got, said)
			}
		}
		if now, before := s.Runs(); now != ran || before != back || !slices.Equal(got, want) {
			t.Errorf("%d run, %d read back: %q, not %d, %d: %q", now, before, got, ran, back, want)
		}
	}
	usual := []string{
		"0 06:00 Up long", "0 06:00 Out close-position not sent: the same bar raised an entry, which sells the other side first " +
			"(sent after it, the close would sell the position just opened)",
		"0 06:45 Out close-position", "0 21:14 Down short", "1 21:15 Up long",
	}
	run(rule, 2, 0, usual...)
	run(rule, 0, 2, usual...)
	other := rule
	other.Alerts = []pine.Mapping{{Title: "Up", Action: pine.Short}}
	run(other, 0, 2, "0 06:00 Up short", "0 06:00 Out", "0 06:45 Out", "0 21:14 Down", "1 21:15 Up short")
	other = rule
	other.Inputs = []pine.Input{{ID: "in_0", Value: int64(20)}}
	run(other, 2, 0, usual...)
	// Another runner answers for itself.
	write(t, command[len(command)-1], append(part, '\n'))
	run(rule, 2, 0, usual...)
}

func TestAnotherSeriesIsGivenBetweenTheTimesAsked(t *testing.T) {
	first := at(14, 6, 0)
	prices := walked{"capital/US100": history.Recording{Rows: walk{3, first.Unix(), 360, 10, 40, 0}.rows(), Said: new(1)}}
	s, err := New(&pine.Program{}, prices, Options{Command: []string{"none"}, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	s.loaded = Span{first.Unix(), first.Unix() + 3600}
	minute := func(n int) *float64 { return new(float64(first.Add(time.Duration(n) * time.Minute).UnixMilli())) }
	for _, one := range []struct {
		from, to    *float64
		first, bars int
	}{{nil, nil, 0, 60}, {minute(5), nil, 5, 55}, {nil, minute(5), 0, 6}, {minute(5), minute(5), 5, 1}, {new(*minute(5) + 0.5), minute(9), 6, 4}} {
		made, err := s.series(t.Context(), runner.Ask{Ticker: "CAPITAL_US100", Timeframe: "1", From: one.from, To: one.to})
		if err != nil || len(made) != one.bars || float64(made[0].OpenTime) != *minute(one.first) {
			t.Errorf("%+v: %d bars, %v", one, len(made), err)
		}
	}
}

func TestNodeAndTheRunnerMustBeThere(t *testing.T) {
	node, folder := runnertest.Node(t), t.TempDir()
	path := filepath.Join(folder, "runner.mjs")
	write(t, path, nil)
	if command, err := Command(node, path, 384); err != nil || command[0] != node || command[len(command)-1] != path || !slices.Contains(command, "--max-old-space-size=384") {
		t.Errorf("%q, %v", command, err)
	}
	for _, one := range [][2]string{{filepath.Join(folder, "none"), path}, {node, path + ".js"}, {node, folder}} {
		if command, err := Command(one[0], one[1], Heap); err == nil || err.Error() != "Node, or the Pine runner (npm run build:runner in admin_ui), is missing" {
			t.Errorf("%q: %q, %v", one, command, err)
		}
	}
}
