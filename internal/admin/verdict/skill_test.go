package verdict

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/skill"
	"github.com/IOITI/wata/internal/pyjson"
)

// The Claude Desktop skill (skills/wata-backtest-optimizer) judges a candidate by the bar WATA judges by.
func TestTheSkillsBarIsWATAs(t *testing.T) {
	text := skill.Text(t, "references/robustness.md")
	rows := map[string]string{}
	for _, row := range skill.Table(t, text, "## 1. The bar") {
		rows[strings.Trim(row[0], "`")] = row[1]
	}
	// Every check there is, as the cases of the bar have them.
	checks := map[string]bool{}
	cases, _ := pageCases(t)
	for _, one := range cases {
		for _, check := range list(one.Get("expected")) {
			checks[list(check)[0].(string)] = true
		}
	}
	sweeps := []string{"held-out", "plateau", "overfitting", "deflated"}
	for _, check := range sweeps {
		if !strings.Contains(text, "`"+check+"`") {
			t.Error("a sweep's check is not named:", check)
		}
		delete(checks, check)
	}
	for check := range checks {
		if rows[check] == "" {
			t.Error("a check of the bar is not said:", check)
		}
	}
	for check := range rows {
		if !checks[check] {
			t.Error("no check of the bar:", check)
		}
	}
	for check, said := range map[string]string{
		"sample": fmt.Sprintf("%d trades and %d days", minTrades, minDays), "data": fmt.Sprintf("%d %%", maxPricedOffQuotes),
		"random": fmt.Sprintf("%d %%", minBeaten), "edge": fmt.Sprintf("a t of %v", edgeT), "family": fmt.Sprintf("%.0f %%", 100*minDeflatedSharpe),
	} {
		if !strings.Contains(rows[check], said) {
			t.Errorf("%s: %q does not say %q", check, rows[check], said)
		}
	}
	if !strings.Contains(rows["edge"], fmt.Sprintf("%d %%", edgeBeaten)) || !strings.Contains(text, fmt.Sprintf("a probability of %v at most", maxOverfitting)) {
		t.Error("the edge's share beaten, or the most a probability of overfitting may be")
	}
}

// A figure that the candidate has not leaves its criterion open for good: the skill says which run has which.
func TestTheSkillSaysWhichFiguresARunHas(t *testing.T) {
	text := skill.Text(t, "references/trial.md")
	said := func(sentence string) []string {
		found := regexp.MustCompile(sentence).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("not said: %s", sentence)
		}
		return slices.Sorted(slices.Values(skill.Names(found[1])))
	}
	ofARun := said(`On a run, these are measured: (.*)\.\n`)
	ofASweep := said(`A candidate taken from a sweep \(section 6\) has four more: (.*)\n`)
	var all []string
	for _, figure := range CriteriaFigures() {
		if !slices.Contains(choiceFigures, figure) {
			all = append(all, figure)
		}
	}
	slices.Sort(all)
	if !slices.Equal(ofARun, all) || !slices.Equal(ofASweep, slices.Sorted(slices.Values(choiceFigures))) {
		t.Errorf("of a run %q, of a sweep's %q", ofARun, ofASweep)
	}
	if !strings.Contains(text, "`sharpe` is a year's, measured from 20 days only") {
		t.Error("from how many days a year's Sharpe ratio is measured")
	}
	for name, text := range skill.Texts(t) {
		for _, example := range skill.Examples(t, text) {
			asked, _ := example.([]any)
			for _, one := range append(asked, example) {
				object, _ := one.(*pyjson.Object)
				criteria, _ := object.Get("criteria").([]any)
				for _, criterion := range criteria {
					if figure := criterion.(*pyjson.Object).Text("figure"); !slices.Contains(ofARun, figure) {
						t.Errorf("%s: an example bounds %s, which a run has not", name, figure)
					}
				}
			}
		}
	}
}
