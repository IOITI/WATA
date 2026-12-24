// Package proposals is what the AI agent proposes, and what becomes of it when the operator applies it.
//
// A proposal writes nothing but itself (proposals.json of its conversation):
//   - a new version of one of the operator's scripts, an indicator or a strategy, from one of Claude's own scripts that
//     pine_save saved (it compiled). A library never: Claude cannot keep a copy under its name, which only one script
//     holds;
//   - a change to one of the operator's signal rules that is not live: the version of its script it runs, the values of
//     inputs, its days of history;
//   - a change to settings of config.json that a backtest reads, resting on finished runs;
//   - a new script of the operator's, an indicator or a strategy, from one of Claude's own;
//   - a new signal rule of the operator's, in shadow or off (never live), running one of their scripts (or the new
//     script proposed before it), resting on runs;
//   - an action on live trading (admin.ai_agent.action_proposals).
//
// Applying is the operator's click, through the stores' own checks: the script's version the change was made on, the
// rules' revision, and a rule live by the moment it is applied is refused. A version saved this way says Claude wrote it;
// the script stays the operator's. Neither is an audited action, as the same saves made by hand are not.
//
// Settings are saved by the agent's route with the Configuration editor, audited as that page's saves are: this package
// never reaches the editor, it only says what to write. An action is applied by the page's own route, as the operator's
// click there would: nothing here acts, and nothing here sets a rule's mode.
package proposals

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// What a proposal is, and what became of it.
const (
	Proposed  = "proposed"
	Applied   = "applied"
	Dismissed = "dismissed"

	Script    = "script"
	Rule      = "rule"
	Settings  = "settings"
	NewScript = "new_script"
	NewRule   = "new_rule"
	Action    = "action"
)

// The actions on live trading that may be proposed, each applied by the page's own route.
const (
	Pause    = "pause_entries"
	Resume   = "resume_entries"
	Close    = "close_position"
	Restart  = "restart"
	RuleLive = "rule_live"
	RuleOut  = "rule_out_of_live"
)

var actions = []string{Pause, Resume, Close, Restart, RuleLive, RuleOut}

const (
	// FreshMinutes is how long an action proposed may still be applied from its card: past it, the situation may have
	// changed.
	FreshMinutes = 30

	claude         = "claude"
	maxTitle       = 160
	maxRationale   = 4000
	maxName        = 80
	maxDescription = 500

	// A new rule rests on runs of its script too: its week in shadow comes after them, not instead.
	newRuleRuns = "Name the finished runs it rests on: backtests of its script on its asset and bars (backtest_start " +
		"with source.kind pine)"
	restsOn = "Name the finished runs the change rests on (backtest_start with the changes)"
)

// Read by a backtest from config.json, but said in words rather than proposed: whether the window around US releases is
// on and its events (a rule added or removed, a list), the timezone of the hours (its absence means the trading one), and
// the TA engine's days (every rule's engine day moves).
var saidInWords = []string{
	"market_timezone", "news_window", "news_fomc", "news_cpi", "news_nfp", "news_pce", "news_ppi", "news_retail",
	"news_gdp", "news_jolts", "history_days", "restart_time",
}

// Store is where the conversations keep their proposals and journals.
type Store interface {
	Proposals(conversation string) (*pyjson.Object, error)
	WriteProposals(conversation string, proposals *pyjson.Object) error
	AddArtefact(value *pyjson.Object) error
	Append(conversation, journal string, value *pyjson.Object) error
}

// Backtests are what a change of settings, and a new rule, rest on.
type Backtests interface {
	// LiveSettings are the settings of config.json now; refused (refuse.NotPossible) when it cannot be read.
	LiveSettings() (settings.Settings, error)
	// Get is a run as its page reads it, refused (refuse.NotFound) when there is none.
	Get(run string) (*pyjson.Object, error)
}

// Origins says where scripts came from: a new script keeps its draft's.
type Origins interface {
	Carry(from, to string) error
}

// Proposals makes, applies and dismisses them.
type Proposals struct {
	Store   Store
	Scripts *pine.Scripts
	Rules   *rulehistory.Store
	// Backtests is nil while backtests are switched off, Origins when nothing keeps where scripts came from.
	Backtests Backtests
	Origins   Origins
	Now       func() time.Time

	// lock holds the reading and the writing of proposals.json as one.
	lock sync.Mutex
}

// Refused is a proposal the agent may not make, said in a sentence for it.
type Refused struct{ Said string }

func (r *Refused) Error() string { return r.Said }

func refusedf(said string) error { return &Refused{said} }

// words is an error of a store's, as the sentence a refusal gives the agent.
func words(err error) error { return refusedf(err.Error()) }

var proposalID = regexp.MustCompile(`^p[0-9a-f]{8}\n?$`)

func (p *Proposals) stamp(after time.Duration) string {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	return now().Add(after).UTC().Format("2006-01-02T15:04:05Z")
}

// text is a value given as text that says something, stripped and cut.
func text(value any, what string, limit int) (string, error) {
	given, is := value.(string)
	if !is || pytext.Strip(given) == "" {
		return "", refusedf(what + " is needed")
	}
	return pytext.Head(pytext.Strip(given), limit), nil
}

func (p *Proposals) recorded(conversation string, proposal *pyjson.Object) (*pyjson.Object, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	all, err := p.Store.Proposals(conversation)
	if err != nil {
		return nil, err
	}
	all.Set(proposal.Text("id"), proposal)
	if err := p.Store.WriteProposals(conversation, all); err != nil {
		return nil, err
	}
	return proposal, p.Store.AddArtefact(pyjson.Obj("at", proposal.Get("created_at"), "kind", "proposal",
		"conversation", conversation, "id", proposal.Get("id"), "proposal", proposal.Get("kind"),
		"title", proposal.Get("title")))
}

func (p *Proposals) begun(kind string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	title, err := text(arguments.Get("title"), "A title", maxTitle)
	if err != nil {
		return nil, err
	}
	rationale, err := text(arguments.Get("rationale"), "A rationale", maxRationale)
	if err != nil {
		return nil, err
	}
	var id [4]byte
	_, _ = rand.Read(id[:]) // it cannot fail
	return pyjson.Obj("id", "p"+hex.EncodeToString(id[:]), "kind", kind, "request", request, "created_at", p.stamp(0),
		"status", Proposed, "title", title, "rationale", rationale), nil
}

// version is the number of a version as the store takes one: a whole number written as one. Anything else names none,
// which the store refuses in its own words (2.0, which the schema takes for a whole number, names none either).
func version(value any) int {
	number, is := pyjson.Whole(value)
	if flag, isBool := value.(bool); isBool && flag {
		return 1
	}
	if !is {
		return 0
	}
	return int(number)
}

// source is the source of a version of a script, named by an argument.
func (p *Proposals) source(script string, number any) (string, error) {
	if !pyjson.IsInt(number) {
		return "", refusedf("No version " + pytext.ReprOf(number))
	}
	source, err := p.Scripts.Source(script, version(number))
	if errors.Is(err, pine.ErrNotFound) {
		return "", words(err)
	}
	return source, err
}

// script is one of the scripts, refused in the store's words when there is none.
func (p *Proposals) script(id string) (pine.Script, error) {
	script, err := p.Scripts.Script(id)
	if errors.Is(err, pine.ErrNotFound) {
		return script, words(err)
	}
	return script, err
}

func named(script pine.Script) string { return pytext.Repr(script.Name) }

// ForScript proposes a new version of one of the operator's scripts, made from one of the agent's own.
func (p *Proposals) ForScript(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	target, err := p.script(arguments.Text("script_id"))
	if err != nil {
		return nil, err
	}
	draft, err := p.script(arguments.Text("from_script_id"))
	if err != nil {
		return nil, err
	}
	source, err := p.source(arguments.Text("from_script_id"), arguments.Get("from_version"))
	if err != nil {
		return nil, err
	}
	switch {
	case target.MadeBy == claude:
		return nil, refusedf(named(target) + " is one of your own scripts: save the change with pine_save")
	case target.Kind == pine.Library:
		return nil, refusedf(named(target) + " is a library, which only the operator changes: say what you would " +
			"change in it")
	case draft.MadeBy != claude:
		return nil, refusedf("The change comes from one of your own scripts, saved with pine_save")
	case !pyjson.Equal(arguments.Get("base_version"), target.Version):
		return nil, refusedf(named(target) + " is at version " + pytext.Str(target.Version) + ", not " +
			pytext.Str(arguments.Get("base_version")) + ": make the change on it")
	case source == target.Source:
		return nil, refusedf("Version " + pytext.Str(arguments.Get("from_version")) + " of " + named(draft) + " is " +
			named(target) + " as it is: nothing to propose")
	}
	proposal, err := p.begun(Script, request, arguments)
	if err != nil {
		return nil, err
	}
	proposal.Set("script", pyjson.Obj("id", target.ID, "name", target.Name, "base_version", target.Version))
	proposal.Set("draft", pyjson.Obj("id", draft.ID, "name", draft.Name, "version", arguments.Get("from_version")))
	proposal.Set("lines", linesChanged(target.Source, source))
	return p.recorded(conversation, proposal)
}

func linesChanged(before, after string) *pyjson.Object {
	added, removed := 0, 0
	for _, line := range pytext.Diff(pytext.SplitLines(before), pytext.SplitLines(after), "", "", 0) {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			added++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			removed++
		}
	}
	return pyjson.Obj("added", added, "removed", removed)
}

// kept is a rule as rules.json has it, refused when there is none of that id.
func kept(loaded pine.Loaded, id any) (*pyjson.Object, error) {
	given, is := id.(string)
	if !is {
		return nil, refuse.NotFoundf("%s", "No rule "+pytext.ReprOf(id))
	}
	rule, err := loaded.Find(given)
	if err != nil {
		return nil, &refuse.Error{Kind: refuse.NotFound, Said: err.Error(), Cause: err}
	}
	return rule.Kept, nil
}

// librariesMoved are the libraries a re-pin moves to their current versions: a rule runs them as they are then.
func librariesMoved(before, after []*pyjson.Object) []any {
	versions := map[string]any{}
	for _, entry := range before {
		versions[entry.Text("name")] = entry.Get("version")
	}
	moved := []any{}
	for _, entry := range after {
		was := versions[entry.Text("name")]
		if !pyjson.Equal(was, entry.Get("version")) {
			moved = append(moved, pyjson.Obj("name", entry.Get("name"), "before", was, "after", entry.Get("version")))
		}
	}
	return moved
}

func pins(libraries []pine.Pin) []*pyjson.Object {
	found := make([]*pyjson.Object, len(libraries))
	for i, one := range libraries {
		found[i] = one.Object()
	}
	return found
}

// proposalOf is a proposal of this conversation named by an argument, nil when there is none.
func (p *Proposals) proposalOf(conversation string, id any) (*pyjson.Object, error) {
	all, err := p.Store.Proposals(conversation)
	if err != nil {
		return nil, err
	}
	name, _ := id.(string)
	found, _ := all.Get(name).(*pyjson.Object)
	return found, nil
}

// ForRule proposes a change to one of the operator's signal rules that is not live.
func (p *Proposals) ForRule(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, err
	}
	rule, err := kept(loaded, arguments.Get("rule_id"))
	if err != nil {
		return nil, words(err)
	}
	if pine.Mode(rule.Text("mode")) == pine.Live {
		return nil, refusedf(pytext.ReprOf(rule.Get("name")) + " is live: changing it is the operator's alone. Say " +
			"what you would change, and why")
	}
	asked, after := arguments.Get("script_version"), arguments.Get("after_proposal")
	if asked != nil && pyjson.Truthy(after) {
		return nil, refusedf("Either a version of its script or a proposal of yours, not both")
	}
	script := object(rule, "script")
	changes := &pyjson.Object{}
	if asked != nil {
		_, libraries, err := p.Rules.Pin(script.Text("id"), version(asked))
		if err != nil {
			return nil, words(err)
		}
		changes.Set("script_version", asked)
		changes.Set("libraries", librariesMoved(rule.Objects("libraries"), pins(libraries)))
	}
	if pyjson.Truthy(after) {
		first, err := p.proposalOf(conversation, after)
		if err != nil {
			return nil, err
		}
		if first == nil || first.Text("kind") != Script || !pyjson.Equal(object(first, "script").Get("id"), script.Get("id")) {
			return nil, refusedf("after_proposal is one of your proposals of a new version of the rule's own script")
		}
		changes.Set("after_proposal", first.Get("id"))
	}
	if inputs := arguments.Objects("inputs"); len(inputs) > 0 {
		known := map[string]*pyjson.Object{}
		for _, entry := range rule.Objects("inputs") {
			known[entry.Text("id")] = entry
		}
		changed := []any{}
		for _, entry := range inputs {
			before := known[entry.Text("id")]
			if before == nil {
				before = &pyjson.Object{}
			}
			changed = append(changed, pyjson.Obj("id", entry.Get("id"), "title", before.Get("title"),
				"before", before.Get("value"), "after", entry.Get("value")))
		}
		changes.Set("inputs", changed)
	}
	if arguments.Has("history_days") {
		changes.Set("history_days", pyjson.Obj("before", rule.Get("history_days"), "after", arguments.Get("history_days")))
	}
	if changes.Len() == 0 {
		return nil, refusedf("Nothing to change: a script version, inputs or history days")
	}
	proposal, err := p.begun(Rule, request, arguments)
	if err != nil {
		return nil, err
	}
	proposal.Set("rule", pyjson.Obj("id", rule.Get("id"), "name", rule.Get("name"), "mode", rule.Get("mode"),
		"script_id", script.Get("id"), "script_version", script.Get("version")))
	proposal.Set("changes", changes)
	return p.recorded(conversation, proposal)
}

// object is what stands under a key, an empty object when nothing that is one does.
func object(in *pyjson.Object, key string) *pyjson.Object {
	if found, is := in.Get(key).(*pyjson.Object); is {
		return found
	}
	return &pyjson.Object{}
}

// ForSettings proposes new values of settings of config.json that a backtest reads, each checked as a run checks it and
// as config.json's catalog bounds it, resting on finished runs. A value that is the live one already is left out ("same"
// says which).
func (p *Proposals) ForSettings(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	if p.Backtests == nil {
		return nil, refusedf("Backtests are switched off: a change of settings rests on runs, so say it in words")
	}
	asked := &pyjson.Object{}
	var names []string
	for _, change := range arguments.Objects("changes") {
		name := change.Text("setting")
		names = append(names, name)
		asked.Set(name, change.Get("value"))
	}
	if len(names) == 0 {
		return nil, refusedf("Nothing to change: name each setting (backtest_options) and its value")
	}
	if asked.Len() != len(names) {
		return nil, refusedf("Name each setting once")
	}
	live, err := p.Backtests.LiveSettings()
	if refuse.Is(err, refuse.NotPossible) {
		return nil, words(err)
	} else if err != nil {
		return nil, err
	}
	for _, name := range names {
		field, known := settings.FieldOf(name)
		switch {
		case !known:
			return nil, refusedf(pytext.Repr(name) + " is not a setting of backtest_options")
		case field.Source == "":
			return nil, refusedf("'" + field.Label + "' is the backtest's own, not in config.json: nothing to propose")
		case slices.Contains(saidInWords, name):
			return nil, refusedf("'" + field.Label + "' is the operator's to change in Configuration: say what you " +
				"would set it to, and why")
		case strings.HasPrefix(name, "news_") && !pyjson.Truthy(live.Value("news_window")):
			return nil, refusedf("The window around US releases is off in config.json: say in words whether it should " +
				"be on, and with which minutes")
		}
	}
	_, changes, err := live.With(asked)
	if err != nil {
		return nil, words(err)
	}
	if changes.Kept.Len() == 0 {
		return nil, refusedf("Each value is the live one already: nothing to propose")
	}
	kept := []any{}
	for name, value := range changes.Kept.All() {
		field, _ := settings.FieldOf(name)
		path := catalog.PathOf(field.Source)
		param := catalog.Lookup(path)
		if param == nil || param.Access != "editable" {
			return nil, refusedf("'" + field.Label + "' is not changed from the admin: say it in words")
		}
		if refused := param.OutOfBounds(value); refused != "" {
			return nil, refusedf("'" + field.Label + "' is " + refused)
		}
		kept = append(kept, pyjson.Obj("setting", name, "label", field.Label, "unit", field.Unit, "group", field.Group,
			"path", path, "before", changes.Before.Get(name), "after", value))
	}
	runs, err := p.finishedRuns(arguments.List("runs"), restsOn)
	if err != nil {
		return nil, err
	}
	proposal, err := p.begun(Settings, request, arguments)
	if err != nil {
		return nil, err
	}
	same := []any{}
	for _, name := range names {
		if !changes.Kept.Has(name) {
			same = append(same, name)
		}
	}
	proposal.Set("settings", kept).Set("runs", runs).Set("same", same)
	return p.recorded(conversation, proposal)
}

func (p *Proposals) finishedRuns(ids []any, missing string) ([]any, error) {
	if len(ids) == 0 {
		return nil, refusedf(missing)
	}
	runs := []any{}
	var seen []string
	for _, given := range ids {
		id := pytext.Str(given)
		if slices.Contains(seen, id) {
			continue
		}
		seen = append(seen, id)
		run, err := p.Backtests.Get(id)
		if refuse.Is(err, refuse.NotFound) {
			return nil, refusedf("No run " + id)
		} else if err != nil {
			return nil, err
		}
		if object(run, "status").Text("state") != "done" {
			return nil, refusedf("Run " + id + " is not finished: wait for it (backtest_wait)")
		}
		changes := run.Get("changes")
		if !pyjson.Truthy(changes) {
			changes = &pyjson.Object{}
		}
		runs = append(runs, pyjson.Obj("id", id, "name", run.Get("name"), "kind", run.Get("kind"), "from", run.Get("from"),
			"to", run.Get("to"), "changes", changes, "headline", run.Get("headline")))
	}
	return runs, nil
}

// ForNewScript proposes a new script of the operator's, from one of the agent's own that compiled.
func (p *Proposals) ForNewScript(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	draft, err := p.script(arguments.Text("from_script_id"))
	if err != nil {
		return nil, err
	}
	source, err := p.source(arguments.Text("from_script_id"), arguments.Get("from_version"))
	if err != nil {
		return nil, err
	}
	if draft.MadeBy != claude {
		return nil, refusedf("A new script comes from one of your own, saved with pine_save")
	}
	if draft.Kind == pine.Library {
		return nil, refusedf("A library is the operator's to make: say what it would hold")
	}
	name, err := text(arguments.Get("name"), "A name", maxName)
	if err != nil {
		return nil, err
	}
	name = strings.Join(pytext.Fields(name), " ")
	if slices.ContainsFunc(p.Scripts.All(), func(one pine.Script) bool { return pytext.Fold(one.Name) == pytext.Fold(name) }) {
		return nil, refusedf("A script is named " + pytext.Repr(name) + " already: choose another name")
	}
	proposal, err := p.begun(NewScript, request, arguments)
	if err != nil {
		return nil, err
	}
	proposal.Set("draft", pyjson.Obj("id", draft.ID, "name", draft.Name, "version", arguments.Get("from_version"),
		"kind", string(draft.Kind)))
	proposal.Set("new_script", pyjson.Obj("name", name,
		"description", pytext.Head(pytext.Strip(arguments.Text("description")), maxDescription)))
	proposal.Set("lines", pyjson.Obj("added", len(pytext.SplitLines(source)), "removed", 0))
	return p.recorded(conversation, proposal)
}

// ForAction proposes an action on live trading, as it was seen then: the position (read by the caller, nil when WATA has
// none of that id), the services System restarts, the rule and its mode. The page's own route applies it, never this.
func (p *Proposals) ForAction(conversation string, request int, arguments, position *pyjson.Object) (*pyjson.Object, error) {
	action, _ := arguments.Get("action").(string)
	seen := pyjson.Obj("kind", arguments.Get("action"))
	switch action {
	case Close:
		if position == nil {
			return nil, refusedf("WATA has no position " + pytext.Str(arguments.Get("position_id")))
		}
		if position.Text("position_status") != "Open" {
			return nil, refusedf("Position " + pytext.Str(position.Get("position_id")) + " is not open: nothing to close")
		}
		for _, key := range []string{"position_id", "action", "instrument_name", "execution_time_open"} {
			seen.Set(key, position.Get(key))
		}
	case Restart:
		names := map[string]string{}
		var restartable []string
		for _, service := range catalog.Services() {
			names[service.ID] = service.Name
			restartable = append(restartable, service.ID)
		}
		var services []any
		var taken []string
		unknown := false
		for _, given := range arguments.List("services") {
			id := pytext.Str(given)
			if slices.Contains(taken, id) {
				continue
			}
			taken = append(taken, id)
			name, known := names[id]
			unknown = unknown || !known
			services = append(services, pyjson.Obj("id", id, "name", name))
		}
		if len(services) == 0 || unknown {
			return nil, refusedf("Restart services among " + strings.Join(restartable, ", ") + ": the admin restarts last")
		}
		seen.Set("services", services)
	case RuleLive, RuleOut:
		loaded, err := p.Rules.Load()
		if err != nil {
			return nil, err
		}
		rule, err := kept(loaded, arguments.Get("rule_id"))
		if err != nil {
			return nil, words(err)
		}
		mode := pine.Mode(rule.Text("mode"))
		switch {
		case action == RuleLive && rule.Text("made_by") == claude:
			return nil, refusedf(pytext.ReprOf(rule.Get("name")) + " is one of your own rules: those never go live")
		case action == RuleLive && mode != pine.Shadow:
			return nil, refusedf(pytext.ReprOf(rule.Get("name")) + " is " + pytext.Str(rule.Get("mode")) + ": only a rule " +
				"in shadow goes live, its signals journaled first")
		case action == RuleOut && mode != pine.Live:
			return nil, refusedf(pytext.ReprOf(rule.Get("name")) + " is not live")
		}
		seen.Set("rule", pyjson.Obj("id", rule.Get("id"), "name", rule.Get("name"), "mode", rule.Get("mode"),
			"indice", rule.Get("indice")))
	case Pause, Resume:
	default:
		return nil, refusedf("An action is one of " + strings.Join(actions, ", "))
	}
	proposal, err := p.begun(Action, request, arguments)
	if err != nil {
		return nil, err
	}
	proposal.Set("action", seen).Set("fresh_until", p.stamp(FreshMinutes*time.Minute))
	return p.recorded(conversation, proposal)
}

// assetOf is capital/<EPIC>, as data_assets names it: the asset a rule runs on.
func assetOf(asset any) (*pyjson.Object, error) {
	given := ""
	if pyjson.Truthy(asset) {
		given = pytext.Str(asset)
	}
	provider, key, _ := strings.Cut(given, "/")
	if provider != "capital" || key == "" {
		return nil, refusedf("A rule runs on the bars the Capital.com feed records: asset is capital/<EPIC>")
	}
	return pyjson.Obj("provider", provider, "key", key), nil
}

// barsOf is 1, 5, 45S... (bars of time) or R60 (range bars), as rule_list says them.
func barsOf(given any) (*pyjson.Object, error) {
	text := "1"
	if pyjson.Truthy(given) {
		text = pytext.Str(given)
	}
	text = pytext.Strip(text)
	if !strings.HasPrefix(text, "R") && !strings.HasPrefix(text, "r") {
		return pyjson.Obj("type", "time", "timeframe", text), nil
	}
	ticks, err := ticksOf(text[1:])
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("type", "range", "ticks", ticks), nil
}

// Digits that are no decimal ones (superscripts, circled figures): isdigit takes them and int does not.
var otherDigits = &unicode.RangeTable{R16: []unicode.Range16{
	{0x00b2, 0x00b3, 1}, {0x00b9, 0x00b9, 1}, {0x2070, 0x2070, 1}, {0x2074, 0x2079, 1}, {0x2080, 0x2089, 1},
	{0x2460, 0x2468, 1}, {0x2474, 0x247c, 1}, {0x2488, 0x2490, 1}, {0x24ea, 0x24ea, 1}, {0x24f5, 0x24fd, 1},
	{0x24ff, 0x24ff, 1}, {0x2776, 0x277e, 1}, {0x2780, 0x2788, 1}, {0x278a, 0x2792, 1},
}, LatinOffset: 2}

// ticksOf is int(text) if text.isdigit() else 0, held to more than any rule takes.
func ticksOf(text string) (int, error) {
	for _, r := range text {
		if !unicode.IsDigit(r) && !unicode.Is(otherDigits, r) {
			return 0, nil
		}
	}
	number := 0
	for _, r := range text {
		value, decimal := digit(r)
		if !decimal {
			return 0, &ValueError{"invalid literal for int() with base 10: " + pytext.Repr(text)}
		}
		number = min(number*10+value, 1_000_000_000)
	}
	return number, nil
}

// digit is what a decimal digit of any script is worth: they stand in rows of ten, from a zero.
func digit(r rune) (int, bool) {
	for _, row := range unicode.Nd.R16 {
		if r >= rune(row.Lo) && r <= rune(row.Hi) {
			return int(r-rune(row.Lo)) % 10, true
		}
	}
	for _, row := range unicode.Nd.R32 {
		if r >= rune(row.Lo) && r <= rune(row.Hi) {
			return int(r-rune(row.Lo)) % 10, true
		}
	}
	return 0, false
}

// ValueError is a failure Python does not foresee, which it says by this name.
type ValueError struct{ Said string }

func (e *ValueError) Error() string { return e.Said }

// PythonName is the exception's name, as the loop says it.
func (e *ValueError) PythonName() string { return "ValueError" }

// KeyError is what Python raises on a key that is not there, which it says by this name.
type KeyError struct{ Key string }

func (e *KeyError) Error() string { return pytext.Repr(e.Key) }

// PythonName is the exception's name.
func (e *KeyError) PythonName() string { return "KeyError" }

// pairs are the entries of an object of arguments as a list of {key: name, value: value}.
func pairs(given any, key, value string) []any {
	list := []any{}
	object, _ := given.(*pyjson.Object)
	if object == nil {
		return list
	}
	for name, one := range object.All() {
		list = append(list, pyjson.Obj(key, name, value, one))
	}
	return list
}

func or(arguments *pyjson.Object, key string, fallback any) any {
	if arguments.Has(key) {
		return arguments.Get(key)
	}
	return fallback
}

// checkedRule is what a new rule would be, checked as the rules' store checks one.
func checkedRule(name string, arguments *pyjson.Object) (*pyjson.Object, error) {
	said := func(err error) error {
		if errors.Is(err, pine.ErrInvalid) {
			return words(err)
		}
		return err
	}
	place, err := assetOf(arguments.Get("asset"))
	if err != nil {
		return nil, err
	}
	asset, err := pine.CheckAsset(place)
	if err != nil {
		return nil, said(err)
	}
	given, err := barsOf(arguments.Get("bars"))
	if err != nil {
		return nil, err
	}
	bars, err := pine.CheckBars(given)
	if err != nil {
		return nil, said(err)
	}
	inputs, err := pine.CheckInputs(pairs(arguments.Get("inputs"), "id", "value"))
	if err != nil {
		return nil, said(err)
	}
	alerts, err := pine.CheckAlerts(pairs(arguments.Get("alerts"), "title", "action"))
	if err != nil {
		return nil, said(err)
	}
	written := []any{}
	for _, input := range inputs {
		written = append(written, input.Object())
	}
	mapped := []any{}
	for _, alert := range alerts {
		mapped = append(mapped, alert.Object())
	}
	fields := pyjson.Obj("name", name, "asset", asset.Object(), "side", or(arguments, "side", "bid"),
		"bars", bars.Object(), "inputs", written, "alerts", mapped,
		"alert_calls", or(arguments, "alert_calls", "ignore"), "confidence_plot", nil, "indice", arguments.Get("indice"))
	days, err := pine.CheckHistoryDays(arguments.Get("history_days"))
	if err != nil {
		return nil, said(err)
	}
	if days != nil {
		fields.Set("history_days", *days)
	}
	if side := fields.Text("side"); side != "bid" && side != "ask" {
		return nil, refusedf("The side is bid or ask")
	}
	if fields.Text("alert_calls") != "message" &&
		!slices.ContainsFunc(alerts, func(one pine.Mapping) bool { return one.Action != pine.Ignore }) {
		return nil, refusedf("None of its alerts makes a signal: map a title to long, short or close-position")
	}
	return fields, nil
}

// ForNewRule proposes a new signal rule of the operator's, in shadow or off, resting on runs made from it. Never live.
func (p *Proposals) ForNewRule(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, err
	}
	name, err := text(arguments.Get("name"), "A name", maxTitle)
	if err != nil {
		return nil, err
	}
	name = strings.Join(pytext.Fields(name), " ")
	if slices.ContainsFunc(loaded.Rules, func(rule pine.Rule) bool {
		return pytext.Fold(rule.Kept.Text("name")) == pytext.Fold(name)
	}) {
		return nil, refusedf("A rule is named " + pytext.Repr(name) + " already: choose another name")
	}
	mode := or(arguments, "mode", string(pine.Shadow))
	if mode != string(pine.Shadow) && mode != string(pine.Off) {
		return nil, refusedf("A new rule is in shadow or off: going live is the operator's, once it is ready")
	}
	var script *pyjson.Object
	if after := arguments.Get("after_proposal"); pyjson.Truthy(after) {
		first, err := p.proposalOf(conversation, after)
		if err != nil {
			return nil, err
		}
		if first == nil || first.Text("kind") != NewScript {
			return nil, refusedf("after_proposal is one of your proposals of a new script")
		}
		script = pyjson.Obj("after_proposal", first.Get("id"), "name", object(first, "new_script").Get("name"), "version", 1)
	} else {
		target, err := p.script(arguments.Text("script_id"))
		if err != nil {
			return nil, err
		}
		if target.MadeBy == claude {
			return nil, refusedf(named(target) + " is one of your own scripts: propose it as the operator's first " +
				"(propose_new_script), then this rule after it (after_proposal)")
		}
		if target.Kind == pine.Library {
			return nil, refusedf(named(target) + " is a library: a rule runs an indicator or a strategy")
		}
		var number any = target.Version
		if asked := arguments.Get("script_version"); pyjson.Truthy(asked) {
			number = asked
		}
		if _, _, err := p.Rules.Pin(target.ID, version(number)); err != nil {
			return nil, words(err)
		}
		script = pyjson.Obj("id", target.ID, "name", target.Name, "version", number)
	}
	fields, err := checkedRule(name, arguments)
	if err != nil {
		return nil, err
	}
	runs := []any{}
	if p.Backtests != nil {
		if runs, err = p.finishedRuns(arguments.List("runs"), newRuleRuns); err != nil {
			return nil, err
		}
	}
	proposal, err := p.begun(NewRule, request, arguments)
	if err != nil {
		return nil, err
	}
	proposal.Set("new_rule", pyjson.Obj("fields", fields, "script", script, "mode", mode)).Set("runs", runs)
	return p.recorded(conversation, proposal)
}
