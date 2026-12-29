package proposals

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

var _ proposed.Agent = (*Proposals)(nil)

// waiting is every proposal of a conversation and the one of an id, which is still to be settled. The lock is held.
func (p *Proposals) waiting(conversation, id string) (all, one *pyjson.Object, err error) {
	if !proposalID.MatchString(id) {
		return nil, nil, refuse.Invalidf("%s", "No proposal "+pytext.Repr(id))
	}
	if all, err = p.Store.Proposals(conversation); err != nil {
		return nil, nil, err
	}
	one, is := all.Get(id).(*pyjson.Object)
	if !is {
		return nil, nil, refuse.Invalidf("%s", "No proposal "+pytext.Repr(id)+" in this conversation")
	}
	if status := one.Text("status"); status != Proposed {
		return nil, nil, refuse.NotPossiblef("%s", "This proposal was "+status+" already")
	}
	return all, one, nil
}

// settled writes what became of a proposal. The lock is held.
func (p *Proposals) settled(conversation string, all, one *pyjson.Object, status, by string, result *pyjson.Object,
) (*pyjson.Object, error) {
	at := p.stamp(0)
	one.Set("status", status).Set("settled_at", at).Set("settled_by", pyjson.TextOrNull(by))
	var made any
	if result != nil {
		one.Set("result", result)
		made = result
	}
	all.Set(one.Text("id"), one)
	if err := p.Store.WriteProposals(conversation, all); err != nil {
		return nil, err
	}
	if err := p.Store.Append(conversation, "activity",
		pyjson.Obj("at", at, "event", status, "proposal", one.Get("id"), "result", made)); err != nil {
		return nil, err
	}
	return one, p.Store.AddArtefact(pyjson.Obj("at", at, "kind", status, "conversation", conversation,
		"id", one.Get("id"), "result", made))
}

// settle settles a proposal still waiting, once what it takes of it is done.
func (p *Proposals) settle(conversation, id, status, by string,
	do func(all, one *pyjson.Object) (*pyjson.Object, error)) (*pyjson.Object, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	all, one, err := p.waiting(conversation, id)
	if err != nil {
		return nil, err
	}
	result, err := do(all, one)
	if err != nil {
		return nil, err
	}
	return p.settled(conversation, all, one, status, by, result)
}

// Apply applies a proposal of a script, a rule or a portfolio, on the operator's click.
func (p *Proposals) Apply(ctx context.Context, conversation, id, by string) (*pyjson.Object, error) {
	return p.settle(conversation, id, Applied, by, func(all, one *pyjson.Object) (*pyjson.Object, error) {
		switch one.Text("kind") {
		case Settings:
			return nil, refuse.NotPossiblef("A change of settings is saved from its preview, as the Configuration page saves it")
		case Action:
			return nil, refuse.NotPossiblef("An action is applied from its card, through the page's own confirmation")
		case Script:
			return p.applyScript(one)
		case NewScript:
			return p.applyNewScript(one)
		case NewRule:
			return p.applyNewRule(all, one)
		case Portfolio:
			return p.applyPortfolio(ctx, one)
		}
		return p.applyRule(all, one)
	})
}

// Dismiss puts a proposal aside.
func (p *Proposals) Dismiss(conversation, id, by string) (*pyjson.Object, error) {
	return p.settle(conversation, id, Dismissed, by, func(_, _ *pyjson.Object) (*pyjson.Object, error) { return nil, nil })
}

// IntoEditor puts a script's change in the operator's editor rather than saving it: the page reads its draft's source and
// holds it unsaved.
func (p *Proposals) IntoEditor(conversation, id, by string) (*pyjson.Object, error) {
	return p.settle(conversation, id, Applied, by, func(_, one *pyjson.Object) (*pyjson.Object, error) {
		if one.Text("kind") != Script {
			return nil, refuse.Invalidf("Only a new version of a script is put in the editor")
		}
		return pyjson.Obj("into_editor", true, "script_id", object(one, "script").Get("id")), nil
	})
}

// PendingSettings is a change of settings not settled yet, for the agent's route to preview and save with the editor.
func (p *Proposals) PendingSettings(conversation, id string) (*pyjson.Object, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	_, one, err := p.waiting(conversation, id)
	if err != nil {
		return nil, err
	}
	if one.Text("kind") != Settings {
		return nil, refuse.Invalidf("Only a change of settings is previewed")
	}
	return one, nil
}

// SettingsSaved marks a change applied once the editor saved it, with its revision, backup and services to start again.
func (p *Proposals) SettingsSaved(conversation, id, by string, saved *pyjson.Object) (*pyjson.Object, error) {
	return p.settle(conversation, id, Applied, by, func(_, _ *pyjson.Object) (*pyjson.Object, error) {
		services := object(saved, "impact").List("services")
		if services == nil {
			services = []any{}
		}
		return pyjson.Obj("revision", saved.Get("revision"), "backup", saved.Get("backup"), "services", services), nil
	})
}

// SettingsConfig puts a proposal's values in config, as the editor loads it, secrets masked. A rule that is not in it is
// refused, never added: adding one switches on what it holds (the window around US releases).
func SettingsConfig(proposal, config *pyjson.Object) (*pyjson.Object, error) {
	var rules []string
	for _, rule := range object(config, "trade").Objects("rules") {
		rules = append(rules, rule.Text("rule_type"))
	}
	for _, change := range proposal.Objects("settings") {
		path := change.Text("path")
		if rest, ofARule := strings.CutPrefix(path, "trade.rules["); ofARule {
			kind, _, _ := strings.Cut(rest, "]")
			found := false
			for _, rule := range rules {
				found = found || rule == kind
			}
			if !found {
				return nil, refuse.NotPossiblef("%s", "config.json has no "+kind+" rule now: '"+change.Text("label")+
					"' cannot be set")
			}
		}
		if err := catalog.Place(config, path, change.Get("after")); err != nil {
			return nil, err
		}
	}
	return config, nil
}

// pendingAction is an action proposed, still waiting and fresh, of the kind the route applying it does.
func (p *Proposals) pendingAction(conversation, id, kind string) (*pyjson.Object, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	_, one, err := p.waiting(conversation, id)
	if err != nil {
		return nil, err
	}
	if one.Text("kind") != Action || object(one, "action").Text("kind") != kind {
		return nil, refuse.Invalidf("%s", "Proposal "+id+" is not an action of this kind")
	}
	if p.stamp(0) > one.Text("fresh_until") {
		return nil, refuse.NotPossiblef("Proposed over %d minutes ago: the situation may have changed. Act from the page "+
			"itself, if you still want it", FreshMinutes)
	}
	return one, nil
}

// PendingAction is pendingAction as the pages' routes ask for it.
func (p *Proposals) PendingAction(conversation, id, kind string) (*proposed.Action, error) {
	one, err := p.pendingAction(conversation, id, kind)
	if err != nil {
		return nil, err
	}
	return &proposed.Action{Conversation: conversation, ID: one.Text("id"), Title: one.Text("title"),
		Parts: object(one, "action")}, nil
}

// SettleAction marks an action applied by the page's route, with what the route answered.
func (p *Proposals) SettleAction(action *proposed.Action, by string, answer any) error {
	// Kept with the proposal as JSON: a moment the route answered with is written as its text.
	written, err := pyjson.Marshal(answer, pyjson.Style{Default: func(value any) (any, error) {
		if moment, is := value.(time.Time); is {
			return pytime.Text(moment), nil
		}
		return pytext.Str(value), nil
	}})
	if err != nil {
		return err
	}
	read, err := pyjson.Unmarshal(written)
	if err != nil {
		return err
	}
	result, is := read.(*pyjson.Object)
	if !is {
		return errors.New("the answer of an action is an object")
	}
	_, err = p.settle(action.Conversation, action.ID, Applied, by,
		func(_, _ *pyjson.Object) (*pyjson.Object, error) { return result, nil })
	return err
}

// stored is a refusal of the scripts' or the rules' store, of its kind.
func stored(err error) error {
	kind := refuse.Kind(0)
	switch {
	case errors.Is(err, pine.ErrNotFound):
		kind = refuse.NotFound
	case errors.Is(err, pine.ErrInvalid):
		kind = refuse.Invalid
	case errors.Is(err, pine.ErrConflict):
		kind = refuse.NotPossible
	default:
		return err
	}
	return &refuse.Error{Kind: kind, Said: err.Error(), Cause: err}
}

func (p *Proposals) applyScript(one *pyjson.Object) (*pyjson.Object, error) {
	target, err := p.Scripts.Script(object(one, "script").Text("id"))
	if err != nil {
		return nil, stored(err)
	}
	if target.Kind == pine.Library || target.MadeBy == claude {
		return nil, refuse.NotPossiblef("%s", named(target)+" is no longer a script of yours the agent may change")
	}
	draft := object(one, "draft")
	source, err := p.Scripts.Source(draft.Text("id"), version(draft.Get("version")))
	if err != nil {
		return nil, stored(err)
	}
	// Refused as a conflict when it was saved since: the change was made on the version before.
	saved, err := p.Scripts.Save(target.ID, version(object(one, "script").Get("base_version")),
		pine.Change{Source: &source, MadeBy: claude})
	if err != nil {
		return nil, stored(err)
	}
	return pyjson.Obj("script_id", saved.ID, "version", saved.Version), nil
}

func (p *Proposals) applyNewScript(one *pyjson.Object) (*pyjson.Object, error) {
	draft := object(one, "draft")
	source, err := p.Scripts.Source(draft.Text("id"), version(draft.Get("version")))
	if err != nil {
		return nil, stored(err)
	}
	// The operator's script, its first version marked as Claude's writing.
	asked := object(one, "new_script")
	made, err := p.Scripts.Create(pine.Draft{Name: asked.Text("name"), Source: source,
		Description: asked.Text("description"), WrittenBy: claude})
	switch {
	case errors.Is(err, pine.ErrConflict):
		return nil, refuse.NotPossiblef("%s", err.Error()+": ask the agent for another name")
	case errors.Is(err, pine.ErrInvalid):
		return nil, refuse.NotPossiblef("%s", err.Error())
	case err != nil:
		return nil, stored(err)
	}
	if p.Origins != nil {
		// Taken from LuxAlgo's Library, say: the operator's script says so too. A note that cannot be kept stops nothing.
		_ = p.Origins.Carry(draft.Text("id"), made.ID)
	}
	return pyjson.Obj("script_id", made.ID, "version", made.Version, "name", made.Name), nil
}

// first is the proposal that another one waits for, applied; what is asked of the operator is said when it is not.
func first(all *pyjson.Object, id any, ask string) (*pyjson.Object, error) {
	name, _ := id.(string)
	found, is := all.Get(name).(*pyjson.Object)
	if !is {
		found = &pyjson.Object{}
	}
	if found.Text("status") != Applied {
		title := "its proposal"
		if pyjson.Truthy(found.Get("title")) {
			title = found.Text("title")
		}
		return nil, refuse.NotPossiblef("%s", ask+" ("+title+")")
	}
	return object(found, "result"), nil
}

// applyNewRule makes the operator's new rule, as the Signal rules page makes one: in shadow or off.
func (p *Proposals) applyNewRule(all, one *pyjson.Object) (*pyjson.Object, error) {
	asked := object(one, "new_rule")
	script := object(asked, "script")
	id, number := script.Get("id"), script.Get("version")
	if pyjson.Truthy(script.Get("after_proposal")) {
		made, err := first(all, script.Get("after_proposal"), "Create the new script first")
		if err != nil {
			return nil, err
		}
		id, number = made.Get("script_id"), made.Get("version")
	}
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, stored(err)
	}
	fields := object(asked, "fields").Clone().Set("script", pyjson.Obj("id", id, "version", number))
	made, err := p.Rules.Create(fields, loaded.Revision, pine.Mode(asked.Text("mode")), "")
	switch {
	case errors.Is(err, pine.ErrConflict), errors.Is(err, pine.ErrInvalid), errors.Is(err, pine.ErrNotFound):
		return nil, refuse.NotPossiblef("%s", err.Error())
	case err != nil:
		return nil, err
	}
	rule := made.Rule.Kept
	return pyjson.Obj("rule_id", rule.Get("id"), "name", rule.Get("name"), "mode", rule.Get("mode")), nil
}

// fieldsOf is a stored rule as the rules' route takes it back: saved again, it changes nothing.
func fieldsOf(rule *pyjson.Object) *pyjson.Object {
	copies := func(key string) []any {
		list := []any{}
		for _, entry := range rule.Objects(key) {
			list = append(list, entry.Clone())
		}
		return list
	}
	asset, script := object(rule, "asset"), object(rule, "script")
	return pyjson.Obj(
		"name", rule.Get("name"),
		"asset", pyjson.Obj("provider", asset.Get("provider"), "key", asset.Get("key")),
		"side", or(rule, "side", "bid"),
		"bars", object(rule, "bars").Clone(),
		"script", pyjson.Obj("id", script.Get("id"), "version", script.Get("version")),
		"inputs", copies("inputs"),
		"alerts", copies("alerts"),
		"alert_calls", or(rule, "alert_calls", "ignore"),
		"confidence_plot", rule.Get("confidence_plot"),
		"indice", rule.Get("indice"),
		"history_days", rule.Get("history_days"),
	)
}

func (p *Proposals) applyRule(all, one *pyjson.Object) (*pyjson.Object, error) {
	changes := object(one, "changes")
	number := changes.Get("script_version")
	if after := changes.Get("after_proposal"); pyjson.Truthy(after) {
		made, err := first(all, after, "Apply the new version of the script first")
		if err != nil {
			return nil, err
		}
		// One put in the editor has no version, the operator saving it there: Python fails on it.
		if !made.Has("version") {
			return nil, refuse.NotPossiblef("The new version of the script was put in the editor: save it there, then have the " +
				"rule run it from its own page")
		}
		number = made.Get("version")
	}
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, stored(err)
	}
	rule, err := kept(loaded, object(one, "rule").Get("id"))
	if err != nil {
		return nil, err
	}
	if pine.Mode(rule.Text("mode")) == pine.Live {
		return nil, refuse.NotPossiblef("%s", pytext.ReprOf(rule.Get("name"))+" is live now: changing it is yours alone, "+
			"from its page")
	}
	fields := fieldsOf(rule)
	if number != nil {
		object(fields, "script").Set("version", number)
	}
	if asked := changes.Objects("inputs"); len(asked) > 0 {
		var order []string
		inputs := map[string]*pyjson.Object{}
		for _, entry := range fields.Objects("inputs") {
			if _, is := inputs[entry.Text("id")]; !is {
				order = append(order, entry.Text("id"))
			}
			inputs[entry.Text("id")] = entry
		}
		for _, change := range asked {
			id := change.Text("id")
			if _, is := inputs[id]; !is {
				order = append(order, id)
				inputs[id] = pyjson.Obj("id", change.Get("id"), "var", nil, "title", nil)
			}
			inputs[id].Set("value", change.Get("after"))
		}
		list := []any{}
		for _, id := range order {
			list = append(list, inputs[id])
		}
		fields.Set("inputs", list)
	}
	if changes.Has("history_days") {
		fields.Set("history_days", object(changes, "history_days").Get("after"))
	}
	// The revision read with the mode: a rule taken live meanwhile changed it, and is refused.
	updated, err := p.Rules.Update(rule.Text("id"), fields, loaded.Revision, false)
	if err != nil {
		return nil, stored(err)
	}
	saved := updated.Rule.Kept
	return pyjson.Obj("rule_id", saved.Get("id"), "script_version", object(saved, "script").Get("version"),
		"libraries", librariesMoved(rule.Objects("libraries"), saved.Objects("libraries"))), nil
}

// Testable are the changes of config.json that a backtest reads, by path: the setting's name in backtest_options.
func Testable(changes []*pyjson.Object) *pyjson.Object {
	testable := map[string]string{}
	for _, field := range settings.Fields {
		if field.Source != "" {
			testable[catalog.PathOf(field.Source)] = field.Name
		}
	}
	found := &pyjson.Object{}
	for _, change := range changes {
		if name, is := testable[change.Text("path")]; is {
			found.Set(change.Text("path"), name)
		}
	}
	return found
}
