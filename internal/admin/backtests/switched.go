package backtests

import (
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules/entrylimit"
)

// OwnRule is a rule that only a backtest has: WATA trades without it. A run made with one is a strategy that nothing live
// can be judged against.
type OwnRule string

// The two of them.
const (
	TwoParts OwnRule = "two_parts" // the exits: a first part sold at a first target
	Limit    OwnRule = "limit"     // the entries: bought at a price or better
)

// OwnRules are both.
var OwnRules = []OwnRule{TwoParts, Limit}

// Said is what the rule does, after "WATA does not" and "This run".
func (o OwnRule) Said() string {
	if o == TwoParts {
		return "sell a position in two parts"
	}
	return "buy with a limit"
}

// Settings are those of a rule, the first being the one that switches it on.
func (o OwnRule) Settings() []string {
	if o == TwoParts {
		return []string{"first_target_percent", "first_share_percent", "rest_stop", "rest_stop_percent"}
	}
	return []string{"limit_reference", "limit_percent", "limit_wait_seconds", "limit_unfilled", "limit_paid"}
}

// off are the settings that switch it off.
func (o OwnRule) off() *pyjson.Object {
	if o == TwoParts {
		return pyjson.Obj("first_target_percent", 0)
	}
	return pyjson.Obj("limit_reference", entrylimit.Off)
}

func (o OwnRule) on(trading *settings.Settings) bool {
	if o == TwoParts {
		return trading.FirstTarget.Float() > 0
	}
	return trading.LimitReference != entrylimit.Off
}

// OwnRulesOf are the rules of its own that a run has on, by the settings it was made with: they are written there only while
// they are. A sweep that tries them has them on too.
func OwnRulesOf(request, made *pyjson.Object) []OwnRule {
	found := []OwnRule{}
	for _, rule := range OwnRules {
		swept := slices.ContainsFunc(request.In("sweep").Objects("axes"), func(axis *pyjson.Object) bool {
			return slices.Contains(rule.Settings(), axis.Text("name"))
		})
		if swept || made.Has(rule.Settings()[0]) {
			found = append(found, rule)
		}
	}
	return found
}

func namesOf(owned []OwnRule) []any {
	found := make([]any, len(owned))
	for i, rule := range owned {
		found[i] = string(rule)
	}
	return found
}

// assumedOf are the models that a run with these rules rests on.
func assumedOf(owned []OwnRule) []assumed.Model {
	if slices.Contains(owned, Limit) {
		return []assumed.Model{assumed.LimitFill}
	}
	return nil
}

// untradable refuses what a run with a rule of its own is wanted for beside WATA's own trades.
func untradable(owned []OwnRule, what string) error {
	if len(owned) == 0 {
		return nil
	}
	return refuse.NotPossiblef("WATA does not %s: a run that does is no %s, its trades are not those WATA would make. "+
		"Its twin without the rule can be one", owned[0].Said(), what)
}

// Untradable refuses a run as what WATA's own trades are set beside: a reference, or a rule's backtest.
func (r *Runs) Untradable(id, what string) error {
	run, err := r.folder(id)
	if err != nil {
		return err
	}
	return untradable(r.identityOf(run).rules, what)
}

// What a twin is beside the run it comes from.
const (
	SwitchedOn  = "on"
	SwitchedOff = "off"
	// Harsher is a run whose limit was paid at the live price, made again with every purchase paid at its limit.
	Harsher = "harsher"
)

// switches says what a twin of a run changes: the rule put on with the settings asked, taken off when the run has it, or
// paid at the limit itself.
func (o OwnRule) switches(trading *settings.Settings, asked *pyjson.Object) (as string, changes *pyjson.Object, err error) {
	for name := range asked.Keys() {
		if !slices.Contains(o.Settings(), name) {
			return "", nil, refuse.Invalidf("%s is no setting of this rule: %s", name, strings.Join(o.Settings(), ", "))
		}
	}
	if o.on(trading) {
		if asked.Len() == 0 {
			return SwitchedOff, o.off(), nil
		}
		if o == Limit && asked.Len() == 1 && asked.Get("limit_paid") == entrylimit.AtLimit && trading.LimitPaid != entrylimit.AtLimit {
			return Harsher, asked, nil
		}
		return "", nil, refuse.NotPossiblef("This run has the rule on: asked without settings, its twin is the run without it. " +
			"Other values of it are tried with a sweep, or as the run's neighbours")
	}
	changes = asked.Clone()
	if o == TwoParts {
		if target, _ := pyjson.Real(asked.Get("first_target_percent")); target <= 0 {
			return "", nil, refuse.Invalidf("Say at which gain the first part is sold (first_target_percent)")
		}
	} else {
		if asked.Get("limit_percent") == nil {
			return "", nil, errNoLimit
		}
		if reference := asked.Get("limit_reference"); reference == nil || reference == entrylimit.Off {
			changes.Set("limit_reference", entrylimit.OnAsk)
		}
	}
	return SwitchedOn, changes, nil
}

var errNoLimit = refuse.Invalidf("Say how far over its reference the limit is, in percent (limit_percent; 0 is the reference itself, " +
	"under 0 waits for the price to come back)")

// checkOwnRules refuses settings that ask for a rule without its value, or that change or sweep a rule that is off.
func checkOwnRules(trading *settings.Settings, changes *pyjson.Object, trials any) error {
	var swept []string
	if tried, is := trials.(*pyjson.Object); is {
		for _, axis := range tried.Objects("axes") {
			swept = append(swept, axis.Text("name"))
		}
	}
	limited := Limit.on(trading) || slices.Contains(swept, "limit_reference")
	if limited && !changes.Has("limit_percent") && !slices.Contains(swept, "limit_percent") {
		return errNoLimit
	}
	for _, rule := range OwnRules {
		names := rule.Settings()
		if rule.on(trading) || slices.Contains(swept, names[0]) {
			continue
		}
		for _, name := range swept {
			if slices.Contains(names, name) {
				return refuse.Invalidf("%s says nothing while its rule is off: set %s", name, names[0])
			}
		}
	}
	return nil
}

// Switched makes a finished run again on the same days and signals with one rule of its own switched, its entries at random as
// they were: its twin, a strategy of its own, that says what the rule changes. The other rule stays as the run has it.
func (r *Runs) Switched(id string, rule OwnRule, asked *pyjson.Object, by By) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if !slices.Contains(OwnRules, rule) {
		return nil, refuse.Invalidf("A rule to switch is two_parts or limit")
	}
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	from, request, file, err := r.asks(id)
	if err != nil {
		return nil, err
	}
	if err := from.madeByItself(request, "made again with and without a rule"); err != nil {
		return nil, err
	}
	if pyjson.Truthy(request.Get("decomposes")) {
		return nil, refuse.NotPossiblef("This run was made without the day's caps to take another apart: ask for the twin of that one")
	}
	trading, err := settings.Read(file.In("settings"))
	if err != nil {
		return nil, err
	}
	as, changes, err := rule.switches(&trading, asked)
	if err != nil {
		return nil, err
	}
	made, _, err := trading.With(changes)
	if err != nil {
		return nil, invalid(err)
	}
	// A rule that is off is written nowhere: the files are those the run would have had without it.
	switched := without(file.In("changed"), rule)
	asking := without(request.In("changes"), rule)
	if as != SwitchedOff {
		switched, asking = merged(file.In("changed"), changes), merged(request.In("changes"), changes)
	}
	run := &draft{
		from: from, whole: true, journal: read(from.file(journalFile)),
		settings: file.Clone().Set("settings", made.Object()).Set("changed", switched),
		request: derived(request, "from_sweep").Set("name", nameOf(twinName(rule, as), request, id)).Set("asked_at", r.stamp()).
			Set("changes", asking).Set(switchedOfKey, id).
			Set(switchedKey, pyjson.Obj("rule", string(rule), "as", as, "values", valuesOf(rule, made.Object(), trading.Object()))),
	}
	by.on(run.request)
	return r.queue(run)
}

func without(kept *pyjson.Object, rule OwnRule) *pyjson.Object {
	kept = kept.Clone()
	for _, name := range rule.Settings() {
		kept.Delete(name)
	}
	return kept
}

// valuesOf are the rule's settings in the twin that has it on, or in the run that had it.
func valuesOf(rule OwnRule, made, before *pyjson.Object) *pyjson.Object {
	of := made
	if !of.Has(rule.Settings()[0]) {
		of = before
	}
	found := &pyjson.Object{}
	for _, name := range rule.Settings() {
		if value, has := of.Get(name), of.Has(name); has {
			found.Set(name, value)
		}
	}
	return found
}

func twinName(rule OwnRule, as string) string {
	switch {
	case as == Harsher:
		return "Paid at the limit"
	case rule == TwoParts && as == SwitchedOn:
		return "In two parts"
	case rule == TwoParts:
		return "Sold whole"
	case as == SwitchedOn:
		return "With a limit"
	}
	return "Without a limit"
}

// SwitchedTries is how many tries of its family a twin counts for: paid at the limit, it chooses nothing.
func SwitchedTries(run *pyjson.Object) int64 {
	if run.In("request").In(switchedKey).Get("as") == Harsher {
		return 0
	}
	return 1
}

// SwitchedNote is what the experiment journal says of a twin.
func SwitchedNote(run *pyjson.Object) string {
	request := run.In("request")
	switched := request.In(switchedKey)
	return twinName(OwnRule(switched.Text("rule")), switched.Text("as")) + ": " + request.Text(switchedOfKey)
}

// Twins are the runs made of one with a rule switched, the newest first: those of the run itself, as it was first made or made
// again since.
func (r *Runs) Twins(id string) ([]string, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	first, found := r.firstMade(run.id()), []string{}
	for _, other := range r.newest() {
		if of := other.request().Text(switchedOfKey); of != "" && r.firstMade(of) == first {
			found = append(found, other.id())
		}
	}
	return found, nil
}

// SwitchedOf is the run a twin was made from, on the newest code it was made with; "" for a run that is no twin, or once
// that one is gone.
func (r *Runs) SwitchedOf(id string) (string, error) {
	run, err := r.folder(id)
	if err != nil {
		return "", err
	}
	of := run.request().Text(switchedOfKey)
	if of == "" {
		return "", nil
	}
	newest := r.NewestOf(of)
	if _, err := r.folder(newest); err != nil {
		return "", nil //nolint:nilerr // it is gone: nothing is left to set the twin beside
	}
	return newest, nil
}
