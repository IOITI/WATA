package rulechecks

import (
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// SettingsOf is what a run test is run with, as kept: its bars as a rule keeps them. bars is a chart's as written ("1",
// "R60") or as a rule keeps it. The asset is Capital.com's US100 and the side the bid unless given.
func SettingsOf(bars any, asset, side string, inputs *pyjson.Object, historyDays *int64, rule string) *pyjson.Object {
	if text, is := bars.(string); is {
		bars = barsOf(text)
	}
	if asset == "" {
		asset = "capital/US100"
	}
	if side == "" {
		side = "bid"
	}
	if inputs == nil {
		inputs = &pyjson.Object{}
	}
	var named any
	if rule != "" {
		named = rule
	}
	return pyjson.Obj("asset", asset, "side", side, "bars", bars, "inputs", inputs,
		"history_days", pyjson.OrNull(historyDays), "rule", named)
}

func barsOf(text string) *pyjson.Object {
	if len(text) > 1 && (text[0] == 'R' || text[0] == 'r') && strings.Trim(text[1:], "0123456789") == "" {
		if ticks, err := strconv.ParseInt(text[1:], 10, 64); err == nil {
			return pyjson.Obj("type", "range", "ticks", ticks)
		}
	}
	return pyjson.Obj("type", "time", "timeframe", text)
}

// barsText is a chart as it is written: R60, 1, 10S.
func barsText(bars *pyjson.Object) string {
	if bars.Get("type") == "range" {
		return "R" + pytext.Str(bars.Get("ticks"))
	}
	if timeframe := bars.Get("timeframe"); pyjson.Truthy(timeframe) {
		return pytext.Str(timeframe)
	}
	return "1"
}

func listOf(object *pyjson.Object, key string) []any {
	if found := object.List(key); len(found) > 0 {
		return found
	}
	return []any{}
}

// combined is a report's findings and verdict with what a run test found, tested as kept; nil without one.
func combined(static *pyjson.Object, tested *pyjson.Object) ([]any, string) {
	var read *rulecheck.Tested
	if tested != nil {
		read = rulecheck.ReadTested(tested)
	}
	check := static.In("check")
	if check == nil {
		check = &pyjson.Object{}
	}
	return rulecheck.Combined(check, read)
}

// View is a report as the pages read it: what the source says and, with one of its run tests (the newest when test is
// nil), what that test found, joined.
func View(entry, test *pyjson.Object) *pyjson.Object {
	tests := entry.Objects("tests")
	chosen := test
	if chosen == nil && len(tests) > 0 {
		chosen = tests[0]
	}
	static := entry.In("static")
	var found *pyjson.Object
	if chosen != nil {
		found = chosen.In("tested")
	}
	findings, verdict := combined(static, found)
	check := static.In("check")
	rules := []any{}
	for _, one := range static.List("tradingview_rules") {
		if finding, is := one.(*pyjson.Object); !is || finding.Get("source") != "WATA" {
			rules = append(rules, one)
		}
	}
	var tested any
	if chosen != nil {
		made := pyjson.Obj("settings", chosen.Get("settings"), "at", chosen.Get("at"))
		if found != nil {
			for key, value := range found.All() {
				made.Set(key, value)
			}
		}
		tested = made
	}
	listed := make([]any, len(tests))
	for i, one := range tests {
		_, its := combined(static, one.In("tested"))
		listed[i] = pyjson.Obj("settings", one.Get("settings"), "at", one.Get("at"), "verdict", its)
	}
	if check == nil {
		check = &pyjson.Object{}
	}
	return pyjson.Obj(
		"digest", entry.Get("digest"), "about", entry.Get("about"), "checked_at", entry.Get("static_at"),
		"kind", check.Get("kind"), "pine_version", check.Get("pineVersion"), "alerts", listOf(check, "alerts"),
		"alert_calls", listOf(check, "alertCalls"), "candidates", listOf(check, "candidates"),
		"plots", listOf(check, "plots"), "whole_because", check.Get("wholeBecause"),
		"tradingview_rules", rules, "findings", findings, "verdict", verdict, "tested", tested, "tests", listed)
}

// levels are the findings', the worst first.
var levels = []string{"blocks", "repaints", "risk", "change", "note"}

// Summary is a report in a few words, for lists and readiness: its verdict, its findings counted, its worst, when
// tested. nil for no report.
func Summary(entry, test *pyjson.Object) *pyjson.Object {
	if entry == nil {
		return nil
	}
	seen := View(entry, test)
	counts := &pyjson.Object{}
	var worst *pyjson.Object
	rank := len(levels) + 1
	for _, one := range seen.List("findings") {
		finding, _ := one.(*pyjson.Object)
		level := finding.Text("level")
		count, _ := pyjson.Whole(counts.Get(level))
		counts.Set(level, count+1)
		at := slices.Index(levels, level)
		if at < 0 {
			at = len(levels)
		}
		if at < rank {
			worst, rank = finding, at
		}
	}
	var said, testedAt, testedBars any
	if worst != nil {
		said = pyjson.Obj("id", worst.Get("id"), "level", worst.Get("level"), "message", worst.Get("message"))
	}
	if tested := seen.In("tested"); tested != nil {
		testedAt, testedBars = tested.Get("at"), barsText(tested.In("settings").In("bars"))
	}
	return pyjson.Obj("verdict", seen.Get("verdict"), "checked_at", seen.Get("checked_at"), "counts", counts, "worst", said,
		"tested_at", testedAt, "tested_bars", testedBars, "candidates", len(seen.List("candidates")))
}
