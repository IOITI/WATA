// Package rulehistory keeps what each signal rule ran, and since when, and says a rule's history over time.
//
// rules.json keeps a rule as it is now; a day of the past is drawn as the engine ran it from rules.history.jsonl beside
// it, a line each time what a rule runs changes (its asset, side, bars, script, libraries, inputs and own history_days):
//
//	{"rule_id", "at", "after"}                                a rule made
//	{"rule_id", "at", "before", "before_since", "after"}      what it runs changed
//	{"rule_id", "at", "before", "before_since", "deleted"}    a rule deleted
//
// before_since is when what before held began to run: the rule's last change of it, or its making. A change of its name,
// its alerts or its mode leaves no line: the same script runs on the same bars. The TA engine never reads the file.
package rulehistory

import (
	"cmp"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// runFields are what a rule runs.
var runFields = []string{"asset", "side", "bars", "script", "libraries", "inputs", "history_days"}

// History is the lines of rules.history.jsonl, appended one at a time.
type History struct {
	path string
	now  func() time.Time
	log  *slog.Logger
}

// New is the history of the rules of a Technical Analysis folder.
func New(folder string, log *slog.Logger) *History {
	return &History{path: filepath.Join(folder, "rules.history.jsonl"), now: pytime.Now, log: log}
}

// Lines are every line kept, oldest first; one that cannot be read is passed over.
func (h *History) Lines() ([]*pyjson.Object, error) {
	content, err := os.ReadFile(h.path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var lines []*pyjson.Object
	for _, text := range pytext.SplitLines(string(content)) {
		value, err := pyjson.UnmarshalString(text)
		if line, is := value.(*pyjson.Object); err == nil && is {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// append writes a line; one that cannot be written is said in the log, and what was saved stands.
func (h *History) append(line *pyjson.Object) {
	if err := jsonfile.Append(h.path, line, pyjson.Style{Compact: true}); err != nil {
		h.log.Error("The history of the signal rules could not be written (" + h.path + "): " + pytext.OSError(err))
	}
}

// RunsOf is what a rule, as rules.json has it, runs: those of the fields it has (a rule that runs on the engine's
// history_days has none).
func RunsOf(rule *pyjson.Object) *pyjson.Object {
	runs := &pyjson.Object{}
	for _, name := range runFields {
		if rule.Has(name) {
			runs.Set(name, rule.Get(name))
		}
	}
	return runs
}

// since is when what a rule runs began to run: its last change of it, or its making.
func since(rule *pyjson.Object) any {
	if changed := rule.Get("run_changed_at"); pyjson.Truthy(changed) {
		return changed
	}
	return rule.Get("created_at")
}

// Instant is an ISO time (the rule store's) or epoch seconds, as epoch seconds; false for anything else.
func Instant(value any) (float64, bool) {
	switch v := value.(type) {
	case bool, nil:
		return 0, false
	case time.Time:
		return pytime.Timestamp(v), true
	case string:
		moment, _, err := pytime.Parse(v)
		if err != nil {
			return 0, false
		}
		return pytime.Timestamp(moment), true
	}
	return pyjson.Number(value)
}

// DefinitionAt is what a rule ran at a moment (epoch seconds), and whether that is known: the last line at or before it
// says what came after it; else the first line after it says what came before, when that had begun by then; with no line,
// the rule as it is (nil when it is gone), when it ran so since before the moment. Otherwise the rule as it is, not known
// to be what ran. A moment that is none is NaN.
func DefinitionAt(lines []*pyjson.Object, rule *pyjson.Object, id string, at float64) (*pyjson.Object, bool) {
	var own []*pyjson.Object
	for _, line := range lines {
		if _, is := Instant(line.Get("at")); is && line.Get("rule_id") == id {
			own = append(own, line)
		}
	}
	moment := func(line *pyjson.Object) float64 {
		at, _ := Instant(line.Get("at"))
		return at
	}
	slices.SortStableFunc(own, func(a, b *pyjson.Object) int { return cmp.Compare(moment(a), moment(b)) })
	var now *pyjson.Object
	if rule != nil {
		now = RunsOf(rule)
	}
	if math.IsNaN(at) {
		return now, false
	}
	var last *pyjson.Object
	for _, line := range own {
		if moment(line) <= at {
			last = line
		}
	}
	if last != nil {
		if pyjson.Truthy(last.Get("deleted")) {
			return nil, false
		}
		after := last.In("after")
		return after, after != nil
	}
	if len(own) > 0 {
		first := own[0]
		began, is := Instant(first.Get("before_since"))
		before := first.In("before")
		if before != nil && is && began <= at {
			return before, true
		}
		if first.Get("before") != nil {
			return before, false
		}
		return now, false
	}
	var began float64
	var is bool
	if rule != nil {
		began, is = Instant(since(rule))
	}
	return now, now != nil && is && began <= at
}

// Store is the rules whose every change of what one runs leaves its line in the history. The console's writers all go
// through it.
type Store struct {
	*pine.Rules
	History *History
}

func (s *Store) write(do func(Writer) (pine.Saved, error)) (pine.Saved, error) {
	var saved pine.Saved
	err := s.Recorded(func(w Writer) error {
		var err error
		saved, err = do(w)
		return err
	})
	return saved, err
}

// Create makes a rule, as pine.Writer does.
func (s *Store) Create(fields *pyjson.Object, revision string, mode pine.Mode, madeBy string) (pine.Saved, error) {
	return s.write(func(w Writer) (pine.Saved, error) { return w.Create(fields, revision, mode, madeBy) })
}

// Update changes a rule and leaves its mode.
func (s *Store) Update(id string, fields *pyjson.Object, revision string, refreshLibraries bool) (pine.Saved, error) {
	return s.write(func(w Writer) (pine.Saved, error) { return w.Update(id, fields, revision, refreshLibraries) })
}

// Delete takes a rule away.
func (s *Store) Delete(id, revision string) (pine.Saved, error) {
	return s.write(func(w Writer) (pine.Saved, error) { return w.Delete(id, revision) })
}

// SetMode puts a rule in a mode, which leaves no line.
func (s *Store) SetMode(id string, mode pine.Mode, revision string) (pine.Saved, error) {
	return s.write(func(w Writer) (pine.Saved, error) { return w.SetMode(id, mode, revision) })
}

// Writer writes rules under one lock, each change leaving its line as the Store's own do: for what must read the rules
// and write them with nothing in between.
type Writer struct {
	*pine.Writer
	history *History
}

// Recorded holds the rules' lock while do reads and writes them.
func (s *Store) Recorded(do func(w Writer) error) error {
	return s.Write(func(w *pine.Writer) error { return do(Writer{w, s.History}) })
}

// Create makes a rule, as pine.Writer does.
func (w Writer) Create(fields *pyjson.Object, revision string, mode pine.Mode, madeBy string) (pine.Saved, error) {
	saved, err := w.Writer.Create(fields, revision, mode, madeBy)
	if err != nil {
		return saved, err
	}
	rule := saved.Rule.Kept
	w.history.append(pyjson.Obj("rule_id", rule.Get("id"), "at", rule.Get("created_at"), "after", RunsOf(rule)))
	return saved, nil
}

// Update changes a rule and leaves its mode.
func (w Writer) Update(id string, fields *pyjson.Object, revision string, refreshLibraries bool) (pine.Saved, error) {
	saved, err := w.Writer.Update(id, fields, revision, refreshLibraries)
	if err != nil {
		return saved, err
	}
	rule, before := saved.Rule.Kept, saved.Before.Kept
	if !pyjson.Equal(RunsOf(rule), RunsOf(before)) {
		w.history.append(pyjson.Obj("rule_id", id, "at", rule.Get("updated_at"), "before", RunsOf(before),
			"before_since", since(before), "after", RunsOf(rule)))
	}
	return saved, nil
}

// Delete takes a rule away.
func (w Writer) Delete(id, revision string) (pine.Saved, error) {
	saved, err := w.Writer.Delete(id, revision)
	if err != nil {
		return saved, err
	}
	rule := saved.Rule.Kept
	w.history.append(pyjson.Obj("rule_id", id, "at", pytime.ISOSeconds(w.history.now().UTC()),
		"before", RunsOf(rule), "before_since", since(rule), "deleted", true))
	return saved, nil
}
