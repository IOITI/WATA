package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

type warned struct{ lines *[][2]string }

func (w warned) Write(line []byte) (int, error) {
	var record struct{ Level, Msg string }
	if err := json.Unmarshal(line, &record); err != nil {
		return 0, err
	}
	level := map[string]string{"INFO": "INFO", "WARN": "WARNING", "ERROR": "ERROR"}[record.Level]
	*w.lines = append(*w.lines, [2]string{level, record.Msg})
	return len(line), nil
}

type step struct {
	At      float64           `json:"at"`
	Asked   json.RawMessage   `json:"asked"`
	Gave    *string           `json:"gave"`
	Refused []string          `json:"refused"`
	Warned  [][2]string       `json:"warned"`
	Files   map[string]string `json:"files"`
}

// refused is a refusal as Python names it.
func refused(err error) []string {
	name := "Exception"
	switch {
	case refuse.Is(err, refuse.Invalid):
		name = "InvalidRequest"
	case refuse.Is(err, refuse.NotPossible):
		name = "NotPossible"
	case refuse.Is(err, refuse.NotFound):
		name = "UnknownEntry"
	}
	return []string{name, err.Error()}
}

func filesOf(folder string, whole bool) map[string]string {
	found := map[string]string{}
	for _, name := range []string{"entries.json", "journal.jsonl", "pause.json"} {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		if whole {
			found[name] = string(content)
		} else {
			sum := sha256.Sum256(content)
			found[name] = hex.EncodeToString(sum[:])[:16]
		}
	}
	return found
}

func text(value any) string {
	if list, is := value.([]any); is && list == nil {
		value = []any{}
	}
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

func optional(value any) *string {
	if said, is := value.(string); is {
		return &said
	}
	return nil
}

func play(s *Store, asked *pyjson.Object) (any, error) {
	name := asked.Text("name")
	said := asked.List("author")
	var author Author
	switch said[0] {
	case "operator":
		author = Operator(said[1].(string))
	case "agent":
		var request *int
		if n, is := pyjson.Whole(said[2]); is {
			number := int(n)
			request = &number
		}
		author = Agent(said[1].(string), request)
	default:
		via, _ := said[1].(string)
		author = Claude(via)
	}
	number := func(key string) int64 { n, _ := pyjson.Whole(asked.Get(key)); return n }
	switch asked.Text("step") {
	case "save":
		given := asked.In("change")
		change := Change{Kind: given.Get("kind"), Description: given.Get("description"), Body: given.Get("body"),
			Revision: given.Get("revision"), NewName: optional(given.Get("new_name")), Create: given.Get("create") == true,
			SetReview: given.Has("review"), Review: given.Get("review")}
		if locked, is := given.Get("locked").(bool); is {
			change.Locked = &locked
		}
		entry, done, err := s.Save(author, name, change)
		if done == "" {
			return []any{entry, nil}, err
		}
		return []any{entry, done}, err
	case "forget":
		why, _ := asked.Get("why").(string)
		return s.Forget(author, name, asked.Get("revision"), why)
	case "restore":
		return s.Restore(author, number("seq"))
	case "lock":
		return s.SetLock(author, name, asked.Get("locked") == true)
	case "pause":
		return s.SetPause(author, asked.Get("paused") == true)
	case "read":
		var names []string
		for _, one := range asked.List("names") {
			names = append(names, one.(string))
		}
		return nil, s.MarkRead(names, asked.Text("reader"))
	case "prune":
		return s.Prune(int(number("days")))
	case "history":
		return s.History(optional(asked.Get("name")))
	case "since":
		conversation, _ := asked.Get("conversation").(string)
		return s.ChangesSince(number("seq"), conversation)
	case "entry":
		return s.Entry(name)
	case "entries":
		kind, _ := asked.Get("kind").(string)
		return s.Entries(kind)
	case "export":
		at := s.stamp(0)
		entries, err := s.Entries("")
		if err != nil {
			return nil, err
		}
		pause, err := s.Pause()
		exported := pyjson.Obj("exported_at", at, "entries", entries, "pause", pause)
		if err != nil {
			return nil, err
		}
		listed := []any{}
		for _, entry := range exported.Get("entries").([]*pyjson.Object) {
			listed = append(listed, Listed(entry))
		}
		return []any{exported, listed}, nil
	}
	file, err := os.OpenFile(s.path("journal.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	_, err = file.WriteString(asked.Text("cut"))
	return nil, err
}

func TestTheMemorysLivesArePythons(t *testing.T) {
	reference.Each(t, "lives", func(c struct {
		Steps []step            `json:"steps"`
		Files map[string]string `json:"files"`
	}) error {
		folder := t.TempDir()
		var at float64
		var lines [][2]string
		secrets := &logging.Secrets{}
		s := New(folder, func() time.Time { return time.UnixMicro(int64(at * 1e6)) }, secrets.Redact,
			slog.New(slog.NewJSONHandler(warned{&lines}, nil)))
		for i, one := range c.Steps {
			at, lines = one.At, [][2]string{}
			value, err := pyjson.Unmarshal(one.Asked)
			if err != nil {
				return err
			}
			asked := value.(*pyjson.Object)
			got, err := play(s, asked)
			what := fmt.Sprintf("step %d %s", i, one.Asked)
			switch {
			case one.Refused != nil:
				if err == nil {
					return reference.Different(what+" refused", "nothing", one.Refused)
				}
				if said := refused(err); fmt.Sprint(said) != fmt.Sprint(one.Refused) {
					return reference.Different(what, said, one.Refused)
				}
			case err != nil:
				return reference.Different(what, err.Error(), *one.Gave)
			case text(got) != *one.Gave:
				return reference.Different(what, text(got), *one.Gave)
			}
			if fmt.Sprint(lines) != fmt.Sprint(one.Warned) {
				return reference.Different(what+" warned", lines, one.Warned)
			}
			if files := filesOf(s.root, false); fmt.Sprint(files) != fmt.Sprint(one.Files) {
				return reference.Different(what+" files", files, one.Files)
			}
		}
		if files := filesOf(s.root, true); fmt.Sprint(files) != fmt.Sprint(c.Files) {
			return reference.Different("the files at the end", files, c.Files)
		}
		return nil
	})
}

func TestAFullMemoryIsPythons(t *testing.T) {
	reference.Each(t, "full", func(c struct {
		Refused [][]string `json:"refused"`
	}) error {
		s := New(t.TempDir(), time.Now, func(text string) string { return text }, slog.New(slog.DiscardHandler))
		me := Operator("10.0.0.1")
		save := func(name string) error {
			_, _, err := s.Save(me, name, Change{Kind: "lesson", Description: "d", Body: "b"})
			return err
		}
		for number := range MaxEntries {
			if err := save(fmt.Sprintf("note-%d", number)); err != nil {
				return err
			}
		}
		first := refused(save("one-more"))
		if _, err := s.Forget(me, "note-3", int64(1), ""); err != nil {
			return err
		}
		seq, err := s.Seq()
		if err != nil {
			return err
		}
		if err := save("one-more"); err != nil {
			return err
		}
		_, err = s.Restore(me, seq)
		if got := [][]string{first, refused(err)}; fmt.Sprint(got) != fmt.Sprint(c.Refused) {
			return reference.Different("a full memory", got, c.Refused)
		}
		return nil
	})
}
