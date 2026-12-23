package study

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

func digestOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// sources are those of the pins, in their order.
func (s *Study) sources(pins []pine.Pin) ([]string, error) {
	found := make([]string, len(pins))
	for i, pin := range pins {
		var err error
		if found[i], err = s.Scripts.Source(pin.ID, pin.Version); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// program is a rule with the sources of its script and libraries, as the engine loads it.
func (s *Study) program(rule pine.Rule) (*pine.Program, error) {
	source, err := s.Scripts.Source(rule.Script.ID, rule.Script.Version)
	if err != nil {
		return nil, err
	}
	libraries, err := s.sources(rule.Libraries)
	if err != nil {
		return nil, err
	}
	return &pine.Program{Rule: rule, Source: source, LibrarySources: libraries}, nil
}

// saved is the script a request names, by {"id": …, "version": …}, and the version it asks: its current one otherwise.
func (s *Study) saved(request *pyjson.Object) (pine.Script, any, error) {
	asked, _ := or(request.Get("script"), &pyjson.Object{}).(*pyjson.Object)
	id, is := asked.Get("id").(string)
	if !is {
		return pine.Script{}, nil, refuse("No script %s", pytext.ReprOf(asked.Get("id")))
	}
	script, err := s.Scripts.Script(id)
	if err != nil {
		return pine.Script{}, nil, err
	}
	return script, or(asked.Get("version"), script.Version), nil
}

// studied is the rule a study runs, as the engine runs one: of a saved script, or of a source not saved yet.
func (s *Study) studied(request *pyjson.Object) (*pine.Program, error) {
	rules := pine.NewRules(s.Scripts)
	side, err := sideOf(request)
	if err != nil {
		return nil, err
	}
	calls := given(request, "alert_calls", string(pine.Ignore))
	if calls != string(pine.Ignore) && calls != string(pine.Message) {
		return nil, refused("alert() calls are ignored or read as messages")
	}
	inputs, is := or(request.Get("inputs"), &pyjson.Object{}).(*pyjson.Object)
	if !is {
		return nil, refused(`The inputs are given by their id: {"in_0": 9}`)
	}
	if _, is := or(request.Get("alerts"), &pyjson.Object{}).(*pyjson.Object); !is {
		return nil, refused(`What each alert becomes is given by its title: {"Long": "long"}`)
	}
	rule := pine.Rule{
		ID: replay.RuleID, Side: bars.Side(side), AlertCalls: pine.Action(calls.(string)),
		Indice: pytext.Str(or(request.Get("indice"), "us100")), Mode: pine.Shadow,
	}
	if rule.Asset, err = assetOf(request.Get("asset")); err != nil {
		return nil, err
	}
	if rule.Bars, err = BarsOf(given(request, "bars", "1")); err != nil {
		return nil, err
	}
	var list []any
	for id, value := range inputs.All() {
		list = append(list, pyjson.Obj("id", id, "value", value))
	}
	if rule.Inputs, err = pine.CheckInputs(list); err != nil {
		return nil, err
	}
	if rule.Alerts, err = mappings(request.Get("alerts")); err != nil {
		return nil, err
	}

	if request.Get("source") != nil {
		source, _ := request.Get("source").(string)
		facts, err := pine.ReadFacts(source)
		if err != nil {
			return nil, err
		}
		if facts.Kind == pine.Library {
			return nil, refused("A library does not run on its own: pine_check checks it through an indicator")
		}
		name := pytext.Str(or(request.Get("name"), "Draft"))
		if rule.Libraries, err = rules.LibrariesOf(facts, name); err != nil {
			return nil, err
		}
		rule.Name, rule.Script = name+" (draft)", pine.Pin{ID: draftID, Version: 0, SHA256: digestOf(source)}
		libraries, err := s.sources(rule.Libraries)
		if err != nil {
			return nil, err
		}
		return &pine.Program{Rule: rule, Source: source, LibrarySources: libraries}, nil
	}

	script, version, err := s.saved(request)
	if err != nil {
		return nil, err
	}
	number, whole := pyjson.Whole(version)
	if !whole {
		number = 0 // refused by Pin, as a rule that runs no one version
	}
	if rule.Script, rule.Libraries, err = rules.Pin(script.ID, int(number)); err != nil {
		return nil, err
	}
	rule.Name = script.Name + " v" + pytext.Str(version)
	if err := rules.Verify(&rule); err != nil {
		return nil, err
	}
	return s.program(rule)
}
