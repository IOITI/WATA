package luxalgo

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// What WATA says of each indicator at most.
const (
	runsSaid      = 10
	paperDaysSaid = 5
)

// Backtests give the runs as the Backtests list has them, newest first, and the signal rules' days on paper.
type Backtests interface {
	Listed() []*pyjson.Object
	Paper(withReports bool) *pyjson.Object
}

// Summaries are what the rule checks say of LuxAlgo's indicators.
type Summaries interface {
	Slugs() []string
	Summary(slug string) *pyjson.Object
}

// Knowledge is what WATA knows of LuxAlgo's indicators, read from the admin's own files alone: nothing here asks LuxAlgo.
type Knowledge struct {
	Scripts interface{ All() []pine.Script }
	Rules   interface{ Load() (pine.Loaded, error) }
	Origins interface{ All() *pyjson.Object }
	Compat  *Store
	Checks  Summaries
	Agent   string    // the agent's folder, for its verdicts
	Runs    Backtests // nil where there are none
	// BacktestsOn says whether the runs are listed: the days on paper are read whether or not.
	BacktestsOn bool
}

// short is what is said of a verdict.
func short(verdict any) any {
	object, _ := verdict.(*pyjson.Object)
	if object.Len() == 0 {
		return nil
	}
	said := pyjson.Obj()
	for _, key := range []string{"tone", "line", "at", "conversation"} {
		said.Set(key, object.Get(key))
	}
	return said
}

func compatSaid(entry any) any {
	object, _ := entry.(*pyjson.Object)
	if object.Len() == 0 {
		return nil
	}
	said := pyjson.Obj()
	for _, key := range []string{"state", "checked_at", "compiles", "error", "rules_errors", "alertconditions",
		"alert_calls", "strategy", "plots", "inputs"} {
		if value := object.Get(key); value != nil {
			said.Set(key, value)
		}
	}
	return said
}

// verdicts are the agent's, by what they are on: none while the file cannot be read.
func (k Knowledge) verdicts() *pyjson.Object {
	object, err := jsonfile.Object(filepath.Join(k.Agent, "verdicts.json"))
	if err != nil {
		return pyjson.Obj()
	}
	return object
}

// Known says, by slug, what WATA knows: of every slug it touched when slugs is nil. Without whole, what the Library's
// cards say (counts, the verdict, the check), without reading the runs one by one.
func (k Knowledge) Known(slugs []string, whole bool) (*pyjson.Object, error) {
	scripts := map[string]pine.Script{}
	for _, script := range k.Scripts.All() {
		scripts[script.ID] = script
	}
	var touched []string
	taken := map[string][]*pyjson.Object{}
	ids := map[string][]string{} // of the scripts taken, by slug
	for id, one := range k.Origins.All().All() {
		origin, _ := one.(*pyjson.Object)
		slug := origin.Text("slug")
		script, there := scripts[id]
		if origin.Get("provider") != "luxalgo" || slug == "" || !there {
			continue
		}
		if _, seen := taken[slug]; !seen {
			touched = append(touched, slug)
		}
		taken[slug] = append(taken[slug], pyjson.Obj("id", id, "name", script.Name, "made_by", pyjson.TextOrNull(script.MadeBy),
			"version", script.Version, "taken_at", origin.Get("taken_at"), "by", origin.Get("by")))
		ids[slug] = append(ids[slug], id)
	}
	compat, err := k.Compat.All()
	if err != nil {
		return nil, err
	}
	var checked []string
	if k.Checks != nil {
		checked = k.Checks.Slugs()
	}
	verdicts := k.verdicts()
	judged := map[string]any{}
	var judgedSlugs []string
	for about, verdict := range verdicts.All() {
		if slug, is := strings.CutPrefix(about, "luxalgo:"); is {
			judged[slug] = verdict
			judgedSlugs = append(judgedSlugs, slug)
		}
	}
	if slugs == nil {
		slugs = slices.Concat(touched, judgedSlugs, slices.Collect(compat.Keys()), checked)
	}
	var wanted []string
	seen := map[string]bool{}
	mine := map[string]bool{} // the scripts of those wanted
	for _, slug := range slugs {
		if !seen[slug] {
			seen[slug] = true
			wanted = append(wanted, slug)
			for _, id := range ids[slug] {
				mine[id] = true
			}
		}
	}

	var running []pine.Rule
	var runs []*pyjson.Object
	var paper *pyjson.Object
	if len(mine) > 0 {
		loaded, err := k.Rules.Load()
		if err != nil {
			return nil, err
		}
		for _, rule := range loaded.Rules {
			if mine[rule.Script.ID] {
				running = append(running, rule)
			}
		}
		if k.Runs != nil && k.BacktestsOn {
			for _, run := range k.Runs.Listed() {
				if id, is := run.In("source").In("script").Get("id").(string); is && mine[id] {
					runs = append(runs, run)
				}
			}
		}
	}
	if len(running) > 0 && whole && k.Runs != nil {
		paper = k.Runs.Paper(false).In("rules")
	}
	said := pyjson.Obj()
	var asked []string
	for _, run := range runs {
		asked = append(asked, "run:"+run.Text("id"))
	}
	for _, rule := range running {
		asked = append(asked, "rule:"+rule.ID)
	}
	for _, about := range asked { // all of them, where Python read the first 200
		if verdicts.Has(about) {
			said.Set(about, verdicts.Get(about))
		}
	}

	answer := pyjson.Obj()
	for _, slug := range wanted {
		var itsRuns []*pyjson.Object
		for _, run := range runs {
			if slices.Contains(ids[slug], run.In("source").In("script").Text("id")) {
				itsRuns = append(itsRuns, run)
			}
		}
		var itsRules []pine.Rule
		for _, rule := range running {
			if slices.Contains(ids[slug], rule.Script.ID) {
				itsRules = append(itsRules, rule)
			}
		}
		mineTaken := []any{}
		for _, one := range taken[slug] {
			mineTaken = append(mineTaken, one)
		}
		var ruleCheck any
		if k.Checks != nil {
			if summary := k.Checks.Summary(slug); summary != nil {
				ruleCheck = summary
			}
		}
		entry := pyjson.Obj("slug", slug, "scripts", mineTaken, "verdict", short(judged[slug]),
			"compat", compatSaid(compat.Get(slug)), "rule_check", ruleCheck)
		answer.Set(slug, entry)
		rules := []any{}
		if !whole {
			for _, rule := range itsRules {
				rules = append(rules, pyjson.Obj("id", rule.ID, "mode", string(rule.Mode)))
			}
			entry.Set("runs", len(itsRuns)).Set("rules", rules)
			continue
		}
		listed := []any{}
		for _, run := range itsRuns[:min(len(itsRuns), runsSaid)] {
			listed = append(listed, pyjson.Obj("id", run.Get("id"), "name", run.Get("name"),
				"script_id", run.In("source").In("script").Get("id"), "state", run.In("status").Get("state"),
				"headline", run.Get("headline"), "made_by", run.Get("made_by"),
				"verdict", short(said.Get("run:"+run.Text("id")))))
		}
		entry.Set("runs", listed).Set("more_runs", max(0, len(itsRuns)-runsSaid))
		for _, rule := range itsRules {
			days := paper.In(rule.ID).List("days")
			left, known := 0, len(days) == 0
			last := []any{}
			for i, one := range days {
				day, _ := one.(*pyjson.Object)
				known = known || day.Has("outside")
				if pyjson.Truthy(day.Get("outside")) {
					left++
				}
				if i < paperDaysSaid {
					kept := pyjson.Obj()
					for _, key := range []string{"day", "day_percent", "trades", "outside"} {
						kept.Set(key, day.Get(key))
					}
					last = append(last, kept)
				}
			}
			// How many days left their reference's range, which they no longer say, a rule being judged over its trades since
			// (Edge Watch): it is not known then, where Python says that none did.
			var outside any
			if known {
				outside = left
			}
			rules = append(rules, pyjson.Obj("id", rule.ID, "name", rule.Name, "mode", string(rule.Mode),
				"made_by", pyjson.TextOrNull(rule.MadeBy), "script_id", rule.Script.ID, "verdict", short(said.Get("rule:"+rule.ID)),
				"paper", pyjson.Obj("days", len(days), "outside", outside, "last", last)))
		}
		entry.Set("rules", rules)
	}
	return answer, nil
}
