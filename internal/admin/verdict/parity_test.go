package verdict

import (
	"os"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// The cases the pages' verdict.ts is held to.
func TestTheBarGivesThePagesChecks(t *testing.T) {
	content, err := os.ReadFile("../../../admin_ui/src/features/backtests/verdictParity.json")
	if err != nil {
		t.Fatal(err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	cases := list(object(value).Get("cases"))
	if len(cases) == 0 {
		t.Fatal("no case")
	}
	for _, entry := range cases {
		c := object(entry)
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
