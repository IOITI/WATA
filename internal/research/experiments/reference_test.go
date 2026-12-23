package experiments

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func text(value any) string {
	found, _ := value.(string)
	return found
}

func optional(value any) *string {
	if found, is := value.(string); is {
		return &found
	}
	return nil
}

func scenario(given *pyjson.Object) (any, error) {
	root, err := os.MkdirTemp("", "journal")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	if files, is := given.Get("files").(*pyjson.Object); is {
		for name, content := range files.All() {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, []byte(content.(string)), 0o644); err != nil {
				return nil, err
			}
		}
	}
	var clock float64
	paths := []string{filepath.Join(root, "in", "experiments.jsonl"), filepath.Join(root, "box", "lockbox.json")}
	journal := Open(paths[0], paths[1], func() time.Time { return pytime.FromTimestamp(clock, time.UTC) })
	var ids []string
	journal.newID = func() string { return fmt.Sprintf("%06x", len(ids)) }
	read := func(path string) any {
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return string(content)
	}
	which := func(n any) string {
		if i, is := pyjson.Whole(n); is && len(ids) > 0 {
			return ids[int(i)%len(ids)]
		}
		if i, is := pyjson.Whole(n); is {
			return fmt.Sprint(i)
		}
		return text(n)
	}
	day := func(value any) pytime.Date {
		found, err := pytime.ParseDate(text(value))
		if err != nil {
			panic(err)
		}
		return found
	}
	object := func(value any) *pyjson.Object {
		found, _ := value.(*pyjson.Object)
		return found
	}
	one := func(op string, args any) (any, error) {
		if op == "new" {
			a := object(args)
			rest := object(a.Get("rest"))
			event, err := journal.New(Opening{
				Title: text(a.Get("title")), Hypothesis: text(a.Get("hypothesis")), Family: text(a.Get("family")),
				Plan: text(rest.Get("plan")), MadeBy: optional(rest.Get("made_by")), MadeVia: text(rest.Get("made_via")),
				MotivatedBy: rest.Get("motivated_by"), Criteria: rest.Get("criteria"), Task: text(rest.Get("task")),
			})
			if err != nil {
				return nil, err
			}
			ids = append(ids, event.Get("experiment").(string))
			// The line is given back with the moment it was written.
			return event, nil
		}
		a, _ := args.([]any)
		switch op {
		case "run":
			trials, _ := pyjson.Whole(a[3])
			return journal.RecordRun(which(a[0]), text(a[1]), text(a[2]), trials, a[4].(bool), text(a[5]))
		case "trials":
			trials, _ := pyjson.Whole(a[1])
			return journal.RecordTrials(which(a[0]), trials, text(a[2]))
		case "conclude":
			return journal.Conclude(which(a[0]), text(a[1]), text(a[2]), text(a[3]), object(a[4]))
		case "forward":
			return journal.RecordForward(which(a[0]), text(a[1]), text(a[2]), object(a[3]))
		case "review":
			return journal.RecordReview(which(a[0]), text(a[1]), optional(a[2]), optional(a[3]))
		case "get":
			found, err := journal.Get(which(a[0]))
			if err != nil {
				return nil, err
			}
			return found.Object(), nil
		case "experiments":
			found, err := journal.Experiments()
			written := []any{}
			for _, experiment := range found {
				written = append(written, experiment.Object())
			}
			return written, err
		case "families":
			found, err := journal.Families()
			if err != nil {
				return nil, err
			}
			written := []any{}
			for _, family := range found {
				written = append(written, []any{family.Name, family.Trials})
			}
			total, err := journal.FamilyTrials(text(a[0]))
			return []any{written, total}, err
		case "until":
			found, err := journal.Experiments()
			return TrialsUntil(found, text(a[0]), text(a[1])), err
		case "lock":
			var last *pytime.Date
			if a[1] != nil {
				found := day(a[1])
				last = &found
			}
			box, err := journal.SetLockBox(day(a[0]), last, optional(a[2]), a[3].(bool))
			if err != nil {
				return nil, err
			}
			return []any{box.Object(), read(paths[1])}, nil
		case "box":
			var box any
			if found := journal.LockBox(); found != nil {
				box = found.Object()
			}
			return []any{box, journal.InLockBox(day(a[0]), day(a[1]))}, nil
		case "clear":
			journal.ClearLockBox()
			return nil, nil
		}
		panic(op)
	}
	said := []any{}
	ops, _ := given.Get("ops").([]any)
	for _, entry := range ops {
		op := entry.([]any)
		at, _ := pyjson.Number(op[0])
		// Python's clock rounds to the microsecond.
		clock = math.RoundToEven(at*1e6) / 1e6
		found, err := one(op[1].(string), op[2])
		switch {
		case errors.Is(err, ErrUnknown):
			said = append(said, pyjson.Obj("unknown", err.Error()))
		case errors.As(err, new(*Refusal)):
			said = append(said, pyjson.Obj("refused", err.Error()))
		case err != nil:
			return nil, err
		default:
			said = append(said, pyjson.Obj("want", found))
		}
	}
	return []any{said, read(paths[0])}, nil
}

func TestTheJournalIsPythons(t *testing.T) {
	asked(t, "journal", func(_ string, given any) (any, error) {
		g := given.(*pyjson.Object)
		got, err := scenario(g)
		if err != nil {
			return nil, err
		}
		// Of a journal filled by hand, what is said is compared, not the whole file again.
		if files, is := g.Get("files").(*pyjson.Object); is && files.Has("in/experiments.jsonl") {
			return []any{got.([]any)[0]}, nil
		}
		return got, nil
	})
}

func TestFamiliesAreToldApartAsPythonDoes(t *testing.T) {
	asked(t, "families", func(_ string, given any) (any, error) {
		g := given.(*pyjson.Object)
		var families []string
		list, _ := g.Get("families").([]any)
		for _, name := range list {
			families = append(families, text(name))
		}
		if found := CloseFamily(text(g.Get("family")), families); found != "" {
			return found, nil
		}
		return nil, nil
	})
}

// Every goroutine's events are counted, none read in part.
func TestManyWriteAtOnce(t *testing.T) {
	dir := t.TempDir()
	journal := Open(filepath.Join(dir, "j.jsonl"), filepath.Join(dir, "b.json"), nil)
	event, err := journal.New(Opening{Title: "t", Hypothesis: "h", Family: "f"})
	if err != nil {
		t.Fatal(err)
	}
	id := event.Get("experiment").(string)
	done := make(chan error)
	for range 8 {
		go func() {
			var err error
			for range 20 {
				if _, failed := journal.RecordRun(id, "r", "run", 1, false, ""); failed != nil {
					err = failed
				}
			}
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if total, err := journal.FamilyTrials("f"); err != nil || total != 160 {
		t.Fatal(total, err)
	}
	if len(id) != 6 {
		t.Error(id)
	}
}

// A journal past its size takes nothing more.
func TestAJournalPastItsSizeTakesNothingMore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "j.jsonl")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxJournalBytes+1); err != nil {
		t.Fatal(err)
	}
	journal := Open(path, filepath.Join(dir, "b.json"), nil)
	_, err := journal.append(pyjson.Obj("event", "opened"))
	want := "The experiment journal holds 32 MB, past the 32 MB it takes: nothing more is written to it"
	if err == nil || err.Error() != want {
		t.Fatal(err)
	}
}
