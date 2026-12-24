package marketdays

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/pyjson"
)

const newYorkHours = `{"trade": {"rules": [{"rule_type": "market_hours", "rule_config": {"timezone": "America/New_York",
	"trading_start_hour": 2, "trading_end_hour": 16}}], "config": {"capital_feed": {"enabled": true}}}}`

// Every two sessions are measured against each other once a way, whatever session is asked for and when, and again only
// once a session was computed.
func TestTheTwinsScalesAreKeptUntilASessionIsComputed(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "config.json")
	if err := os.WriteFile(path, []byte(newYorkHours), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Backtests: folder, ConfigPath: path})
	config, found, err := s.current()
	if err != nil {
		t.Fatal(err)
	}
	asset := Tracked(config)[0]
	scales := func(way string) *daykind.Prepared {
		prepared, _ := s.ready(config, found, asset, "whole", &analysis{}, way, 60)
		return prepared
	}
	whole, start := scales(daykind.Whole), scales(daykind.Start)
	if whole == start || scales(daykind.Whole) != whole || scales(daykind.Start) != start {
		t.Error("the scales are made again for nothing")
	}
	if err := s.store.change(asset, map[string]*pyjson.Object{"2026-10-19": pyjson.Obj("day", "2026-10-19")}); err != nil {
		t.Fatal(err)
	}
	if scales(daykind.Whole) == whole {
		t.Error("the scales of before a session was computed are kept")
	}
}

// What runs made is kept by the sessions it holds, not by the number of runs: the first read go first, and one longer
// than all that is kept stays alone.
func TestResultsAreKeptByTheirSessions(t *testing.T) {
	of := func(sessions int) *pyjson.Object {
		held := &pyjson.Object{}
		for n := range sessions {
			held.Set(strconv.Itoa(n), nil)
		}
		return pyjson.Obj("sessions", held)
	}
	s := &Service{}
	part := keptSessions / 5
	for _, key := range []string{"0", "1", "2", "3"} {
		s.keepResults(key, of(part))
	}
	// A run that could not be read counts as one session.
	s.keepResults("unreadable", nil)
	for _, step := range []struct {
		key      string
		sessions int
		kept     []string
	}{
		{"short", 0, []string{"0", "1", "2", "3", "unreadable", "short"}},
		{"long", 3 * part, []string{"3", "unreadable", "short", "long"}},
		{"longest", 2 * keptSessions, []string{"longest"}},
	} {
		s.keepResults(step.key, of(step.sessions))
		if !slices.Equal(s.results.keys, step.kept) || len(s.results.kept) != len(step.kept) {
			t.Errorf("after %s: %v kept, want %v", step.key, s.results.keys, step.kept)
		}
	}
}
