package store

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
)

const now = 1_766_566_800.0

func dumped(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Compact: true, Unicode: true}))
}

// done is what one operation gives, or the name of what Python's refuses with.
func done(t *testing.T, store *Store, kept *verdicts.Store, op *pyjson.Object) any {
	id, name := op.Text("id"), op.Text("op")
	line, _ := op.Get("line").(*pyjson.Object)
	meta, _ := op.Get("meta").(*pyjson.Object)
	failed := func(err error) any {
		switch {
		case errors.Is(err, ErrUnknown):
			return "unknown"
		case errors.Is(err, fs.ErrNotExist):
			return "missing"
		}
		t.Log(name, err)
		return "refused"
	}
	out := func(value any, err error) any {
		if err != nil {
			return failed(err)
		}
		return value
	}
	switch name {
	case "create":
		if !slices.Contains([]string{"20261224-090000-0a1b2c", "20261101-000000-ffffff", "20250101-120000-123456"}, id) ||
			slices.Contains(store.IDs(), id) {
			return nil
		}
		whole := pyjson.Obj("id", id)
		for key, value := range meta.All() {
			whole.Set(key, value)
		}
		return out(nil, store.Create(whole))
	case "update":
		return out(store.UpdateMeta(id, meta))
	case "meta":
		return out(store.Meta(id))
	case "append":
		return out(nil, store.Append(id, op.Text("journal"), line))
	case "read":
		return out(store.Read(id, op.Text("journal")))
	case "torn":
		path := filepath.Join(store.Root(), "conversations", id, "messages.jsonl")
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return failed(err)
		}
		_, err = io.WriteString(file, "{\"at\":\"x\n\n")
		return out(nil, errors.Join(err, file.Close()))
	case "metas":
		return out(store.Metas())
	case "proposals":
		if err := store.WriteProposals(id, pyjson.Obj("p00000001", line)); err != nil {
			return failed(err)
		}
		return out(store.Proposals(id))
	case "file":
		read := func() (any, error) {
			text, there, err := store.ReadFile(id, Draft)
			if !there {
				return nil, err
			}
			return text, err
		}
		before, err := read()
		if err == nil {
			err = store.WriteFile(id, Draft, op.Text("said"))
		}
		after, again := read()
		return out([]any{before, after}, errors.Join(err, again))
	case "attach":
		file := op.Text("file")
		read := func() (any, error) {
			data, there, err := store.ReadAttachment(id, file)
			if !there {
				return nil, err
			}
			return string(data), err
		}
		before, err := read()
		if err == nil && file != "bad" {
			err = store.WriteAttachment(id, file, []byte(op.Text("said")))
		}
		after, again := read()
		return out([]any{before, after}, errors.Join(err, again))
	case "remove":
		return out(nil, store.Remove(id))
	case "artefact":
		if err := store.AddArtefact(line); err != nil {
			return failed(err)
		}
		return out(store.Artefacts())
	case "spend":
		return out(nil, store.AddSpend(line))
	case "spent":
		spent, err := store.Spent(op.Text("month"))
		return out(strconv.FormatFloat(spent, 'x', -1, 64), err)
	case "pause":
		if _, err := store.SetPause(op.Get("paused") == true, op.Get("by"), now+0.5); err != nil {
			return failed(err)
		}
		pause, err := store.Pause()
		if pause == nil {
			return out(nil, err)
		}
		return out(pause, err)
	case "prune":
		days, _ := pyjson.Whole(op.Get("days"))
		removed, err := store.Prune(now, int(days))
		return out(append([]string{}, removed...), err)
	case "verdict":
		verdict, err := kept.Save(verdicts.Verdict{About: op.Text("about"), Tone: op.Text("tone"), Line: op.Text("said"),
			Conversation: id, Request: 1, At: pytext.Str(line.Get("at"))})
		return out(verdict, err)
	case "of":
		return kept.Of([]string{op.Text("about"), "run:abc"})
	case "forget":
		return out(kept.Forget([]string{id}))
	}
	t.Fatal("no operation " + name)
	return math.NaN()
}

func TestTheFilesAreLeftAsPythonLeavesThem(t *testing.T) {
	type question struct {
		Operations string
		Got        []string
		Files      [][]string
	}
	reference.Each(t, "done", func(q question) error {
		operations, err := pyjson.UnmarshalString(q.Operations)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		store, kept := New(root, slog.New(slog.NewTextHandler(io.Discard, nil))), verdicts.New(root)
		for i, one := range operations.([]any) {
			op := one.(*pyjson.Object)
			got := done(t, store, kept, op)
			said := dumped(got)
			if text, is := got.(string); is && op.Text("op") == "spent" && text != "unknown" {
				// Python's float.hex writes the same bits its own way.
				want, _ := pyjson.UnmarshalString(q.Got[i])
				x, _ := strconv.ParseFloat(want.(string), 64)
				y, _ := strconv.ParseFloat(text, 64)
				if x != y {
					return reference.Different(dumped(op), y, x)
				}
				continue
			}
			if said != q.Got[i] {
				return reference.Different(strconv.Itoa(i)+" "+dumped(op), said, q.Got[i])
			}
		}
		var files [][]string
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			content, err := os.ReadFile(path)
			name, _ := filepath.Rel(root, path)
			files = append(files, []string{name, string(content)})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(files, slices.Compare)
		got, _ := json.Marshal(files)
		want, _ := json.Marshal(q.Files)
		if string(got) != string(want) {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			from := max(0, i-200)
			return reference.Different("files", string(got[from:min(len(got), i+200)]), string(want[from:min(len(want), i+200)]))
		}
		return nil
	})
}
