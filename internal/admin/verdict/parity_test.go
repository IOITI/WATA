package verdict

import (
	"os"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// pageCases are the cases the pages' verdict.ts is held to.
func pageCases(t *testing.T) (cases []*pyjson.Object) {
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
	return cases
}

func TestTheBarGivesThePagesChecks(t *testing.T) {
	for _, c := range pageCases(t) {
		var runs []*pyjson.Object
		for _, run := range list(c.Get("runs")) {
			runs = append(runs, object(run))
		}
		got := []any{}
		for _, check := range Checks(object(c.Get("run")), runs) {
			got = append(got, []any{check.ID, check.State})
			if check.Label == "" || check.Detail == "" {
				t.Errorf("%s: %s says nothing", c.Get("name"), check.ID)
			}
		}
		if want := list(c.Get("expected")); !slices.EqualFunc(got, want, pyjson.Equal) {
			t.Errorf("%s: %v, want %v", c.Get("name"), got, want)
		}
	}
}
