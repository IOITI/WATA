package configurations

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func value(t *testing.T, document string) any {
	t.Helper()
	found, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestRunsAreKeyedAsPythonKeysThem(t *testing.T) {
	reference.Each(t, "identity", func(c struct {
		In, Strategy, Differences string
		ID, Base                  *string
	}) error {
		in := value(t, c.In).(*pyjson.Object)
		request := in.Get("request").(*pyjson.Object)
		id, read := ID(request, in.Get("settings"))
		if read != (c.ID != nil) || read && id != *c.ID {
			return fmt.Errorf("%s: a configuration %q %v, not %v", c.In, id, read, c.ID)
		}
		if got := StrategyID(request); got != c.Strategy {
			return fmt.Errorf("%s: a strategy %s, not %s", c.In, got, c.Strategy)
		}
		if got := BaseOf(request); (got == "") != (c.Base == nil) || got != "" && got != *c.Base {
			return fmt.Errorf("%s: made from %q, not %v", c.In, got, c.Base)
		}
		file, _ := in.Get("settings").(*pyjson.Object)
		sum := sha256.Sum256([]byte(text(Differences(file.Get("settings"), in.Get("other")))))
		if hex.EncodeToString(sum[:]) != c.Differences {
			return fmt.Errorf("%s: differences %s", c.In, text(Differences(file.Get("settings"), in.Get("other"))))
		}
		return nil
	})
}

func TestNamesAndWindowsArePythons(t *testing.T) {
	reference.Each(t, "names", func(c struct {
		Name, Base, Anchor, Day string
		Most                    int
		Window                  []string
	}) error {
		name, _ := value(t, c.Name).([]any)[0].(string)
		if got := BaseName(name); got != c.Base {
			return fmt.Errorf("%q: %q, not %q", name, got, c.Base)
		}
		anchor, err := pytime.ParseDate(c.Anchor)
		if err != nil {
			return err
		}
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		first, last := NightlyWindow(anchor, day, c.Most)
		if first.String() != c.Window[0] || last.String() != c.Window[1] {
			return fmt.Errorf("%s %s %d: %s to %s, not %v", c.Anchor, c.Day, c.Most, first, last, c.Window)
		}
		return nil
	})
}

func TestTheStoreKeepsWhatPythonsKeeps(t *testing.T) {
	reference.Each(t, "store", func(c struct {
		Steps string
		Files map[string]string
	}) error {
		root := t.TempDir()
		store := NewStore(root)
		for number, one := range value(t, c.Steps).([]any) {
			step := one.(*pyjson.Object)
			which, _ := step.Get("id").(string)
			var got any
			var err error
			switch step.Get("do").(string) {
			case "name":
				got, err = store.Update(which, func(entry *pyjson.Object) { entry.Set("name", step.Get("value")) })
			case "nightly":
				got, err = store.Update(which, func(entry *pyjson.Object) {
					entry.Set("nightly", pyjson.Obj("on", step.Get("value")))
				})
			case "history":
				if err = store.AddHistory(which, step.Get("value").(*pyjson.Object)); err == nil {
					got, err = store.History(which)
				}
			case "forget":
				var wanted []string
				for _, id := range step.Get("value").([]any) {
					wanted = append(wanted, id.(string))
				}
				got, err = store.Forget(wanted)
			case "entry":
				var entry *pyjson.Object
				if entry, err = store.Entry(which); err == nil {
					lines, _ := store.History(which)
					got = []any{entry, store.NightlyOn(which), lines}
				}
			case "replaced":
				got = store.Replaced(step.Get("value").(string)) != nil
			default:
				// The file's time tells a change from none: two writes in one moment would read as one.
				if err = os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
					return err
				}
				path := filepath.Join(root, folder, indexFile)
				if err = os.WriteFile(path, []byte(step.Get("value").(string)), 0o600); err != nil {
					return err
				}
				later := time.Now().Add(time.Duration(number) * time.Second)
				if err = os.Chtimes(path, later, later); err != nil {
					return err
				}
				got = store.Index()
			}
			if refuse.Is(err, refuse.NotFound) {
				got, err = "unknown", nil
			}
			if err != nil {
				return err
			}
			if text(got) != step.Get("got") {
				return fmt.Errorf("step %d of %s: got %s", number, c.Steps, text(got))
			}
		}
		entries, _ := os.ReadDir(filepath.Join(root, folder))
		if len(entries) != len(c.Files) {
			return fmt.Errorf("%d files, not %d: %s", len(entries), len(c.Files), c.Steps)
		}
		for name, want := range c.Files {
			held, err := os.ReadFile(filepath.Join(root, folder, name))
			if err != nil {
				return err
			}
			if string(held) != want {
				return fmt.Errorf("%s holds %s, not %s", name, held, want)
			}
		}
		return nil
	})
}

func TestTheNightlyHistoryIsBounded(t *testing.T) {
	reference.Each(t, "history_kept", func(c struct{ Lines int }) error {
		store := NewStore(t.TempDir())
		for number := range c.Lines + 3 {
			if err := store.AddHistory("0123456789ab", pyjson.Obj("run", strconv.Itoa(number))); err != nil {
				return err
			}
		}
		lines, err := store.History("0123456789ab")
		if err != nil {
			return err
		}
		if len(lines) != c.Lines || lines[0].Get("run") != strconv.Itoa(c.Lines+2) {
			return fmt.Errorf("%d lines, the first %v", len(lines), lines[0])
		}
		return nil
	})
}

// The routes, the nightly task and a run's end change the index at once: no change takes another's place.
func TestChangesMadeAtOnceAreAllKept(t *testing.T) {
	store := NewStore(t.TempDir())
	var all sync.WaitGroup
	for number := range 24 {
		all.Go(func() {
			_, err := store.Update(fmt.Sprintf("%012x", number), func(entry *pyjson.Object) { entry.Set("name", "n") })
			if err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if kept := store.Index().Len(); kept != 24 {
		t.Fatal(kept)
	}
}
