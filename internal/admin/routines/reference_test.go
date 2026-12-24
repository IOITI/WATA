package routines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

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

func decoded(raw json.RawMessage) any {
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		panic(err)
	}
	return floats(value)
}

func object(raw json.RawMessage) *pyjson.Object {
	found, _ := decoded(raw).(*pyjson.Object)
	return found
}

func text(value any) string {
	if list, is := value.([]*pyjson.Object); is && list == nil {
		value = []any{}
	}
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

func refused(err error, want []string) []string {
	name := "OSError"
	switch {
	case refuse.Is(err, refuse.Invalid):
		name = "InvalidRequest"
	case refuse.Is(err, refuse.NotPossible):
		name = "NotPossible"
		if len(want) > 0 && want[0] == "RoutineConflict" {
			name = "RoutineConflict"
		}
	}
	return []string{name, err.Error()}
}

func TestWhenRoutinesComeBackIsPythons(t *testing.T) {
	reference.Each(t, "turns", func(c struct {
		Config, Schedule json.RawMessage
		Now              int64
		Due, Next        *string
	}) error {
		config, schedule, now := object(c.Config), object(c.Schedule), time.Unix(c.Now, 0)
		moment, due, err := DueMoment(schedule, config, now)
		if err != nil {
			return err
		}
		next, err := NextTurn(schedule, config, now)
		if err != nil {
			return err
		}
		got, want := [2]string{"", next}, [2]string{}
		if due {
			got[0] = stamp(moment)
		}
		if c.Due != nil {
			want[0] = *c.Due
		}
		if c.Next != nil {
			want[1] = *c.Next
		}
		if got != want {
			return reference.Different(fmt.Sprintf("%s %s %d", c.Config, c.Schedule, c.Now), got, want)
		}
		return nil
	})
}

type bounds struct {
	USD       reference.Float `json:"usd"`
	Backtests int             `json:"backtests"`
	Hours     reference.Float `json:"hours"`
}

func (b bounds) settings() agent.Settings {
	return agent.Settings{TaskDollars: float64(b.USD), TaskBacktests: b.Backtests, TaskHours: float64(b.Hours)}
}

func TestWhatARoutineIsMadeOfIsPythons(t *testing.T) {
	reference.Each(t, "fields", func(c struct {
		Given    json.RawMessage
		Settings bounds
		Gave     *string
		Refused  []string
	}) error {
		got, err := CheckedFields(object(c.Given), c.Settings.settings())
		switch {
		case c.Refused != nil:
			if err == nil || err.Error() != c.Refused[1] {
				return reference.Different(string(c.Given), err, c.Refused)
			}
		case err != nil:
			return reference.Different(string(c.Given), err.Error(), *c.Gave)
		case text(got) != *c.Gave:
			return reference.Different(string(c.Given), text(got), *c.Gave)
		}
		return nil
	})
}

func TestTheTemplatesArePythons(t *testing.T) {
	reference.Each(t, "templates", func(c struct {
		Said []struct {
			Settings bounds
			LuxAlgo  bool `json:"luxalgo"`
			Want     string
		}
	}) error {
		for _, one := range c.Said {
			if got := text(Templates(one.Settings.settings(), one.LuxAlgo)); got != one.Want {
				return reference.Different(fmt.Sprintf("%v %v", one.Settings, one.LuxAlgo), got, one.Want)
			}
		}
		return nil
	})
}

type madeAgent struct {
	conversations map[string]*pyjson.Object
	asked         []any
	refusing      string
	count         int
}

func (m *madeAgent) Ready() bool { return true }

func (m *madeAgent) Conversation(_ context.Context, id string) (*pyjson.Object, error) {
	if found := m.conversations[id]; found != nil {
		return found, nil
	}
	return nil, refuse.NotFoundf("No conversation %s", id)
}

func (m *madeAgent) CreateTask(_ context.Context, task Task) (string, error) {
	var hypothesis any
	if task.Hypothesis != nil {
		hypothesis = task.Hypothesis.Get("id")
	}
	m.asked = append(m.asked, pyjson.Obj("goal", task.Goal, "by", task.By, "budget", task.Budget, "model", task.Model,
		"effort", task.Effort, "hypothesis", hypothesis))
	switch m.refusing {
	case "paused":
		return "", refuse.NotPossiblef("The AI agent is paused")
	case "broken":
		return "", errors.New("The disk is full") //nolint:staticcheck // Python's words
	}
	m.count++
	id := fmt.Sprintf("c%d", m.count)
	m.conversations[id] = pyjson.Obj("status", "running", "task", pyjson.Obj("state", "working"))
	return id, nil
}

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

func filesOf(folder string, whole bool) map[string]string {
	found := map[string]string{}
	for _, name := range []string{file, "research_queue.json"} {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		if !whole {
			sum := sha256.Sum256(content)
			content = []byte(hex.EncodeToString(sum[:])[:16])
		}
		found[name] = string(content)
	}
	return found
}

func TestTheRoutinesLivesArePythons(t *testing.T) {
	reference.Each(t, "lives", func(c struct {
		Config                json.RawMessage
		Queue, Journal, Tired bool
		Steps                 []struct {
			At      int64
			Asked   json.RawMessage
			Gave    *string
			Refused []string
			Tasks   []json.RawMessage
			Told    [][]*string
			Warned  [][2]string
			Files   map[string]string
		}
		Files map[string]string
	}) error {
		folder := t.TempDir()
		config := filepath.Join(folder, "config.json")
		if err := os.WriteFile(config, []byte(text(decoded(c.Config))), 0o600); err != nil {
			return err
		}
		var at int64
		var lines [][2]string
		var tired map[string]bool
		var experiments []*pyjson.Object
		now := func() time.Time { return time.Unix(at, 0) }
		agent := &madeAgent{conversations: map[string]*pyjson.Object{}}
		log := slog.New(slog.NewJSONHandler(warned{&lines}, nil))
		research := queue.New(folder, now)
		tells := teller.New(filepath.Join(folder, "told"), nil, now, func(s string) string { return s }, log)
		routines := &Routines{Store: NewStore(folder, now), Agent: agent, Config: config, Now: now, Log: log, Teller: tells}
		ids := 0
		routines.Store.id = func() string { ids++; return fmt.Sprintf("r%08x", ids) }
		routines.Store.keep = 3
		queueIDs := 0
		research.Numbered(func() string { queueIDs++; return fmt.Sprintf("q%08x", queueIDs) })
		if c.Queue {
			routines.Queue = research
		}
		if c.Journal {
			routines.Experiments = func() ([]*pyjson.Object, error) { return experiments, nil }
		}
		if c.Tired {
			routines.Tired = func(context.Context) (map[string]bool, error) { return tired, nil }
		}
		for i, step := range c.Steps {
			at, lines, agent.asked = step.At, [][2]string{}, []any{}
			before := len(tells.Notes())
			asked := object(step.Asked)
			what := fmt.Sprintf("step %d %s", i, step.Asked)
			textOf := func(key string) string { s, _ := asked.Get(key).(string); return s }
			var got any
			var err error
			switch asked.Text("step") {
			case "save":
				most, _ := pyjson.Whole(asked.Get("most"))
				var revision string
				var routine *pyjson.Object
				revision, routine, err = routines.Store.Save(asked.In("fields"), textOf("revision"), "10.0.0.1", textOf("id"), int(most))
				got = pyjson.Obj("revision", revision, "routine", routine)
			case "remove":
				var revision string
				revision, err = routines.Store.Remove(textOf("id"), textOf("revision"))
				got = pyjson.Obj("revision", revision)
			case "catch_up", "run_now":
				var conversation string
				if asked.Text("step") == "catch_up" {
					conversation, err = routines.CatchUp(t.Context())
				} else {
					conversation, err = routines.RunNow(t.Context(), textOf("id"))
				}
				if conversation != "" {
					got = conversation
				}
			case "end", "ended":
				said := asked.In("said")
				if asked.Text("step") == "end" {
					agent.conversations[textOf("conversation")] = said
					experiments = asked.Objects("experiments")
					if asked.Get("tell") == true {
						err = routines.TaskEnded(textOf("conversation"), said.In("task"))
					}
				} else {
					err = routines.TaskEnded(textOf("conversation"), said)
				}
			case "file":
				var revision string
				var item *pyjson.Object
				revision, item, err = research.Add(asked.In("item"), queue.Filed{By: textOf("by"), Today: pytime.DateOf(now().UTC())})
				got = pyjson.Obj("revision", revision, "item", item)
			case "take":
				var item *pyjson.Object
				item, err = research.TakeNext(nil)
				if item != nil {
					got = item
				}
			case "forget":
				delete(agent.conversations, textOf("conversation"))
			case "refuse":
				agent.refusing = textOf("refusing")
				tired = map[string]bool{}
				for _, family := range asked.List("tired") {
					tired[family.(string)] = true
				}
			}
			switch {
			case step.Refused != nil:
				if err == nil {
					return reference.Different(what+" refused", "nothing", step.Refused)
				}
				if said := refused(err, step.Refused); fmt.Sprint(said) != fmt.Sprint(step.Refused) {
					return reference.Different(what, said, step.Refused)
				}
			case err != nil:
				return reference.Different(what, err.Error(), *step.Gave)
			case text(got) != *step.Gave:
				return reference.Different(what, text(got), *step.Gave)
			}
			if len(agent.asked) != len(step.Tasks) {
				return reference.Different(what+" tasks", text(agent.asked), step.Tasks)
			}
			for n, task := range step.Tasks {
				if want := text(decoded(task)); text(agent.asked[n]) != want {
					return reference.Different(what+" task", text(agent.asked[n]), want)
				}
			}
			notes := tells.Notes()
			if len(notes)-before != len(step.Told) {
				return reference.Different(what+" told", len(notes)-before, len(step.Told))
			}
			for n, told := range step.Told {
				note := notes[before+n]
				if note.Get("conversation") != *told[0] || note.Get("kind") != *told[1] || note.Get("label") != *told[2] {
					return reference.Different(what+" told", text(note), told)
				}
			}
			if fmt.Sprint(lines) != fmt.Sprint(step.Warned) {
				return reference.Different(what+" warned", lines, step.Warned)
			}
			if files := filesOf(folder, false); fmt.Sprint(files) != fmt.Sprint(step.Files) {
				return reference.Different(what+" files", files, step.Files)
			}
		}
		if files := filesOf(folder, true); fmt.Sprint(files) != fmt.Sprint(c.Files) {
			return reference.Different("the files at the end", files, c.Files)
		}
		return nil
	})
}
