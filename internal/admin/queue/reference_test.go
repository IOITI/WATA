package queue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

type step struct {
	At      float64           `json:"at"`
	Asked   json.RawMessage   `json:"asked"`
	Gave    *string           `json:"gave"`
	Refused []string          `json:"refused"`
	Files   map[string]string `json:"files"`
}

func (s *step) refusedAs(err error) []string {
	name := "Exception"
	switch {
	case refuse.Is(err, refuse.Invalid):
		name = "InvalidRequest"
	case refuse.Is(err, refuse.NotPossible):
		name = "NotPossible"
		if len(s.Refused) > 0 && s.Refused[0] == "QueueConflict" {
			name = "QueueConflict"
		}
	}
	return []string{name, err.Error()}
}

func filesOf(q *Queue, whole bool) map[string]string {
	content, err := os.ReadFile(q.path)
	if err != nil {
		return map[string]string{}
	}
	if !whole {
		sum := sha256.Sum256(content)
		content = []byte(hex.EncodeToString(sum[:])[:16])
	}
	return map[string]string{file: string(content)}
}

func text(value any) string {
	if list, is := value.([]*pyjson.Object); is && list == nil {
		value = []any{}
	}
	if list, is := value.([]string); is && list == nil {
		value = []any{}
	}
	if object, is := value.(*pyjson.Object); is && object == nil {
		value = nil
	}
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

// said is what Python's queue gives: the revision, then the item the change was about.
func said(revision string, item *pyjson.Object, err error) (any, error) {
	whole := pyjson.Obj("revision", revision)
	if item != nil {
		whole.Set("item", item)
	}
	return whole, err
}

func play(q *Queue, asked *pyjson.Object) (any, error) {
	today := pytime.NewDate(2026, time.December, 10)
	textOf := func(key string) string { s, _ := asked.Get(key).(string); return s }
	revision := func() *string {
		if s, is := asked.Get("revision").(string); is {
			return &s
		}
		return nil
	}
	tired := map[string]bool{}
	for _, family := range asked.List("tired") {
		tired[family.(string)] = true
	}
	switch asked.Text("step") {
	case "add":
		return said(q.Add(asked.In("fields"), Filed{By: textOf("by"), Conversation: textOf("conversation"),
			Source: textOf("source"), Today: today, Revision: revision()}))
	case "edit":
		edit := Edit{Fields: asked.In("fields"), Today: today}
		if s, is := asked.Get("state").(string); is {
			edit.State = &s
		}
		if n, is := pyjson.Whole(asked.Get("move")); is {
			move := int(n)
			edit.Move = &move
		}
		return said(q.Edit(textOf("id"), textOf("revision"), edit))
	case "remove":
		after, err := q.Remove(textOf("id"), textOf("revision"))
		return pyjson.Obj("revision", after), err
	case "next":
		return q.Next(tired), nil
	case "take":
		item, err := q.Take(textOf("id"), textOf("conversation"))
		if err != nil {
			return nil, err
		}
		revision, err := q.Load(nil)
		return pyjson.Obj("revision", revision.Get("revision"), "item", item), err
	case "take_next":
		return q.TakeNext(tired)
	case "started":
		return nil, q.Started(textOf("id"), textOf("conversation"))
	case "put_back":
		return nil, q.PutBack(textOf("id"))
	case "settle":
		return q.Settle(textOf("conversation"), Settled{Done: asked.Get("done") == true, Experiment: textOf("experiment"),
			Conclusion: textOf("conclusion")})
	case "taken":
		return q.Taken(), nil
	case "stale":
		return q.StaleStarts()
	}
	return q.Load(tired)
}

func TestTheQueuesLivesArePythons(t *testing.T) {
	reference.Each(t, "lives", func(c struct {
		Kept  int               `json:"kept"`
		Steps []step            `json:"steps"`
		Files map[string]string `json:"files"`
	}) error {
		var at float64
		q := New(t.TempDir(), func() time.Time { return time.UnixMicro(int64(at * 1e6)) })
		if c.Kept != keptSettled {
			q.keep = c.Kept
		}
		ids := 0
		q.id = func() string { ids++; return fmt.Sprintf("q%08x", ids) }
		for i, one := range c.Steps {
			at = one.At
			value, err := pyjson.Unmarshal(one.Asked)
			if err != nil {
				return err
			}
			got, err := play(q, floats(value).(*pyjson.Object))
			what := fmt.Sprintf("step %d %s", i, one.Asked)
			switch {
			case one.Refused != nil:
				if err == nil {
					return reference.Different(what+" refused", "nothing", one.Refused)
				}
				if said := one.refusedAs(err); fmt.Sprint(said) != fmt.Sprint(one.Refused) {
					return reference.Different(what, said, one.Refused)
				}
			case err != nil:
				return reference.Different(what, err.Error(), *one.Gave)
			case text(got) != *one.Gave:
				return reference.Different(what, text(got), *one.Gave)
			}
			if files := filesOf(q, false); fmt.Sprint(files) != fmt.Sprint(one.Files) {
				return reference.Different(what+" files", files, one.Files)
			}
		}
		if files := filesOf(q, true); fmt.Sprint(files) != fmt.Sprint(c.Files) {
			return reference.Different("the file at the end", files, c.Files)
		}
		return nil
	})
}

// floats gives back the floats of a question, which a reference writes as float.hex() does.
func floats(value any) any {
	switch v := value.(type) {
	case string:
		if strings.HasPrefix(v, "0x") || strings.HasPrefix(v, "-0x") {
			if number, err := strconv.ParseFloat(v, 64); err == nil {
				return number
			}
		}
	case []any:
		for i := range v {
			v[i] = floats(v[i])
		}
	case *pyjson.Object:
		for key, one := range v.All() {
			v.Set(key, floats(one))
		}
	}
	return value
}

func TestTheCapsArePythons(t *testing.T) {
	reference.Each(t, "caps", func(c struct {
		Said []struct {
			Gave    *string  `json:"gave"`
			Refused []string `json:"refused"`
		} `json:"said"`
	}) error {
		q := New(t.TempDir(), func() time.Time { return time.Unix(1_796_000_000, 0) })
		n := 0
		add := func(by, conversation, title string) error {
			_, item, err := q.Add(pyjson.Obj("title", title, "hypothesis", "h", "family", "f"),
				Filed{By: by, Conversation: conversation, Today: pytime.NewDate(2026, time.December, 10)})
			one := c.Said[n]
			n++
			switch {
			case one.Refused != nil:
				if err == nil || err.Error() != one.Refused[1] {
					return reference.Different(title, err, one.Refused)
				}
			case err != nil:
				return reference.Different(title, err.Error(), *one.Gave)
			case text(item.Get("title")) != *one.Gave:
				return reference.Different(title, text(item.Get("title")), *one.Gave)
			}
			return nil
		}
		for number := range 5 {
			if err := add("agent:c", "c", fmt.Sprintf("one %d", number)); err != nil {
				return err
			}
		}
		for number := range AgentWaiting {
			if err := add(fmt.Sprintf("agent:%d", number), strconv.Itoa(number), fmt.Sprintf("two %d", number)); err != nil {
				return err
			}
		}
		if err := add("claude:x", "", "three"); err != nil {
			return err
		}
		return add("operator", "", "four")
	})
}

func TestTheTiredFamiliesArePythons(t *testing.T) {
	reference.Each(t, "tired", func(c struct {
		Record json.RawMessage `json:"record"`
		Want   []string        `json:"want"`
	}) error {
		value, err := pyjson.Unmarshal(c.Record)
		if err != nil {
			return err
		}
		record, _ := value.(*pyjson.Object)
		got := slices.Sorted(maps.Keys(Tired(record)))
		if fmt.Sprint(got) != fmt.Sprint(c.Want) {
			return reference.Different(string(c.Record), got, c.Want)
		}
		return nil
	})
}
