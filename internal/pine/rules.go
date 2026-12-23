package pine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const maxRules = 50

// runFields are what a rule runs. A change of one is new code for the engine, and the rule's days in shadow count again
// from there.
var runFields = []string{"asset", "side", "bars", "script", "libraries", "inputs", "history_days"}

// Rules are the signal rules, in one file beside the scripts they run.
//
// The file is written whole. A change names the revision it was made on, and is refused when the rules have changed
// since.
type Rules struct {
	scripts *Scripts
	path    string
}

// NewRules are the rules beside these scripts.
func NewRules(scripts *Scripts) *Rules {
	return &Rules{scripts, filepath.Join(scripts.folder, "rules.json")}
}

// Path is where their file is.
func (r *Rules) Path() string { return r.path }

// Loaded are the rules as the file has them.
type Loaded struct {
	Rules []Rule
	// Revision is the file they were read in, which a change to them is made on.
	Revision string
	// kept are the rules as they are written.
	kept []any
}

// Find is the rule of that id.
func (l Loaded) Find(id string) (Rule, error) {
	if place := l.place(id); place >= 0 {
		return l.Rules[place], nil
	}
	return Rule{}, notFound("No rule %s", pytext.Repr(id))
}

func (l Loaded) place(id string) int {
	if !idPattern.MatchString(id) {
		return -1
	}
	return slices.IndexFunc(l.Rules, func(rule Rule) bool { return rule.ID == id })
}

// Load reads the rules. There are none while there is no file.
func (r *Rules) Load() (Loaded, error) {
	content, err := os.ReadFile(r.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Loaded{}, err
	}
	loaded := Loaded{Revision: digest(string(content))}
	if len(content) == 0 {
		return loaded, nil
	}
	stored, err := pyjson.Unmarshal(content)
	if err != nil {
		return Loaded{}, invalid("%s is not JSON: correct or remove it", r.path)
	}
	object, _ := stored.(*pyjson.Object)
	list, is := object.Get("rules").([]any)
	if !is {
		return Loaded{}, invalid("%s holds no list of rules: correct or remove it", r.path)
	}
	loaded.kept = list
	loaded.Rules = make([]Rule, len(list))
	for i, one := range list {
		object, _ := one.(*pyjson.Object)
		loaded.Rules[i] = readRule(object)
	}
	return loaded, nil
}

// Rule is the rule of that id.
func (r *Rules) Rule(id string) (Rule, error) {
	loaded, err := r.Load()
	if err != nil {
		return Rule{}, err
	}
	return loaded.Find(id)
}

// UsersOf are the names of the rules that use a script.
func (r *Rules) UsersOf(script string) ([]string, error) {
	loaded, err := r.Load()
	return Users(loaded.Rules, script), err
}

// Pin takes a version of a script for a rule to run, with the libraries it imports at their current versions.
func (r *Rules) Pin(id string, version int) (Pin, []Pin, error) {
	if !idPattern.MatchString(id) {
		return Pin{}, nil, invalid("A rule runs one of the scripts, by its id")
	}
	if version < 1 {
		return Pin{}, nil, invalid("A rule runs one version of its script")
	}
	script, err := r.scripts.Script(id)
	if errors.Is(err, ErrNotFound) {
		return Pin{}, nil, invalid("No script %s: it may have been deleted", pytext.Repr(id))
	} else if err != nil {
		return Pin{}, nil, err
	}
	saved, is := script.version(version)
	if !is {
		return Pin{}, nil, invalid("%s has no version %d", pytext.Repr(script.Name), version)
	}
	source, err := r.scripts.Source(id, version)
	if err != nil {
		return Pin{}, nil, err
	}
	facts, err := ReadFacts(source)
	if err != nil {
		return Pin{}, nil, err
	}
	if facts.Kind == Library {
		return Pin{}, nil, invalid("%s is a library: a rule runs an indicator or a strategy", pytext.Repr(script.Name))
	}
	libraries, err := r.LibrariesOf(facts, script.Name)
	return Pin{ID: id, Version: version, SHA256: saved.SHA256}, libraries, err
}

// LibrariesOf are the libraries a source imports, at their current versions, a library after those it imports itself: of
// a script saved, or of a source that is not yet. name is said of the script when one is missing.
func (r *Rules) LibrariesOf(facts Facts, name string) ([]Pin, error) {
	var libraries []Pin
	var visit func(imports []Import, chain []string) error
	visit = func(imports []Import, chain []string) error {
		for _, one := range imports {
			known := slices.Contains(chain, one.Name)
			chain := append(chain, one.Name)
			if known {
				return invalid("The libraries import each other: %s", strings.Join(chain, " → "))
			}
			if slices.ContainsFunc(libraries, func(library Pin) bool { return library.Name == one.Name }) {
				continue
			}
			library, err := r.scripts.Library(one.Name)
			if errors.Is(err, ErrNotFound) {
				return invalid(`No library "%s": %s imports it`, one.Name, pytext.Repr(name))
			} else if err != nil {
				return err
			}
			facts, err := ReadFacts(library.Source)
			if err != nil {
				return err
			}
			if err := visit(facts.Imports, chain); err != nil {
				return err
			}
			saved, _ := library.version(library.Version)
			libraries = append(libraries, Pin{one.Name, library.ID, library.Version, saved.SHA256})
		}
		return nil
	}
	if err := visit(facts.Imports, nil); err != nil {
		return nil, err
	}
	return libraries, nil
}

// Verify refuses a rule whose scripts are no longer there as they were when it was saved.
func (r *Rules) Verify(rule *Rule) error {
	_, err := r.sources(rule)
	return err
}

// sources are the sources of the script of a rule and of its libraries, each checked to be the one it pinned.
func (r *Rules) sources(rule *Rule) ([]string, error) {
	pins := append([]Pin{rule.Script}, rule.Libraries...)
	sources := make([]string, len(pins))
	for i, pin := range pins {
		what := "script"
		if i > 0 {
			what = "library " + pytext.Repr(pin.Name)
		}
		source, err := r.scripts.Source(pin.ID, pin.Version)
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("The %s of %s is gone (version %d)", what, pytext.Repr(rule.Name), pin.Version)
		} else if err != nil {
			return nil, err
		}
		if digest(source) != pin.SHA256 {
			return nil, invalid("The %s of %s changed on disk since the rule was saved", what, pytext.Repr(rule.Name))
		}
		sources[i] = source
	}
	return sources, nil
}

// Write holds the scripts and the rules as they are while do changes them: what it read is still so when it writes.
func (r *Rules) Write(do func(*Writer) error) error {
	return r.scripts.Hold(func() error { return do(&Writer{r}) })
}

// Writer changes the rules. It is Rules.Write's, and is good for as long as that lasts.
type Writer struct{ *Rules }

// Saved is what a change gave: the rule, as it was before, and the revision of the rules since.
type Saved struct {
	Rule, Before Rule
	Revision     string
}

// begin reads the rules a change is made to, which are to be still at the revision it was made on.
func (w *Writer) begin(revision string) (Loaded, error) {
	loaded, err := w.Load()
	if err == nil && loaded.Revision != revision {
		err = conflict("The rules were changed meanwhile: reload them, then make your change again")
	}
	return loaded, err
}

// commit writes the rules, and gives their revision.
func (w *Writer) commit(rules []any) (string, error) {
	if err := os.MkdirAll(filepath.Dir(w.path), 0o777); err != nil {
		return "", err
	}
	content, err := pyjson.Marshal(pyjson.Obj("rules", rules, "saved_at", w.scripts.stamp()), pyjson.Style{Indent: 2})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), write(w.path, content)
}

// replace writes a rule in the place of another.
func (w *Writer) replace(loaded Loaded, id string, rule *pyjson.Object) (Saved, error) {
	place := loaded.place(id)
	rules := slices.Clone(loaded.kept)
	rules[place] = rule
	revision, err := w.commit(rules)
	return Saved{readRule(rule), loaded.Rules[place], revision}, err
}

// check reads the fields given to a rule: name, asset, side, bars, script, inputs, alerts, alert_calls, confidence_plot,
// indice and history_days. before is the rule they change, nil for a new one. Its libraries stay at their versions, unless
// it is given another script or they are to be refreshed.
func (w *Writer) check(fields *pyjson.Object, rules []Rule, before *Rule, refresh bool) (*pyjson.Object, error) {
	name, err := words(fields.Get("name"), "A rule's name", maxName)
	if err != nil {
		return nil, err
	}
	for _, other := range rules {
		if (before == nil || other.ID != before.ID) && sameName(other.Name, name) {
			return nil, conflict("A rule named %s already exists", pytext.Repr(other.Name))
		}
	}
	indice, _ := fields.Get("indice").(string)
	if !labelPattern.MatchString(indice) {
		return nil, invalid("The indice is WATA's name of the market traded, such as us100")
	}
	pinned, is := fields.Get("script").(*pyjson.Object)
	if !is {
		return nil, invalid("A rule runs one of the scripts, by its id")
	}
	var script, libraries any
	if before != nil && !refresh && samePin(pinned, before.Kept.Get("script")) {
		script, libraries = before.Kept.Get("script"), before.Kept.Get("libraries")
	} else {
		id, _ := pinned.Get("id").(string)
		version, _ := pyjson.Whole(pinned.Get("version"))
		pin, imported, err := w.Pin(id, int(version))
		if err != nil {
			return nil, err
		}
		script, libraries = pin.Object(), objects(imported)
	}
	asset, err := CheckAsset(fields.Get("asset"))
	if err != nil {
		return nil, err
	}
	side, err := oneOf(orElse(fields, "side", string(bars.BidSide)), "The price side", bars.BidSide, bars.AskSide)
	if err != nil {
		return nil, err
	}
	shape, err := CheckBars(fields.Get("bars"))
	if err != nil {
		return nil, err
	}
	inputs, err := CheckInputs(fields.Get("inputs"))
	if err != nil {
		return nil, err
	}
	alerts, err := CheckAlerts(fields.Get("alerts"))
	if err != nil {
		return nil, err
	}
	calls, err := oneOf(orElse(fields, "alert_calls", string(Ignore)), "What alert() calls become", Ignore, Message)
	if err != nil {
		return nil, err
	}
	plot := fields.Get("confidence_plot")
	if plot != nil {
		if plot, err = checkTitle(plot, "The confidence plot"); err != nil {
			return nil, err
		}
	}
	days, err := CheckHistoryDays(fields.Get("history_days"))
	if err != nil {
		return nil, err
	}
	rule := pyjson.Obj("name", name, "asset", asset.Object(), "side", string(side), "bars", shape.Object(), "script", script,
		"libraries", libraries, "inputs", objects(inputs), "alerts", objects(alerts), "alert_calls", string(calls),
		"confidence_plot", plot, "indice", indice)
	if days != nil {
		rule.Set("history_days", *days)
	}
	return rule, nil
}

func samePin(given *pyjson.Object, kept any) bool {
	pin, _ := kept.(*pyjson.Object)
	return pyjson.Equal(given.Get("id"), pin.Get("id")) && pyjson.Equal(given.Get("version"), pin.Get("version"))
}

func orElse(fields *pyjson.Object, key string, fallback any) any {
	if fields.Has(key) {
		return fields.Get(key)
	}
	return fallback
}

// Create keeps a new rule, off or in shadow: only SetMode takes one live. madeBy is who made it through an agent.
func (w *Writer) Create(fields *pyjson.Object, revision string, mode Mode, madeBy string) (Saved, error) {
	if mode != Off && mode != Shadow {
		return Saved{}, invalid("A new rule is off or in shadow: it goes live once it is saved")
	}
	loaded, err := w.begin(revision)
	if err != nil {
		return Saved{}, err
	}
	if len(loaded.Rules) >= maxRules {
		return Saved{}, invalid("WATA keeps %d rules at most: delete one first", maxRules)
	}
	now := w.scripts.stamp()
	checked, err := w.check(fields, loaded.Rules, nil, false)
	if err != nil {
		return Saved{}, err
	}
	rule := pyjson.Obj("id", w.scripts.id())
	for key, value := range checked.All() {
		rule.Set(key, value)
	}
	rule.Set("mode", string(mode)).Set("created_at", now).Set("updated_at", now).Set("mode_changed_at", now)
	if madeBy != "" {
		rule.Set("made_by", madeBy)
	}
	revision, err = w.commit(append(slices.Clip(loaded.kept), rule))
	return Saved{Rule: readRule(rule), Revision: revision}, err
}

// Update changes a rule and leaves its mode. Its libraries stay at the versions it runs, unless they are to be refreshed.
func (w *Writer) Update(id string, fields *pyjson.Object, revision string, refreshLibraries bool) (Saved, error) {
	loaded, err := w.begin(revision)
	if err != nil {
		return Saved{}, err
	}
	before, err := loaded.Find(id)
	if err != nil {
		return Saved{}, err
	}
	checked, err := w.check(fields, loaded.Rules, &before, refreshLibraries)
	if err != nil {
		return Saved{}, err
	}
	rule := before.Kept.Clone()
	for key, value := range checked.All() {
		rule.Set(key, value)
	}
	if !checked.Has("history_days") {
		rule.Delete("history_days")
	}
	if pyjson.Equal(rule, before.Kept) {
		return Saved{before, before, revision}, nil
	}
	if before.Mode == Live {
		if err := aloneOnIndice(loaded.Rules, readRule(rule)); err != nil {
			return Saved{}, err
		}
	}
	now := w.scripts.stamp()
	rule.Set("updated_at", now)
	if slices.ContainsFunc(runFields, func(field string) bool { return !pyjson.Equal(rule.Get(field), before.Kept.Get(field)) }) {
		rule.Set("run_changed_at", now)
	}
	return w.replace(loaded, id, rule)
}

// aloneOnIndice refuses a second live rule on an indice: the trader keeps the last signal of each, whoever sent it.
func aloneOnIndice(rules []Rule, rule Rule) error {
	for _, other := range rules {
		if other.ID != rule.ID && other.Mode == Live && other.Indice == rule.Indice {
			return conflict("%s is already live on %s: the trader keeps one signal per indice", pytext.Repr(other.Name), rule.Indice)
		}
	}
	return nil
}

// SetMode puts a rule in a mode. One goes live only when an alert of it can become a signal, and alone on its indice.
func (w *Writer) SetMode(id string, mode Mode, revision string) (Saved, error) {
	if _, err := oneOf(string(mode), "", Modes...); err != nil {
		return Saved{}, invalid("A rule's mode is one of off, shadow, live")
	}
	loaded, err := w.begin(revision)
	if err != nil {
		return Saved{}, err
	}
	before, err := loaded.Find(id)
	if err != nil {
		return Saved{}, err
	}
	if before.Mode == mode {
		return Saved{before, before, revision}, nil
	}
	if mode == Live {
		if err := aloneOnIndice(loaded.Rules, before); err != nil {
			return Saved{}, err
		}
		if !before.Acts() {
			return Saved{}, invalid("No alert of %s becomes a signal: map one before going live", pytext.Repr(before.Name))
		}
		if err := w.Verify(&before); err != nil {
			return Saved{}, err
		}
	}
	return w.replace(loaded, id, before.Kept.Clone().Set("mode", string(mode)).Set("mode_changed_at", w.scripts.stamp()))
}

// Delete takes a rule away. A live one is first switched to another mode.
func (w *Writer) Delete(id, revision string) (Saved, error) {
	loaded, err := w.begin(revision)
	if err != nil {
		return Saved{}, err
	}
	rule, err := loaded.Find(id)
	if err != nil {
		return Saved{}, err
	}
	if rule.Mode == Live {
		return Saved{}, conflict("%s is live: switch it to shadow or off before deleting it", pytext.Repr(rule.Name))
	}
	place := loaded.place(id)
	revision, err = w.commit(slices.Delete(slices.Clone(loaded.kept), place, place+1))
	return Saved{Rule: rule, Revision: revision}, err
}
