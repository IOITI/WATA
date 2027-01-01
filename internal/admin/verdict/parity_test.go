package verdict

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// pageCases are the cases the pages' verdict.ts is held to, and the words both say a failed check in, by its id.
func pageCases(t *testing.T) (cases []*pyjson.Object, failed *pyjson.Object) {
	t.Helper()
	content, err := os.ReadFile("../../../admin_ui/src/features/backtests/verdictParity.json")
	if err != nil {
		t.Fatal(err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range list(object(value).Get("cases")) {
		cases = append(cases, object(one))
	}
	if len(cases) == 0 {
		t.Fatal("no case")
	}
	return cases, object(object(value).Get("failed"))
}

func TestTheBarGivesThePagesChecks(t *testing.T) {
	cases, words := pageCases(t)
	for _, c := range cases {
		var runs []*pyjson.Object
		for _, run := range list(c.Get("runs")) {
			runs = append(runs, object(run))
		}
		got, failed := []any{}, []string{}
		found := Checks(object(c.Get("run")), runs)
		for _, check := range found {
			got = append(got, []any{check.ID, check.State})
			if check.Label == "" || check.Detail == "" {
				t.Errorf("%s: %s says nothing", c.Get("name"), check.ID)
			}
			if check.State == Fail {
				failed = append(failed, words.Text(check.ID))
			}
		}
		// What failed is said as a failure, never by the name the check has when it passes.
		if want := "Not to be believed yet: " + strings.Join(failed, ", ") + "."; len(failed) > 0 && Of(found).Sentence != want {
			t.Errorf("%s: %q, want %q", c.Get("name"), Of(found).Sentence, want)
		}
		if want := list(c.Get("expected")); !slices.EqualFunc(got, want, pyjson.Equal) {
			t.Errorf("%s: %v, want %v", c.Get("name"), got, want)
		}
	}
}
