package tools

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/skill"
	"github.com/IOITI/wata/internal/admin/toolbox"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/rules"
)

// The Claude Desktop skill (skills/wata-backtest-optimizer) names the tools of this endpoint, what they take and what WATA
// calls things.

// caps are the caps of the day, by the names a refused signal gives them.
var caps = []string{rules.DayProfit, rules.DayLoss, rules.MaxTrades, rules.Cooldown, rules.LossStreak, rules.DayDrawdown}

// notChanged are the settings of a run that no request changes, which the skill names as such.
var notChanged = []string{"confidence_bands", "time_periods", "closed_dates"}

func settingNames() (names []string) {
	for _, field := range settings.Fields {
		names = append(names, field.Name)
	}
	return names
}

func offered(t *testing.T) map[string]*pyjson.Object {
	t.Helper()
	listed, err := toolbox.Listed()
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*pyjson.Object{}
	for _, tool := range listed {
		tools[tool.Text("name")] = tool
	}
	return tools
}

func TestTheSkillNamesOnlyToolsOfTheEndpoint(t *testing.T) {
	tools, families, named := offered(t), map[string]bool{}, map[string]bool{}
	for name := range tools {
		family, _, _ := strings.Cut(name, "_")
		families[family] = true
	}
	// Names that begin as a tool's do and are an argument, a field of an answer, a setting, a cap or a criterion's figure.
	others := slices.Concat([]string{"lockbox_final", "task_id", "day_percent", "day_type", "a_task_may_ask"},
		settingNames(), caps, verdict.CriteriaFigures())
	code := regexp.MustCompile("`([a-z]+(?:_[a-z]+)*)(?:\\(|`)")
	for name, text := range skill.Texts(t) {
		for _, one := range code.FindAllStringSubmatch(text, -1) {
			said := one[1]
			family, _, several := strings.Cut(said, "_")
			switch {
			case tools[said] != nil:
				named[said] = true
			case several && families[family] && !slices.Contains(others, said):
				t.Errorf("%s: %s is no tool, and nothing else that it may name", name, said)
			}
		}
	}
	// Those a session of it goes through, from the brief to the report.
	if len(named) <= 40 {
		t.Error("it names", len(named), "tools")
	}
}

func TestTheSkillGivesAToolItsOwnArguments(t *testing.T) {
	tools, given := offered(t), 0
	call, argument := regexp.MustCompile("`([a-z_]+)\\(([^`]*)\\)`"), regexp.MustCompile(`\b([a-z_]+)=`)
	for name, text := range skill.Texts(t) {
		for _, one := range call.FindAllStringSubmatch(text, -1) {
			tool := tools[one[1]]
			if tool == nil {
				continue
			}
			for _, its := range argument.FindAllStringSubmatch(one[2], -1) {
				if given++; !tool.In("inputSchema").In("properties").Has(its[1]) {
					t.Errorf("%s: %s takes no %s", name, one[1], its[1])
				}
			}
		}
	}
	if given <= 15 {
		t.Error("it gives", given, "arguments")
	}
}

func TestTheSkillHasARuleForEachToolThatWrites(t *testing.T) {
	var ruled, write []string
	for _, row := range skill.Table(t, skill.Text(t, skill.Main), "## What each writing tool may do") {
		if row[1] == "" {
			t.Error("no rule for", row[0])
		}
		ruled = append(ruled, skill.Names(row[0])...)
	}
	for name, tool := range offered(t) {
		if tool.In("annotations").Get("readOnlyHint") != true {
			write = append(write, name)
		}
	}
	slices.Sort(ruled)
	slices.Sort(write)
	if ruled = slices.Compact(ruled); !slices.Equal(ruled, write) {
		t.Errorf("ruled: %q\nthose that write: %q", ruled, write)
	}
}

func TestThePartsTheSkillReadsExist(t *testing.T) {
	of := map[string][]string{"backtest_result": parts, "day_map": dayMapParts, "backtest_derive": derivedRuns, "portfolio": portfolioParts,
		"task_get": {"task", "notes", "requests", "brief"}}
	read := 0
	for name, text := range skill.Texts(t) {
		for _, form := range []string{"`([a-z_]+)(?:\\([^`]*\\))?` (?:part|kind) `([a-z_]+)`", "`([a-z_]+)\\([^`]*part=\"([a-z_]+)\""} {
			for _, one := range regexp.MustCompile(form).FindAllStringSubmatch(text, -1) {
				if read++; !slices.Contains(of[one[1]], one[2]) {
					t.Errorf("%s: %s has no part %s", name, one[1], one[2])
				}
			}
		}
	}
	if read <= 15 {
		t.Error("it reads", read, "parts")
	}
}

func TestTheSkillHasWATAsNames(t *testing.T) {
	names := settingNames()
	trial, diagnosis := skill.Text(t, "references/trial.md"), skill.Text(t, "references/diagnosis.md")
	var whole settings.Settings
	for _, one := range notChanged {
		if slices.Contains(names, one) || !whole.Object().Has(one) || !slices.Contains(skill.Names(trial), one) {
			t.Errorf("%s: a setting of a run that no request changes, said so", one)
		}
	}
	causes := skill.Table(t, diagnosis, "## 4. Causes")
	var noted, levers []string
	for _, row := range causes {
		noted = append(noted, strings.Trim(row[0], "`"))
		levers = append(levers, skill.Names(row[2])...)
	}
	if !slices.Equal(noted, daynotes.Causes) {
		t.Errorf("its causes %q are not the day map's %q", noted, daynotes.Causes)
	}
	for _, lever := range levers {
		if !slices.Contains(names, lever) {
			t.Error("no setting of a backtest:", lever)
		}
	}
	if len(levers) <= 8 {
		t.Error("its levers:", levers)
	}
	_, said, _ := strings.Cut(diagnosis, "**Caps hit.**")
	said, _, _ = strings.Cut(said, "\n")
	_, said, _ = strings.Cut(said, "in `rule`:")
	if known := skill.Names(said); !slices.Equal(slices.Sorted(slices.Values(known)), slices.Sorted(slices.Values(caps))) {
		t.Errorf("the caps of the day: %q, and WATA's are %q", known, caps)
	}
	var verdicts []string
	for _, row := range skill.Table(t, skill.Text(t, "references/review.md"), "## 4. Classify") {
		verdicts = append(verdicts, skill.Names(row[2])...)
	}
	slices.Sort(verdicts)
	if all := slices.Sorted(slices.Values([]string{edgewatch.TooEarly, edgewatch.NoModel, edgewatch.NoEdge, edgewatch.Broken,
		edgewatch.Watch, edgewatch.BetterThanExpected, edgewatch.AsExpected})); !slices.Equal(slices.Compact(verdicts), all) {
		t.Errorf("a review classifies %q, and Edge Watch says %q", verdicts, all)
	}
}

// Its examples go through the checks the server makes.
func TestTheSkillsExamplesAreTaken(t *testing.T) {
	today, err := pytime.ParseDate("2026-12-22") // the day the skill was written
	if err != nil {
		t.Fatal(err)
	}
	trial := skill.Example(t, skill.Text(t, "references/trial.md"), "hypothesis")
	if _, err := experiments.CheckedDays(trial.Get("motivated_by"), today); err != nil {
		t.Error(err)
	}
	if criteria, err := experiments.CheckedCriteria(trial.Get("criteria")); err != nil || len(criteria) != 3 {
		t.Error(criteria, err)
	}
	b, _, _ := writing(t)
	// The journal of the bench is of October: the days come from it, everything else is the example's.
	made := b.answer("exp_new", trial.Clone().Set("motivated_by", []any{"2026-10-13"}).Set("task_id", ""))
	if made.Get("family") != trial.Get("family") || made.Text("id") == "" {
		t.Error(string(pyjson.MustMarshal(made, pyjson.Style{})))
	}
	filed := 0
	for _, one := range skill.Examples(t, skill.Text(t, "references/report.md")) {
		list, _ := one.([]any)
		for _, hypothesis := range list {
			filed++
			kept, err := queue.CheckedItem(hypothesis.(*pyjson.Object), today)
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{"criteria", "motivated_by", "rationale"} {
				if !pyjson.Truthy(kept.Get(part)) {
					t.Errorf("a next hypothesis keeps no %s", part)
				}
			}
		}
	}
	if filed == 0 {
		t.Error("no next hypothesis among its examples")
	}
}
