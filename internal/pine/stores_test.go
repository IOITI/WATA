package pine

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
)

// The questions are stories: what is done to the scripts and the rules of a folder, one step after the other, what each
// step gives, and the digest of every file after it.

type step struct {
	Do    string
	Given string // its arguments, a JSON object
	At    int64  // when it is done
	ID    string // what it names the script or the rule it makes
	Tree  string
	Answer
}

// brief is a long text by its beginning and its digest, as the questions have it.
func brief(text string) string {
	if utf8.RuneCountInString(text) <= 240 {
		return text
	}
	return pytext.Head(text, 200) + "… " + digest(text)
}

// tree is the digest of every file of a folder.
func tree(t *testing.T, folder string) string {
	t.Helper()
	contents := map[string][]byte{}
	var paths []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		path, _ = filepath.Rel(folder, path)
		contents[path], paths = content, append(paths, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(paths)
	whole := sha256.New()
	for _, path := range paths {
		fmt.Fprintf(whole, "%s %d\n%s", path, len(contents[path]), contents[path])
	}
	return hex.EncodeToString(whole.Sum(nil))[:16]
}

// arguments are what a step is given.
type arguments struct{ *pyjson.Object }

func (a arguments) text(key string) string {
	text, _ := a.Get(key).(string)
	return text
}

func (a arguments) number(key string) int {
	number, _ := pyjson.Whole(a.Get(key))
	return int(number)
}

// maybe is a text that may not be given.
func (a arguments) maybe(key string) *string {
	if text, is := a.Get(key).(string); is {
		return &text
	}
	return nil
}

func withSource(object *pyjson.Object, source string) *pyjson.Object {
	return object.Clone().Set("source", source)
}

// done does a step, and gives what Python does.
func (s step) done(scripts *Scripts, rules *Rules, given arguments) (any, error) {
	script := func(script Script, err error) (any, error) { return withSource(script.Object(), script.Source), err }
	id, ruleID := given.text("script_id"), given.text("rule_id")
	fields, _ := given.Get("fields").(*pyjson.Object)
	var saved Saved
	written := func(change func(*Writer) (Saved, error)) error {
		return rules.Write(func(w *Writer) (err error) {
			saved, err = change(w)
			return err
		})
	}
	switch s.Do {
	case "create":
		return script(scripts.Create(Draft{given.text("name"), given.text("description"), given.text("source"), given.text("made_by"), given.text("written_by")}))
	case "save":
		return script(scripts.Save(id, given.number("base_version"),
			Change{given.maybe("source"), given.maybe("name"), given.maybe("description"), given.text("made_by")}))
	case "duplicate":
		return script(scripts.Duplicate(id, given.text("name")))
	case "delete":
		return nil, scripts.Delete(id, func(script Script) ([]string, error) {
			used, err := rules.UsersOf(script.ID)
			for i, name := range used {
				used[i] = "the rule " + pytext.Repr(name)
			}
			return used, err
		})
	case "scripts":
		return objects(scripts.All()), nil
	case "script":
		return script(scripts.Script(id))
	case "source":
		return scripts.Source(id, given.number("number"))
	case "version":
		version, source, err := scripts.Version(id, given.number("number"))
		return withSource(version.Object(), source), err
	case "library":
		return script(scripts.Library(given.text("name")))
	case "importers":
		return scripts.Importers(given.text("library_name")), nil
	case "count_made_by":
		return scripts.CountMadeBy(given.text("made_by")), nil
	case "workspace":
		layout, kept, err := scripts.Workspace(given.text("key"))
		if !kept {
			return nil, err
		}
		return layout, err
	case "save_workspace":
		return nil, scripts.SaveWorkspace(given.text("key"), given.text("value"))
	case "load":
		loaded, err := rules.Load()
		return pyjson.Obj("rules", loaded.kept, "revision", loaded.Revision), err
	case "rule":
		rule, err := rules.Rule(ruleID)
		return rule.Kept, err
	case "users_of":
		return rules.UsersOf(id)
	case "libraries_of":
		facts, err := ReadFacts(given.text("source"))
		if err != nil {
			return nil, err
		}
		libraries, err := rules.LibrariesOf(facts, given.text("name"))
		return objects(libraries), err
	case "verify":
		rule, err := rules.Rule(ruleID)
		if err != nil {
			return nil, err
		}
		return nil, rules.Verify(&rule)
	case "create_rule":
		err := written(func(w *Writer) (Saved, error) {
			return w.Create(fields, given.text("revision"), cmp.Or(Mode(given.text("mode")), Shadow), given.text("made_by"))
		})
		return pyjson.Obj("rule", saved.Rule.Kept, "revision", saved.Revision), err
	case "update_rule":
		err := written(func(w *Writer) (Saved, error) {
			return w.Update(ruleID, fields, given.text("revision"), given.Get("refresh_libraries") == true)
		})
		return pyjson.Obj("rule", saved.Rule.Kept, "before", saved.Before.Kept, "revision", saved.Revision), err
	case "set_mode_rule":
		err := written(func(w *Writer) (Saved, error) {
			return w.SetMode(ruleID, Mode(given.text("mode")), given.text("revision"))
		})
		return pyjson.Obj("rule", saved.Rule.Kept, "before", saved.Before.Kept, "revision", saved.Revision), err
	case "delete_rule":
		err := written(func(w *Writer) (Saved, error) { return w.Delete(ruleID, given.text("revision")) })
		return pyjson.Obj("rule", saved.Rule.Kept, "revision", saved.Revision), err
	case "spoil":
		path := filepath.Join(scripts.Folder(), given.text("path"))
		text := given.maybe("text")
		if text == nil {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			return nil, nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(path, []byte(*text), 0o666)
	}
	return nil, fmt.Errorf("a step of no name: %s", s.Do)
}

func TestTheScriptsAndTheRulesOfAFolder(t *testing.T) {
	reference.Each(t, "stores", func(c struct{ Steps []step }) error {
		folder := t.TempDir()
		scripts := NewScripts(folder)
		rules := NewRules(scripts)
		for number, step := range c.Steps {
			scripts.now = func() time.Time { return time.Unix(step.At, 0).UTC() }
			scripts.id = func() string { return step.ID }
			asked := fmt.Sprintf("step %d, %s %s", number+1, step.Do, step.Given)
			given, _ := parsed(t, step.Given).(*pyjson.Object)
			got, err := step.done(scripts, rules, arguments{given})
			if err != nil {
				err = said{strings.ReplaceAll(err.Error(), folder, "<folder>"), err}
			} else {
				got = brief(string(pyjson.MustMarshal(got, pyjson.Style{})))
			}
			if err := step.briefly(asked, got, err); err != nil {
				return err
			}
			if digest := tree(t, folder); digest != step.Tree {
				content, _ := os.ReadFile(rules.Path())
				return reference.Different(asked, "files that are not Python's, "+digest, step.Tree+"\n"+string(content))
			}
			if err := typedAsKept(rules); err != nil {
				return err
			}
		}
		return nil
	})
}

// said is an error in other words.
type said struct {
	words string
	error
}

func (s said) Error() string { return s.words }
func (s said) Unwrap() error { return s.error }

// briefly is against, of an answer whose text may have been cut.
func (a Answer) briefly(asked string, got any, err error) error {
	if err != nil {
		words := err.Error()
		name, _, _ := strings.Cut(a.Error, ": ")
		if cut := brief(name + ": " + words); cut == a.Error {
			return Answer{Error: name + ": " + words}.against(asked, nil, err)
		}
		return reference.Different(asked, err, cmp.Or(a.Error, a.Want))
	}
	if a.Error != "" || got != a.Want {
		return reference.Different(asked, got, cmp.Or(a.Error, a.Want))
	}
	return nil
}

// typedAsKept says whether each rule read has in its fields what its file says of it.
func typedAsKept(rules *Rules) error {
	loaded, _ := rules.Load() // the story says when it cannot
	for _, rule := range loaded.Rules {
		kept := pyjson.Obj("id", rule.ID, "name", rule.Name, "asset", rule.Asset.Object(), "side", string(rule.Side), "bars", rule.Bars.Object(),
			"script", rule.Script.Object(), "libraries", objects(rule.Libraries), "inputs", objects(rule.Inputs), "alerts", objects(rule.Alerts),
			"alert_calls", string(rule.AlertCalls), "confidence_plot", pyjson.TextOrNull(rule.ConfidencePlot), "indice", rule.Indice)
		if rule.HistoryDays != nil {
			kept.Set("history_days", *rule.HistoryDays)
		}
		kept.Set("mode", string(rule.Mode)).Set("created_at", rule.CreatedAt).Set("updated_at", rule.UpdatedAt).Set("mode_changed_at", rule.ModeChangedAt)
		if rule.MadeBy != "" {
			kept.Set("made_by", rule.MadeBy)
		}
		if rule.RunChangedAt != "" {
			kept.Set("run_changed_at", rule.RunChangedAt)
		}
		if !pyjson.Equal(kept, rule.Kept) {
			return reference.Different("a rule read", string(pyjson.MustMarshal(kept, pyjson.Style{})), string(pyjson.MustMarshal(rule.Kept, pyjson.Style{})))
		}
	}
	return nil
}

func TestTheStoresHaveTheirLimits(t *testing.T) {
	scripts := NewScripts(t.TempDir())
	source := "//@version=6\nindicator('x')\n"
	for i := range maxScripts {
		if err := os.MkdirAll(filepath.Join(scripts.Folder(), "scripts", fmt.Sprintf("%012x", i)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := scripts.Create(Draft{Name: "One more", Source: source}); err == nil || err.Error() != "WATA keeps 500 scripts at most: delete one first" {
		t.Errorf("a script more than there may be: %v", err)
	}
	if err := scripts.SaveWorkspace("main", strings.Repeat("é", maxWorkspaceBytes/2)); err != nil {
		t.Errorf("a layout of 1 MB: %v", err)
	}
	if err := scripts.SaveWorkspace("main", strings.Repeat("é", maxWorkspaceBytes/2)+"e"); err == nil || err.Error() != "A layout is 1024 KB at most" {
		t.Errorf("a layout over 1 MB: %v", err)
	}

	scripts = NewScripts(t.TempDir())
	rules := NewRules(scripts)
	script, err := scripts.Create(Draft{Name: "S", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	revision := digest("")
	for i := range maxRules + 1 {
		fields := pyjson.Obj("name", fmt.Sprint("Rule ", i), "asset", Asset{Capital, "US100"}.Object(), "bars", Bars{Kind: RangeBars, Ticks: 60}.Object(),
			"script", pyjson.Obj("id", script.ID, "version", 1), "indice", "us100")
		err := rules.Write(func(w *Writer) error {
			saved, err := w.Create(fields, revision, Shadow, "")
			revision = saved.Revision
			return err
		})
		if i == maxRules && (err == nil || err.Error() != "WATA keeps 50 rules at most: delete one first") || i < maxRules && err != nil {
			t.Fatalf("rule %d: %v", i+1, err)
		}
	}
}

func TestAVersionThatIsNoTextIsNotRead(t *testing.T) {
	scripts := NewScripts(t.TempDir())
	script, err := scripts.Create(Draft{Name: "S", Source: "//@version=6\nindicator('x')\n"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scripts.Folder(), "scripts", script.ID, "v0001.pine"), []byte("\xff"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := scripts.Script(script.ID); err == nil {
		t.Error("bytes that are no text are read as a script")
	}
}

// Several requests of the admin write at once: none loses what another wrote.
func TestTheStoresAreSharedBetweenRequests(t *testing.T) {
	scripts := NewScripts(t.TempDir())
	rules := NewRules(scripts)
	var together sync.WaitGroup
	for i := range 8 {
		together.Go(func() {
			script, err := scripts.Create(Draft{Name: fmt.Sprint("S", i), Source: "//@version=6\nindicator('x')\n"})
			if err != nil {
				t.Error(err)
				return
			}
			fields := pyjson.Obj("name", fmt.Sprint("Rule ", i), "asset", Asset{Capital, "US100"}.Object(), "bars", Bars{Kind: RangeBars, Ticks: 60}.Object(),
				"script", pyjson.Obj("id", script.ID, "version", 1), "indice", "us100")
			err = rules.Write(func(w *Writer) error {
				loaded, err := w.Load()
				if err != nil {
					return err
				}
				_, err = w.Create(fields, loaded.Revision, Shadow, "")
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	together.Wait()
	if loaded, err := rules.Load(); err != nil || len(loaded.Rules) != 8 || len(scripts.All()) != 8 {
		t.Errorf("%d rules and %d scripts are left of 8: %v", len(loaded.Rules), len(scripts.All()), err)
	}
}
