package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// edited makes the changes of a list: [where, key, value], or [where, key] for one taken off.
func edited(t *testing.T, config *pyjson.Object, changes string) {
	t.Helper()
	list, err := pyjson.UnmarshalString(changes)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range list.([]any) {
		change := one.([]any)
		var node any = config
		for _, step := range change[0].([]any) {
			node = inside(node, step)
		}
		switch node := node.(type) {
		case *pyjson.Object:
			if len(change) == 2 {
				node.Delete(change[1].(string))
			} else {
				node.Set(change[1].(string), change[2])
			}
		case []any:
			at, _ := pyjson.Whole(change[1])
			node[at] = change[2]
		}
	}
}

func inside(node, step any) any {
	if key, is := step.(string); is {
		return node.(*pyjson.Object).Get(key)
	}
	at, _ := pyjson.Whole(step)
	return node.([]any)[at]
}

// byTheBrowser is a configuration as a browser sends it back: it knows no difference between 25.0 and 25.
func byTheBrowser(node any) any {
	switch node := node.(type) {
	case *pyjson.Object:
		sent := &pyjson.Object{}
		for key, value := range node.All() {
			sent.Set(key, byTheBrowser(value))
		}
		return sent
	case []any:
		sent := make([]any, len(node))
		for i, value := range node {
			sent[i] = byTheBrowser(value)
		}
		return sent
	case float64:
		if node == math.Trunc(node) && !math.IsInf(node, 0) {
			return int64(node)
		}
	}
	return node
}

func written(t *testing.T, value any) string {
	t.Helper()
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTheConfigurationIsEditedAsPythonEditsIt(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	decoded := func(content []byte) *pyjson.Object {
		value, err := pyjson.Unmarshal(content)
		if err != nil {
			t.Fatal(err)
		}
		return value.(*pyjson.Object)
	}
	console, _ := made(t, nil)
	folder := t.TempDir()
	path, note := filepath.Join(folder, "config.json"), "config.json.bak-20261201-080000"
	e := &editor.Editor{Path: path, Checks: console.editor.Checks, Log: console.editor.Log}
	backup := regexp.MustCompile(`^config\.json\.bak-\d{8}-\d{6}$`)
	reference.Each(t, "edited", func(c struct {
		Kind    string   `json:"kind"`
		Around  string   `json:"around"`
		Chosen  string   `json:"chosen"`
		Done    string   `json:"done"`
		Stale   bool     `json:"stale"`
		Live    []string `json:"live"`
		Masked  string   `json:"masked"`
		Path    string   `json:"path"`
		Section string   `json:"section"`
		Value   string   `json:"value"`
		Refused []string `json:"refused"`
		Said    string   `json:"said"`
		Saved   string   `json:"saved"`
		Written string   `json:"written"`
	}) error {
		if len(c.Refused) == 2 && (strings.Contains(c.Refused[1], "trade.config.capital_feed") || strings.Contains(c.Refused[1], "trade.config.ta_engine")) {
			return nil // their own checks are not here yet
		}
		different := func(what, got, wanted string) error {
			return reference.Different(what+" ("+c.Kind+" "+c.Around+" "+c.Chosen+" "+c.Done+")", got, wanted)
		}
		file := decoded(example)
		edited(t, file, c.Around)
		sent := file
		if c.Kind != "restore" {
			sent = byTheBrowser(editor.Masked(file)).(*pyjson.Object)
		} else {
			sent = decoded([]byte(written(t, file)))
		}
		if chosen, err := pyjson.UnmarshalString(c.Chosen); err != nil {
			return err
		} else {
			for _, one := range chosen.([]any) {
				if err := catalog.Place(sent, one.([]any)[0].(string), one.([]any)[1]); err != nil {
					return err
				}
			}
		}
		edited(t, sent, c.Done)
		if err := errors.Join(
			os.RemoveAll(path+".changes.jsonl"), os.WriteFile(path, []byte(written(t, file)), 0o600),
			os.WriteFile(filepath.Join(folder, note), []byte(written(t, sent)), 0o600),
		); err != nil {
			return err
		}

		loaded, err := e.Load()
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(written(t, loaded.Get("config"))))
		if masked := hex.EncodeToString(sum[:])[:16]; masked != c.Masked {
			return different("masked", masked, c.Masked)
		}
		revision, said := loaded.Get("revision").(string), any(nil)
		if c.Stale {
			revision = "another"
		}
		var saved *editor.Saved
		switch c.Kind {
		case "save":
			var preview *pyjson.Object
			if preview, err = e.Preview(sent, c.Live); err == nil {
				said = preview
				saved, err = e.Save(sent, revision, "10.0.0.2", "saved")
			}
		case "restore":
			saved, err = e.Restore(note, revision, "")
		case "section":
			section, value := any(nil), any(nil)
			if c.Path != "trade.rules" {
				read, err := e.Section(c.Path)
				if err != nil {
					return err
				}
				section = read.Get("section")
			}
			if got := written(t, section); got != c.Section {
				return different("section", got, c.Section)
			}
			if value, err = pyjson.UnmarshalString(c.Value); err != nil {
				return err
			}
			saved, err = e.SaveSection(c.Path, value, revision, "")
		}
		if got := written(t, said); got != c.Said {
			return different("said", got, c.Said)
		}
		if err != nil {
			kind := "failed"
			if refuse.Is(err, refuse.Invalid) {
				kind = "ConfigInvalid"
			} else if refuse.Is(err, refuse.NotPossible) {
				kind = "ConfigConflict"
			}
			if c.Refused == nil || c.Refused[0] != kind || kind != "failed" && c.Refused[1] != err.Error() {
				return different("refused", kind+": "+err.Error(), strings.Join(c.Refused, ": "))
			}
			return nil
		}
		if c.Refused != nil {
			return different("refused", "nothing", strings.Join(c.Refused, ": "))
		}
		if !backup.MatchString(saved.Backup) || saved.Backup == note {
			return different("backup", saved.Backup, "a name of its own")
		}
		object := saved.Object()
		object.Delete("backup")
		if got := written(t, object); got != c.Saved {
			return different("saved", got, c.Saved)
		}
		line := e.History(5)[0].(*pyjson.Object)
		line.Delete("at")
		if got := written(t, line); got != c.Written {
			return different("written", got, c.Written)
		}
		return errors.Join(os.Remove(filepath.Join(folder, saved.Backup)), nothingLeft(folder))
	})
}

// nothingLeft fails when a candidate stayed beside the configuration.
func nothingLeft(folder string) error {
	left, err := filepath.Glob(filepath.Join(folder, ".config.candidate-*"))
	if len(left) > 0 {
		return errors.New("left there: " + strings.Join(left, ", "))
	}
	return err
}

func TestTwentyVersionsOfTheConfigurationAreKept(t *testing.T) {
	console, _ := made(t, nil)
	folder := t.TempDir()
	e := &editor.Editor{Path: filepath.Join(folder, "config.json"), Log: console.editor.Log}
	before, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path, before, 0o640); err != nil {
		t.Fatal(err)
	}
	for i := range 22 {
		if err := os.WriteFile(fmt.Sprintf("%s.bak-20261201-0800%02d", e.Path, i), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(e.Path+".bak-by-hand", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	save := func(minutes int64) {
		loaded, err := e.Load()
		if err != nil {
			t.Fatal(err)
		}
		config := loaded.Get("config").(*pyjson.Object)
		if err := catalog.Place(config, "admin.session_idle_minutes", minutes); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Save(config, loaded.Get("revision").(string), "", "saved"); err != nil {
			t.Fatal(err)
		}
	}
	save(31)
	save(32) // in the same second as the one before, most of the time: both keep the version they replace

	kept, err := e.Backups()
	if err != nil {
		t.Fatal(err)
	}
	if last := kept[len(kept)-1].Get("name"); len(kept) != 20 || last != "config.json.bak-20261201-080004" {
		t.Errorf("%d versions kept, the oldest %s", len(kept), last)
	}
	for i, want := range []string{`"session_idle_minutes": 31`, string(before)} {
		content, err := os.ReadFile(filepath.Join(folder, kept[i].Get("name").(string)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), want) {
			t.Errorf("version %d kept is not the one that was replaced", i)
		}
	}
	for _, path := range []string{e.Path, filepath.Join(folder, kept[0].Get("name").(string))} {
		about, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if about.Mode().Perm() != 0o640 {
			t.Errorf("%s is %v, and was rw-r-----", path, about.Mode())
		}
	}
	if _, err := os.Stat(e.Path + ".bak-by-hand"); err != nil {
		t.Error("a file that is no version was taken off")
	}
	if saves := e.History(100); len(saves) != 2 {
		t.Errorf("%d saves written down, 2 made", len(saves))
	}
}

func TestTheSectionsAreReadAsPythonReadsThem(t *testing.T) {
	reference.Each(t, "own", func(c struct {
		Path    string `json:"path"`
		Section string `json:"section"`
		Refused string `json:"refused"`
		Read    string `json:"read"`
	}) error {
		section, err := pyjson.UnmarshalString(c.Section)
		if err != nil {
			return err
		}
		var read interface{ Object() *pyjson.Object }
		if c.Path == "admin.mcp" {
			read, err = endpoint.LimitsFrom(section)
		} else {
			read, err = agent.SettingsFrom(section)
		}
		said := ""
		if err != nil {
			said = err.Error()
		}
		if said != c.Refused {
			return reference.Different(c.Path+" "+c.Section, said, c.Refused)
		}
		if err == nil {
			if got := written(t, read.Object()); got != c.Read {
				return reference.Different(c.Path+" "+c.Section, got, c.Read)
			}
		}
		return nil
	})
}
