package backtests

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

func madeOf(t *testing.T, runs *Runs, id string) (request, made *pyjson.Object) {
	t.Helper()
	of := folder(filepath.Join(runs.runsRoot(), id))
	return of.request(), of.settings()
}

// finished is the twin once its run is done, for another to be made of it.
func finished(t *testing.T, runs *Runs, twin *pyjson.Object) string {
	t.Helper()
	id := twin.Text("id")
	if err := write(folder(filepath.Join(runs.runsRoot(), id)).file(statusFile), pyjson.Obj("state", string(Done))); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestATwinIsTheSameRunWithOneRuleOnAndThenOffAgain(t *testing.T) {
	runs := theRuns(t, 10, map[string]string{sized: `, "from_sweep": {"id": "20261201-070000-aaaaaa", "cell": 3}`})
	on, err := runs.Switched(sized, TwoParts, pyjson.Obj("first_target_percent", 4, "first_share_percent", 40), By{Maker: "claude", Experiment: "exp1"})
	if err != nil {
		t.Fatal(err)
	}
	before, base := madeOf(t, runs, sized)
	after, made := madeOf(t, runs, on.Text("id"))
	for _, name := range []string{"source", "chart", "baseline", "from", "to", "turbos"} {
		if text(before.Get(name)) != text(after.Get(name)) {
			t.Errorf("its %s is another: %s", name, text(after.Get(name)))
		}
	}
	if after.Get("name") != "In two parts: Cross" || after.Get(switchedOfKey) != sized || after.Has("from_sweep") || after.Get("experiment") != "exp1" {
		t.Errorf("%s", text(after))
	}
	if got := text(after.Get(switchedKey)); got != `{"rule": "two_parts", "as": "on", "values": {"first_target_percent": 4, "first_share_percent": 40, "rest_stop": "price_paid"}}` {
		t.Errorf("it says it changed %s", got)
	}
	if got := text(after.Get("changes")); got != `{"first_target_percent": 4, "first_share_percent": 40}` {
		t.Errorf("made again from its page, it would change %s", got)
	}
	if on.Has("assumed") && len(on.Objects("assumed")) > 0 || text(on.Get("own_rules")) != `["two_parts"]` {
		t.Errorf("%s, %s", text(on.Get("own_rules")), text(on.Get("assumed")))
	}
	if one, two := runs.ConfigurationOf(sized), runs.ConfigurationOf(on.Text("id")); one == "" || one == two {
		t.Errorf("configurations %q and %q", one, two)
	}

	off, err := runs.Switched(finished(t, runs, on), TwoParts, nil, By{})
	if err != nil {
		t.Fatal(err)
	}
	after, back := madeOf(t, runs, off.Text("id"))
	if text(after.Get("changes")) != "{}" || after.In(switchedKey).Get("as") != SwitchedOff || off.Has("own_rules") {
		t.Errorf("%s", text(after))
	}
	if got := after.In(switchedKey).In("values").Get("first_target_percent"); got != int64(4) {
		t.Errorf("what it took off is said to be %v", got)
	}
	if runs.ConfigurationOf(off.Text("id")) != runs.ConfigurationOf(sized) {
		t.Errorf("without the rule again it is not the run it began with:\n%s\n%s", text(base), text(back))
	}
	if made.Has("limit_reference") || back.Has("first_target_percent") {
		t.Error("a rule that is off is written in its settings")
	}
}

// The two rules are independent: a twin switches one and leaves the other as the run has it.
func TestATwinLeavesTheOtherRuleAsItIs(t *testing.T) {
	runs := theRuns(t, 10, map[string]string{sized: ""})
	parts, err := runs.Switched(sized, TwoParts, pyjson.Obj("first_target_percent", 4), By{})
	if err != nil {
		t.Fatal(err)
	}
	both, err := runs.Switched(finished(t, runs, parts), Limit, pyjson.Obj("limit_percent", 0.5), By{})
	if err != nil {
		t.Fatal(err)
	}
	if text(both.Get("own_rules")) != `["two_parts", "limit"]` || len(both.Objects("assumed")) != 1 {
		t.Errorf("%s, %s", text(both.Get("own_rules")), text(both.Get("assumed")))
	}
	_, made := madeOf(t, runs, both.Text("id"))
	if made.Get("limit_reference") != "ask" || made.Get("first_target_percent") != int64(4) {
		t.Errorf("%s", text(made))
	}
	harsher, err := runs.Switched(finished(t, runs, both), Limit, pyjson.Obj("limit_paid", "limit"), By{})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := madeOf(t, runs, harsher.Text("id"))
	if request.In(switchedKey).Get("as") != Harsher || request.Get("name") != "Paid at the limit: With a limit: In two parts: Cross" {
		t.Errorf("%s", text(request))
	}
	if _, err := runs.Switched(finished(t, runs, harsher), Limit, pyjson.Obj("limit_paid", "limit"), By{}); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("a harsher one of the harshest: %v", err)
	}
	if twins, err := runs.Twins(sized); err != nil || !slices.Equal(twins, []string{parts.Text("id")}) {
		t.Errorf("the twins of the first are %v, %v", twins, err)
	}
}

func TestWhatATwinCannotBeAskedFor(t *testing.T) {
	const twin, limited = "20261201-080000-bbbbbb", "20261201-080000-cccccc"
	runs := theRuns(t, 10, map[string]string{sized: "", twin: `, "decomposes": "` + sized + `"`, limited: ""})
	if err := write(folder(filepath.Join(runs.runsRoot(), limited)).file(settingsFile),
		pyjson.Obj("settings", pyjson.Obj("limit_reference", "ask", "limit_percent", 1), "changed", pyjson.Obj())); err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		run   string
		rule  OwnRule
		asked *pyjson.Object
		kind  refuse.Kind
		said  string
	}{
		{sized, TwoParts, pyjson.Obj(), refuse.Invalid, "at which gain"},
		{sized, TwoParts, pyjson.Obj("first_target_percent", 4, "stoploss_percent", -5), refuse.Invalid, "stoploss_percent is no setting of this rule"},
		{sized, TwoParts, pyjson.Obj("first_target_percent", 4, "first_share_percent", 100), refuse.Invalid, ""},
		{sized, Limit, pyjson.Obj("limit_wait_seconds", 20), refuse.Invalid, "how far over its reference"},
		{sized, "trailing", pyjson.Obj("limit_wait_seconds", 20), refuse.Invalid, "two_parts or limit"},
		{limited, Limit, pyjson.Obj("limit_percent", 2), refuse.NotPossible, "with a sweep"},
		{twin, Limit, pyjson.Obj("limit_percent", 2), refuse.NotPossible, "day's caps"},
	} {
		if _, err := runs.Switched(one.run, one.rule, one.asked, By{}); !refuse.Is(err, one.kind) || !strings.Contains(err.Error(), one.said) {
			t.Errorf("%s with %s: %v", one.rule, text(one.asked), err)
		}
	}
	if len(runs.IDs(Filter{})) != 3 {
		t.Error("one was made all the same")
	}
}

// Live trades set beside a run whose rule WATA has not would be judged against exits, or entries, that they never had.
func TestARunWithARuleOfItsOwnIsNoReference(t *testing.T) {
	runs := theRuns(t, 10, map[string]string{sized: ""})
	if _, err := runs.SetReference(sized); err != nil {
		t.Fatal(err)
	}
	limited, err := runs.Switched(sized, Limit, pyjson.Obj("limit_percent", 0), By{})
	if err != nil {
		t.Fatal(err)
	}
	id := finished(t, runs, limited)
	if _, err := runs.SetReference(id); !refuse.Is(err, refuse.NotPossible) || !strings.Contains(err.Error(), "WATA does not buy with a limit") {
		t.Errorf("a reference: %v", err)
	}
	if runs.References().Text("0123456789ab") != sized {
		t.Error("the reference was changed")
	}
	if err := runs.Untradable(id, "backtest"); err == nil {
		t.Error("it can be set beside live trades")
	}
}

func TestAskingForALimitSaysWhichAndASweepOfARuleNeedsIt(t *testing.T) {
	runs := theRuns(t, 10, nil)
	live, err := runs.Live(nil)
	if err != nil {
		t.Fatal(err)
	}
	axes := func(names ...string) any {
		all := []any{}
		for _, name := range names {
			all = append(all, pyjson.Obj("name", name))
		}
		return pyjson.Obj("axes", all)
	}
	for _, one := range []struct {
		changes *pyjson.Object
		trials  any
		wrong   string
	}{
		{pyjson.Obj(), nil, ""},
		{pyjson.Obj("limit_reference", "ask"), nil, "how far over"},
		{pyjson.Obj("limit_reference", "ask", "limit_percent", 0), nil, ""},
		{pyjson.Obj("limit_reference", "ask"), axes("limit_percent", "limit_wait_seconds"), ""},
		{pyjson.Obj(), axes("limit_wait_seconds"), "set limit_reference"},
		{pyjson.Obj(), axes("first_share_percent"), "set first_target_percent"},
		{pyjson.Obj(), axes("first_target_percent", "first_share_percent"), ""},
		{pyjson.Obj("first_target_percent", 4), axes("rest_stop_percent"), ""},
	} {
		trading, _, err := live.With(one.changes)
		if err != nil {
			t.Fatal(err)
		}
		err = checkOwnRules(&trading, one.changes, one.trials)
		if (err == nil) != (one.wrong == "") || err != nil && !strings.Contains(err.Error(), one.wrong) {
			t.Errorf("%s swept %s: %v", text(one.changes), text(one.trials), err)
		}
	}
}
