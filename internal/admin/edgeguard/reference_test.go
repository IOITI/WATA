package edgeguard

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

type row struct {
	Rule   *string
	At     string
	Result float64
}

// rowsOf reads positions written "rule at result", the rule empty for one opened from no rule's signal.
func rowsOf(t *testing.T, texts []string) []row {
	t.Helper()
	var found []row
	for _, text := range texts {
		rule, rest, _ := strings.Cut(text, " ")
		at, result, _ := strings.Cut(rest, " ")
		value, err := strconv.ParseFloat(result, 64)
		if err != nil {
			t.Fatal(err)
		}
		one := row{At: at, Result: value}
		if rule != "" {
			one.Rule = &rule
		}
		found = append(found, one)
	}
	return found
}

type step struct {
	Now, Config     string
	Rows, Later     int
	Down, Paused    bool
	Resumed, During *string
}

// made keeps what Edge Watch asks of the database, and answers as Python's own evening did.
type made struct {
	down    error // a failure of the database, as the real one says it
	calls   []any
	rows    []row
	step    step
	paused  bool
	resumed time.Time
}

func (d *made) asked(call ...any) error {
	d.calls = append(d.calls, call)
	if d.step.Down {
		return d.down
	}
	return nil
}

func at(text string) time.Time {
	moment, _, err := pytime.Parse(text)
	if err != nil {
		panic(err)
	}
	return moment
}

func (d *made) ResumedAt(context.Context) (time.Time, error) {
	if err := d.asked("resumed_at"); err != nil {
		return time.Time{}, err
	}
	return d.resumed, nil
}

func (d *made) ClosedSince(_ context.Context, since time.Time, leavingOut []string) ([]*pyjson.Object, error) {
	if err := d.asked("closed_since", pytime.ISO(since.UTC()), append([]string{}, leavingOut...)); err != nil {
		return nil, err
	}
	var found []*pyjson.Object
	for _, one := range d.rows {
		if !at(one.At).Before(since) && (one.Rule == nil || !slices.Contains(leavingOut, *one.Rule)) {
			found = append(found, pyjson.Obj("execution_time_close", at(one.At), "position_total_performance_percent", one.Result))
		}
	}
	return found, nil
}

func (d *made) RulesClosedSince(_ context.Context, rules []string, since time.Time) ([]*pyjson.Object, error) {
	if err := d.asked("rules_closed_since", rules, pytime.ISO(since.UTC())); err != nil {
		return nil, err
	}
	var found []*pyjson.Object
	for _, one := range d.rows {
		if one.Rule != nil && slices.Contains(rules, *one.Rule) && !at(one.At).Before(since) {
			found = append(found, pyjson.Obj("rule_id", *one.Rule, "execution_time_close", at(one.At),
				"position_total_performance_percent", float64(one.Result)))
		}
	}
	return found, nil
}

func (d *made) Pause(_ context.Context, _, judgedAfter time.Time) (bool, error) {
	if d.step.During != nil {
		d.resumed = at(*d.step.During)
	}
	if err := d.asked("pause", pytime.ISO(judgedAfter.UTC())); err != nil {
		return false, err
	}
	if d.paused || d.resumed.After(judgedAfter) {
		return false, nil
	}
	d.paused = true
	return true, nil
}

// databaseDown is a failure of the database as the real one says it: of a server that is not there.
func databaseDown(t *testing.T) error {
	t.Helper()
	db, err := postgres.Open("postgresql://nobody@127.0.0.1:1/nothing", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err == nil {
		defer db.Close()
		_, err = db.RiskState(t.Context())
	}
	if !postgres.Failed(err) {
		t.Fatalf("no failure of the database: %v", err)
	}
	return err
}

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func put(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func contents(path string) string {
	found, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		return err.Error()
	}
	return string(found)
}

// short is the judgements without their cones, each path by its length and its end, as Python's answers hold them.
func short(judged *pyjson.Object) *pyjson.Object {
	entry := func(value any) {
		found, is := value.(*pyjson.Object)
		if !is {
			return
		}
		found.Delete("cone")
		tracks := found.In("tracks")
		for name := range tracks.Keys() {
			track := tracks.In(name)
			path := track.List("path")
			track.Set("path", path[max(0, len(path)-2):]).Set("path_length", len(path))
		}
	}
	entry(judged.Get("live"))
	rules := judged.In("rules")
	for owner := range rules.Keys() {
		entry(rules.Get(owner))
	}
	return judged
}

func TestPythonLivesTheSameEvenings(t *testing.T) {
	var configs, runs *pyjson.Object
	reference.Each(t, "pool", func(c struct {
		Configs map[string]string
		Runs    map[string]map[string]string
	}) error {
		configs, runs = &pyjson.Object{}, &pyjson.Object{}
		for name, content := range c.Configs {
			configs.Set(name, content)
		}
		for run, files := range c.Runs {
			of := &pyjson.Object{}
			for name, content := range files {
				of.Set(name, content)
			}
			runs.Set(run, of)
		}
		return nil
	})
	if configs == nil {
		t.Skip("no pool of runs is kept here")
	}
	down := databaseDown(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	reference.Each(t, "evenings", func(c struct {
		Rules, References, Index string
		Rows                     []string
		Steps                    []step
		Answers                  []string
	}) error {
		folder := t.TempDir()
		root, config := filepath.Join(folder, "backtests"), filepath.Join(folder, "config.json")
		for run, files := range runs.All() {
			for name, content := range files.(*pyjson.Object).All() {
				put(t, root, "runs/"+run+"/"+name, content.(string))
			}
		}
		put(t, root, "paper/references.json", c.References)
		put(t, root, "paper/index.json", c.Index)
		put(t, folder, "ta/rules.json", c.Rules)
		put(t, folder, "config.json", configs.Text(c.Steps[0].Config))
		rows := rowsOf(t, c.Rows)
		database := &made{down: down}
		said, clock := []any{}, time.Time{}
		watch := &Watch{
			Runs:    backtests.New(backtests.Options{Folder: root, Config: config, Code: "c", Log: quiet}),
			Records: database, Rules: pine.NewRules(pine.NewScripts(filepath.Join(folder, "ta"))), ConfigPath: config,
			Notify: func(_ context.Context, text string) error {
				said = append(said, []any{"telegram", text})
				return nil
			},
			Publish: func(kind string, data *pyjson.Object) { said = append(said, []any{"publish", kind, data}) },
			Audit:   filepath.Join(folder, "audit.jsonl"), Log: quiet, Now: func() time.Time { return clock },
		}
		for number, step := range c.Steps {
			put(t, folder, "config.json", configs.Text(step.Config))
			clock = at(step.Now)
			database.step, database.rows = step, rows[:step.Rows]
			database.paused = database.paused || step.Paused
			database.resumed = time.Time{}
			if step.Resumed != nil {
				database.resumed = at(*step.Resumed)
			}
			database.calls, said = []any{}, []any{}
			if err := watch.Tick(t.Context()); err != nil {
				return err
			}
			judged, err := watch.Judgements(t.Context(), time.Hour)
			if err != nil {
				return err
			}
			clock = clock.Add(time.Duration(step.Later) * time.Second)
			health := []any{}
			if entry, is := watch.Health(t.Context()); is {
				health = append(health, []any{string(entry.Status), entry.Detail})
			}
			audited := []any{}
			for _, line := range splitLines(contents(watch.Audit)) {
				found := read(t, line).(*pyjson.Object)
				found.Delete("at")
				audited = append(audited, found)
			}
			models := []string{}
			listed, _ := os.ReadDir(filepath.Join(root, "edge_watch", "models"))
			for _, one := range listed {
				models = append(models, one.Name())
			}
			shortened := short(judged.Object())
			got := pyjson.Obj("calls", database.calls, "said", said, "verdicts", verdicts(shortened),
				"judged", fmt.Sprintf("%x", sha256.Sum256([]byte(inPython(shortened)))),
				"kept", contents(filepath.Join(root, "edge_watch", "said.json")), "audit", audited,
				"health", health, "models", models)
			want := read(t, c.Answers[number]).(*pyjson.Object)
			for name, value := range want.All() {
				if found, expected := inPython(got.Get(name)), written(value); found != expected {
					return reference.Different(name+" of step "+written(number)+" "+c.Rules+" "+c.References,
						clip(found, expected), clip(expected, found))
				}
			}
		}
		return nil
	})
}

// inPython is an answer of the Go in the words of the Python's.
func inPython(value any) string { return reference.Spaced(reference.Uncounted(written(value))) }

// verdicts are each track's, for a difference to say more than a digest does.
func verdicts(judged *pyjson.Object) []any {
	found := []any{}
	add := func(value any) {
		entry, is := value.(*pyjson.Object)
		if !is {
			return
		}
		for name := range entry.In("tracks").Keys() {
			track := entry.In("tracks").In(name)
			found = append(found, []any{entry.Get("owner"), name, track.Get("verdict"), track.Get("n")})
		}
	}
	add(judged.Get("live"))
	for owner := range judged.In("rules").Keys() {
		add(judged.In("rules").Get(owner))
	}
	return found
}

// clip is a text from a little before where it stops being the other.
func clip(text, other string) string {
	i := 0
	for i < len(text) && i < len(other) && text[i] == other[i] {
		i++
	}
	return text[max(0, i-200):min(len(text), i+200)]
}

func splitLines(text string) []string {
	var found []string
	for line := range strings.Lines(text) {
		found = append(found, strings.TrimSuffix(line, "\n"))
	}
	return found
}
