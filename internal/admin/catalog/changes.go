package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// wholeKinds are the kinds whose value is read whole: a list or an object that the page edits as one field.
var wholeKinds = []string{"map", "rows", "strings", "numbers", "dates", "json"}

// Flatten gives each parameter of a configuration with its value, by the catalog's paths. A rule is found by its type, and a
// second one of the same type, which the services never read, by its place: trade.rules[3].
func Flatten(config any) *pyjson.Object {
	leaves := &pyjson.Object{}
	flatten(config, "", leaves)
	return leaves
}

func flatten(node any, path string, leaves *pyjson.Object) {
	if path != "" {
		if param := Lookup(path); param != nil && slices.Contains(wholeKinds, param.Kind) {
			leaves.Set(path, node)
			return
		}
	}
	if list, is := node.([]any); is && path == tradingRules {
		flattenRules(list, leaves)
		return
	}
	if object, is := node.(*pyjson.Object); is && object.Len() > 0 {
		for key, value := range object.All() {
			if path != "" {
				key = path + "." + key
			}
			flatten(value, key, leaves)
		}
		return
	}
	if path != "" {
		leaves.Set(path, node)
	}
}

func flattenRules(list []any, leaves *pyjson.Object) {
	seen := map[string]bool{}
	for i, one := range list {
		rule, is := one.(*pyjson.Object)
		if !is {
			leaves.Set(fmt.Sprintf("%s[%d]", tradingRules, i), one)
			continue
		}
		kind, named := rule.Get("rule_type").(string)
		at, first := fmt.Sprintf("%s[%d]", tradingRules, i), named && !seen[kind]
		if first {
			seen[kind] = true
			at = tradingRules + "[" + kind + "]"
		}
		for key, value := range rule.All() {
			if !first || key != "rule_type" {
				flatten(value, at+"."+key, leaves)
			}
		}
	}
}

// PathOf is where the configuration keeps a setting of a backtest, by where a backtest reads it: a key of a rule is in its
// rule_config.
func PathOf(source string) string {
	rest, ofARule := strings.CutPrefix(source, tradingRules+".")
	if !ofARule {
		return source
	}
	kind, key, _ := strings.Cut(rest, ".")
	return tradingRules + "[" + kind + "].rule_config." + key
}

// Place sets a value in a configuration. A rule that is not there yet is added, named by its type.
func Place(config *pyjson.Object, path string, value any) error {
	node, at := config, ""
	keys := strings.Split(path, ".")
	if rest, ofARule := strings.CutPrefix(path, tradingRules+"["); ofARule {
		kind, inside, _ := strings.Cut(rest, "].")
		trade, err := within(config, "trade", "trade")
		if err != nil {
			return err
		}
		if !trade.Has("rules") {
			trade.Set("rules", []any{})
		}
		list, is := trade.Get("rules").([]any)
		if !is {
			return fmt.Errorf("%s is no list", tradingRules)
		}
		node, at = ruleOf(list, kind), tradingRules+"["+kind+"]"
		if node == nil {
			node = pyjson.Obj("rule_type", kind, "rule_name", kind, "rule_config", &pyjson.Object{})
			trade.Set("rules", append(list, node))
		}
		keys = strings.Split(inside, ".")
	}
	for _, key := range keys[:len(keys)-1] {
		if at != "" {
			at += "."
		}
		at += key
		var err error
		if node, err = within(node, key, at); err != nil {
			return err
		}
	}
	node.Set(keys[len(keys)-1], value)
	return nil
}

// within is the object at a key, made when there is none.
func within(node *pyjson.Object, key, at string) (*pyjson.Object, error) {
	if !node.Has(key) {
		node.Set(key, &pyjson.Object{})
	}
	inside, is := node.Get(key).(*pyjson.Object)
	if !is || inside == nil {
		return nil, fmt.Errorf("%s is no object", at)
	}
	return inside, nil
}

func ruleOf(list []any, kind string) *pyjson.Object {
	for _, one := range list {
		if rule, is := one.(*pyjson.Object); is {
			if named, is := rule.Get("rule_type").(string); is && named == kind {
				return rule
			}
		}
	}
	return nil
}

// Unknown are the keys of a configuration that the catalog does not have, a mistake or a leftover, each with the nearest that
// it has.
func Unknown(config any) []*pyjson.Object {
	unknown := []*pyjson.Object{}
	for path := range Flatten(config).Keys() {
		if Lookup(path) != nil {
			continue
		}
		var nearest any
		if found := pytext.Closest(path, read().paths, 0.8); found != "" {
			nearest = found
		}
		unknown = append(unknown, pyjson.Obj("path", path, "nearest", nearest))
	}
	return unknown
}

// Change is a parameter that differs between two versions of the configuration.
type Change struct {
	Path           string
	Before, After  any
	Added, Removed bool
}

// Object is how a change is kept and given.
func (c Change) Object() *pyjson.Object {
	return pyjson.Obj("path", c.Path, "before", c.Before, "after", c.After, "added", c.Added, "removed", c.Removed)
}

// Changes are what differs between two versions of the configuration, in the order of their paths.
func Changes(before, after any) []Change {
	old, now := Flatten(before), Flatten(after)
	paths := slices.Collect(old.Keys())
	for path := range now.Keys() {
		if !old.Has(path) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	var changes []Change
	for _, path := range paths {
		if old.Has(path) && now.Has(path) && pyjson.Equal(old.Get(path), now.Get(path)) {
			continue
		}
		changes = append(changes, Change{path, old.Get(path), now.Get(path), !old.Has(path), !now.Has(path)})
	}
	return changes
}

// Impact is what some changes reach.
type Impact struct {
	Services  []string // to start again
	Consumers []string // the pages and the runs that read them
	Risk      string   // the highest: Trading, Service or Nothing
	Unknown   []string // the paths the catalog does not have
}

// Object is how it is given.
func (i Impact) Object() *pyjson.Object {
	// Lists as read back from JSON, so that what takes it in this process reads them (pyjson's List).
	return pyjson.Obj("services", listed(i.Services), "consumers", listed(i.Consumers), "risk", i.Risk, "unknown", listed(i.Unknown))
}

func listed(texts []string) []any {
	all := make([]any, len(texts))
	for i, one := range texts {
		all[i] = one
	}
	return all
}

// ImpactOf is what changes reach.
func ImpactOf(changes []Change) Impact {
	readers, consumers := map[string]bool{}, map[string]bool{}
	impact := Impact{Services: []string{}, Consumers: []string{}, Risk: Nothing, Unknown: []string{}}
	risks := []string{Nothing, Service, Trading}
	for _, change := range changes {
		param := Lookup(change.Path)
		if param == nil {
			impact.Unknown = append(impact.Unknown, change.Path)
			continue
		}
		for _, one := range param.Readers {
			readers[one] = true
		}
		for _, one := range param.Consumers {
			consumers[one] = true
		}
		if slices.Index(risks, param.Risk) > slices.Index(risks, impact.Risk) {
			impact.Risk = param.Risk
		}
	}
	for _, service := range read().services {
		if readers[service.ID] {
			impact.Services = append(impact.Services, service.ID)
		}
	}
	for _, id := range read().consumers {
		if consumers[id] {
			impact.Consumers = append(impact.Consumers, id)
		}
	}
	return impact
}
