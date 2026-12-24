package initiative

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
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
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
	if found, is := value.(*pyjson.Object); is && found == nil {
		value = nil
	}
	if found, is := value.(string); is && found == "" {
		value = nil
	}
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

type madeAgent struct {
	ready         bool
	conversations map[string]*pyjson.Object
	asked         []any
	refusing      string
	count         int
}

func (m *madeAgent) Ready() bool { return m.ready }

func (m *madeAgent) Conversation(_ context.Context, id string) (*pyjson.Object, error) {
	if found := m.conversations[id]; found != nil {
		return found, nil
	}
	return nil, refuse.NotFoundf("No conversation %s", id)
}

func (m *madeAgent) Create(_ context.Context, ask Ask) (string, error) {
	m.asked = append(m.asked, pyjson.Obj("subject", ask.Subject, "prompt", ask.Prompt, "by", ask.By, "model", ask.Model,
		"effort", ask.Effort, "job", ask.Job, "debrief", ask.Debrief))
	switch {
	case m.refusing == "paused":
		return "", refuse.NotPossiblef("The AI agent is paused")
	case m.refusing == "invalid":
		return "", refuse.Invalidf("Nothing is there: it's gone")
	case m.refusing == "gone" && ask.Subject.Get("kind") == "run":
		return "", refuse.NotFoundf("No backtest")
	}
	m.count++
	id := fmt.Sprintf("c%d", m.count)
	m.conversations[id] = pyjson.Obj("status", "queued")
	return id, nil
}

func hashed(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])[:16]
}

type heard struct{ lines *[][2]string }

func (h heard) Write(line []byte) (int, error) {
	var record struct{ Level, Msg string }
	if err := json.Unmarshal(line, &record); err != nil {
		return 0, err
	}
	level := map[string]string{"INFO": "INFO", "WARN": "WARNING", "ERROR": "ERROR"}[record.Level]
	*h.lines = append(*h.lines, [2]string{level, record.Msg})
	return len(line), nil
}

func filesOf(folder string, whole bool) map[string]string {
	found := map[string]string{}
	for _, name := range []string{"debriefs.json", "briefings.json", "triage.json", "dossiers.json", "skeptic.json"} {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		if !whole {
			content = []byte(hashed(content))
		}
		found[name] = string(content)
	}
	return found
}

func given(o *pyjson.Object) agent.Settings {
	on := func(key string) bool { return o.Get(key) == true }
	number := func(key string) float64 { n, _ := pyjson.Real(o.Get(key)); return n }
	job := func(prefix, enabled string) agent.Job {
		return agent.Job{On: on(enabled), Model: o.Text(prefix + "_model"), Effort: o.Text(prefix + "_effort"),
			Dollars: number(prefix + "_max_usd"), Telegram: on(prefix + "_telegram")}
	}
	return agent.Settings{
		Debrief: job("debrief", "debrief_enabled"), Briefing: job("briefing", "briefing_enabled"),
		Before: int(number("briefing_minutes_before")), Triage: job("triage", "triage_enabled"),
		PerDay: int(number("triage_max_per_day")), Dossier: on("dossier_when_ready"),
		Dollars: number("max_request_usd"), Backtests: int(number("max_backtests")),
		Skeptic: job("skeptic", "skeptic_review"),
	}
}

func TestTheLivesOfWhatStartsItselfArePythons(t *testing.T) { livesAre(t, "lives") }

func TestTheBusyDaysOfWhatStartsItselfArePythons(t *testing.T) { livesAre(t, "days") }

func livesAre(t *testing.T, question string) {
	t.Helper()
	reference.Each(t, question, func(c struct {
		Config, Settings json.RawMessage
		Steps            []struct {
			At            int64
			Asked         json.RawMessage
			Gave          *string
			Refused       []string
			Conversations []json.RawMessage
			Told          [][]json.RawMessage
			Logged        [][2]string
			Files         map[string]string
			Journal       *string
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
		now := func() time.Time { return time.Unix(at, 0) }
		made := &madeAgent{ready: true, conversations: map[string]*pyjson.Object{}}
		log := slog.New(slog.NewJSONHandler(heard{&lines}, nil))
		tells := teller.New(filepath.Join(folder, "told"), nil, now, func(s string) string { return s }, log)
		jobs := Jobs{Agent: made, Settings: given(object(c.Settings)), Config: config, Folder: folder, Teller: tells, Now: now}
		var queries []any
		var rules []pine.Rule
		var unmet map[*pyjson.Object]bool
		busy, live, paused := false, false, true
		journalPath := filepath.Join(folder, "journal.jsonl")
		journal := experiments.Open(journalPath, filepath.Join(folder, "lockbox.json"), now)
		debrief := NewDebrief(jobs, "debrief", func(context.Context, pytime.Date) (bool, error) {
			for _, said := range queries {
				count, known := pyjson.Whole(said)
				if !known {
					return false, errors.New("the database is away")
				}
				if count > 0 {
					return false, nil
				}
			}
			return true, nil
		}, log)
		briefing := NewBriefing(jobs, "briefing", log)
		dossiers := NewDossiers(jobs, "dossier", func() ([]pine.Rule, error) { return rules, nil },
			func(_ context.Context, rule *pine.Rule) ([]string, error) {
				if unmet[rule.Kept] {
					return []string{"a week in shadow"}, nil
				}
				return nil, nil
			}, log)
		prompted := func(parts ...any) string { return string(pyjson.MustMarshal(parts, pyjson.Style{Unicode: true})) }
		skeptic := NewSkeptic(jobs, journal, func(e *pyjson.Object) string {
			return "skeptic " + hashed(pyjson.MustMarshal(e, pyjson.Style{Unicode: true}))
		}, log)
		triage := &Triage{Jobs: jobs, Log: log,
			Prompt: func(what string, facts *pyjson.Object, seen int) string {
				return "triage " + prompted(what, facts, seen)
			},
			PausedByGuard: func(context.Context) (bool, error) { return paused, nil },
			Busy:          func() bool { return busy }, LiveRules: func() (bool, error) { return live, nil },
		}
		for i, step := range c.Steps {
			at, lines, made.asked = step.At, [][2]string{}, []any{}
			before := len(tells.Notes())
			asked := object(step.Asked)
			what := fmt.Sprintf("step %d %s", i, asked.Text("step"))
			var got any
			var err error
			switch asked.Text("step") {
			case "debrief":
				queries = asked.List("queries")
				got, err = debrief.CatchUp(t.Context())
			case "briefing":
				got, err = briefing.CatchUp(t.Context())
			case "triage":
				got, err = triage.Look(t.Context(), asked.In("event"))
			case "dossier":
				got, err = dossiers.CatchUp(t.Context())
			case "skeptic":
				got, err = skeptic.CatchUp(t.Context())
			case "end":
				id := asked.Text("conversation")
				if status := asked.Text("status"); status == "" {
					delete(made.conversations, id)
				} else {
					made.conversations[id] = pyjson.Obj("status", status)
				}
				if err := os.WriteFile(filepath.Join(folder, "verdicts.json"), []byte(text(asked.In("verdicts"))), 0o600); err != nil {
					return err
				}
			case "refuse":
				made.refusing = asked.Text("refusing")
			case "world":
				rules, unmet = nil, map[*pyjson.Object]bool{}
				for _, rule := range asked.Objects("rules") {
					rules = append(rules, pine.ReadRule(rule))
					unmet[rule] = len(rule.List("unmet")) > 0
				}
				busy, live, paused = asked.Get("busy") == true, asked.Get("live") == true, asked.Get("paused") == true
				made.ready = asked.Get("ready") == true
			}
			if step.Journal != nil && asked.Text("step") == "journal" {
				if err := os.WriteFile(journalPath, []byte(*step.Journal), 0o600); err != nil {
					return err
				}
			}
			switch {
			case step.Refused != nil:
				if err == nil {
					return reference.Different(what+" refused", "nothing", step.Refused)
				}
			case err != nil:
				return reference.Different(what, err.Error(), *step.Gave)
			case text(got) != *step.Gave:
				return reference.Different(what, text(got), *step.Gave)
			}
			if len(made.asked) != len(step.Conversations) {
				return reference.Different(what+" asked", made.asked, step.Conversations)
			}
			for n, one := range step.Conversations {
				if want := text(decoded(one)); text(made.asked[n]) != want {
					return reference.Different(what+" asked", text(made.asked[n]), want)
				}
			}
			notes := tells.Notes()
			if len(notes)-before != len(step.Told) {
				return reference.Different(what+" told", len(notes)-before, len(step.Told))
			}
			for n, told := range step.Told {
				note := notes[before+n]
				var want []any
				for _, part := range told {
					want = append(want, decoded(part))
				}
				request := note.Get("request")
				got := []any{note.Get("conversation"), note.Get("kind"), note.Get("label"), note.Get("text"), request}
				for _, i := range []int{2, 3} {
					if got[i] == nil {
						got[i] = ""
					}
				}
				if text(got) != text(want) {
					return reference.Different(what+" told", text(got), text(want))
				}
			}
			if fmt.Sprint(lines) != fmt.Sprint(step.Logged) {
				return reference.Different(what+" logged", lines, step.Logged)
			}
			if files := filesOf(folder, false); fmt.Sprint(files) != fmt.Sprint(step.Files) {
				return reference.Different(what+" files", filesOf(folder, true), step.Files)
			}
			if step.Journal != nil && asked.Text("step") == "skeptic" {
				written, _ := os.ReadFile(journalPath)
				if hashed(written) != *step.Journal {
					return reference.Different(what+" journal", string(written), *step.Journal)
				}
			}
		}
		if files := filesOf(folder, false); fmt.Sprint(files) != fmt.Sprint(c.Files) {
			return reference.Different("the files at the end", files, c.Files)
		}
		return nil
	})
}
