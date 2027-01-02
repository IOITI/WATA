package forward

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
)

var runID = regexp.MustCompile(`\d{8}-\d{6}-[0-9a-f]{6}`)

// plan is what a step does to the folder before the checks catch up.
type plan struct {
	Later, Hour          int
	Finish               []any
	Stop, Remake, Remove *int
	Busy, Nightly, Down  bool
	Empty                bool
	Box                  *string
	Favourite, Reference bool
}

// named gives the ids of the runs a play makes by the order they appear in: they are drawn at random.
type named struct {
	known map[string]bool
	names map[string]string
}

func (n *named) text(text string) string {
	return runID.ReplaceAllStringFunc(text, func(run string) string {
		if n.known[run] {
			return run
		}
		if n.names[run] == "" {
			n.names[run] = fmt.Sprintf("made-%d", len(n.names)+1)
		}
		return n.names[run]
	})
}

// numbered draws the checks' ids as the Python play does: one, two, three.
type numbered struct{ last uint32 }

func (n *numbered) Read(into []byte) (int, error) {
	n.last++
	binary.BigEndian.PutUint32(into, n.last)
	return len(into), nil
}

type playing struct {
	t            *testing.T
	folder, root string
	now          time.Time
	lock         sync.Mutex
	said         []any
	step         plan
	lines        int
	seen         map[string]bool
	names        *named
	down         error
	ids          numbered
	runs         *backtests.Runs
	checks       *Checks
}

func (p *playing) write(path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *playing) read(parts ...string) string {
	content, err := os.ReadFile(filepath.Join(append([]string{p.root}, parts...)...))
	if err != nil {
		return ""
	}
	return string(content)
}

func (p *playing) say(what ...any) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.said = append(p.said, what)
}

// made is the backtests and the checks as a restart finds them.
func (p *playing) made() {
	config := filepath.Join(p.folder, "config.json")
	log := slog.New(slog.DiscardHandler)
	now := func() time.Time { return p.now }
	p.runs = backtests.New(backtests.Options{Folder: p.root, Prices: filepath.Join(p.folder, "prices"), Config: config,
		Code: "c", Log: log, Now: now})
	journal := experiments.Open(filepath.Join(p.root, "_research", "experiments.jsonl"),
		filepath.Join(p.root, "_research", "lockbox.json"), now)
	p.checks = &Checks{
		Runs: p.runs, Journal: journal, ConfigPath: config, Log: log, Now: now, Random: &p.ids,
		NightlyDue: func(time.Time) (bool, error) { return p.step.Nightly, nil },
		Notify: func(_ context.Context, text string) error {
			p.say("telegram", text)
			return nil
		},
		Publish: func(kind string, data *pyjson.Object) { p.say("publish", kind, data) },
		Again: func(_ context.Context, template string, first, last pytime.Date, _ *time.Location) (*backtests.Again, error) {
			again := &backtests.Again{First: first, Last: last}
			request, err := p.runs.RequestOf(template)
			if err != nil || request.In("source").Get("kind") != "journal" {
				return again, err
			}
			if p.step.Down {
				return nil, p.down
			}
			again.Positions = []*pyjson.Object{}
			if !p.step.Empty {
				again.Signals = []*pyjson.Object{pyjson.Obj("action", "long", "signal_uuid", "a"),
					pyjson.Obj("action", "short", "signal_uuid", "b")}
			}
			return again, nil
		},
	}
}

func (p *playing) kept() *pyjson.Object {
	text := p.read("_research", "forward", "checks.json")
	if text == "" {
		return &pyjson.Object{}
	}
	return read(p.t, text).(*pyjson.Object).In("checks")
}

func (p *playing) listed() map[string]bool {
	entries, err := os.ReadDir(filepath.Join(p.root, "runs"))
	if err != nil {
		p.t.Fatal(err)
	}
	found := map[string]bool{}
	for _, entry := range entries {
		found[entry.Name()] = true
	}
	return found
}

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:16] }

// told is everything a step left: what changed, and a digest of all the checks file holds.
func (p *playing) told(extra ...any) string {
	p.checks.Wait()
	events := strings.Split(strings.TrimSuffix(p.read("_research", "experiments.jsonl"), "\n"), "\n")
	journal := []any{}
	for _, line := range events[p.lines:] {
		event := read(p.t, line).(*pyjson.Object)
		event.Delete("at")
		event.Delete("id")
		journal = append(journal, event)
	}
	p.lines = len(events)
	runs := p.listed()
	asked, gone := []any{}, []string{}
	var fresh []string
	for run := range runs {
		if !p.seen[run] {
			fresh = append(fresh, run)
		}
	}
	slices.Sort(fresh)
	for _, run := range fresh {
		request, settings := p.read("runs", run, "request.json"), p.read("runs", run, "settings.json")
		name := p.names.text(run)
		asked = append(asked, []any{name, digest(p.names.text(request)), digest(settings),
			p.read("runs", run, "journal.json") != ""})
	}
	var missing []string
	for run := range p.seen {
		if !runs[run] {
			missing = append(missing, run)
		}
	}
	slices.Sort(missing)
	for _, run := range missing {
		gone = append(gone, p.names.text(run))
	}
	slices.Sort(gone)
	p.seen = runs
	checks := p.kept()
	short := []any{}
	for id, value := range checks.All() {
		if strings.HasPrefix(id, "fee") {
			continue
		}
		entry := value.(*pyjson.Object)
		var last, judged any
		if found := entry.In("last"); found != nil {
			run := found.Get("run")
			if text, is := run.(string); is {
				run = p.names.text(text)
			}
			last = []any{found.Get("to"), run, found.Get("error"), found.Get("settled")}
		}
		candidate := p.names.text(entry.Text("candidate"))
		if found := entry.In("judgement"); found != nil {
			judged = []any{found.Get("verdict"), found.Get("n")}
		}
		days := entry.List("days")
		history := entry.List("history")
		short = append(short, []any{id[len(id)-2:], entry.Get("state"), entry.Get("why"), candidate, last, judged,
			len(days), entry.Get("said"), len(history), entry.In("champion").Len()})
	}
	models := []string{}
	if found, err := os.ReadDir(filepath.Join(p.root, "_research", "forward", "models")); err == nil {
		for _, one := range found {
			models = append(models, one.Name())
		}
	}
	p.lock.Lock()
	said := slices.Clone(p.said)
	p.said = nil
	p.lock.Unlock()
	slices.SortStableFunc(said, func(a, b any) int { return strings.Compare(written(a), written(b)) })
	if said == nil {
		said = []any{}
	}
	out := pyjson.Obj("said", said, "journal", journal, "checks", short, "new", asked, "gone", gone, "models", models)
	for i := 0; i < len(extra); i += 2 {
		out.Set(extra[i].(string), extra[i+1])
	}
	text := reference.Uncounted(p.names.text(written(out)))
	whole := read(p.t, text).(*pyjson.Object)
	return written(whole.Set("file", digest(reference.Uncounted(p.names.text(written(checks))))))
}

// finish makes the check's run end as the plan says: a tested day for each weekday it was asked over.
func (p *playing) finish(run string, how []any) {
	folder := filepath.Join(p.root, "runs", run)
	state := how[0].(string)
	if state == "removed" {
		if err := os.RemoveAll(folder); err != nil {
			p.t.Fatal(err)
		}
		return
	}
	p.write(filepath.Join(folder, "status.json"), written(pyjson.Obj("state", state)))
	if state != "done" {
		return
	}
	number := func(value any) int64 {
		figure, is := value.(float64)
		if !is {
			p.t.Fatalf("not a number: %v", value)
		}
		return int64(figure)
	}
	seed, mean, perDay := number(how[1]), number(how[2]), number(how[3])
	request := read(p.t, p.read("runs", run, "request.json")).(*pyjson.Object)
	first, err := pytime.ParseDate(request.Text("from"))
	if err != nil {
		p.t.Fatal(err)
	}
	last, err := pytime.ParseDate(request.Text("to"))
	if err != nil {
		p.t.Fatal(err)
	}
	trades, records, at := []any{}, []any{}, int64(0)
	for day := first; !day.After(last); day = day.Add(1) {
		if day.Weekend() {
			continue
		}
		sum := int64(0)
		for slot := range perDay {
			cents := mean + (seed*7919+at*104729+slot*1299709)%601 - 300
			sum += cents
			trades = append(trades, pyjson.Obj("day", day.String(), "performance_percent", float64(cents)/100,
				"exit", pyjson.Obj("filled_at", fmt.Sprintf("%sT%02d:30:00Z", day, 9+slot))))
		}
		status := "tested"
		if (seed+at)%19 == 0 {
			status = "closed"
		}
		records = append(records, pyjson.Obj("day", day.String(), "status", status, "day_percent", float64(sum)/100,
			"trades", perDay))
		at++
	}
	p.write(filepath.Join(folder, "trades.json"), written(trades))
	p.write(filepath.Join(folder, "days.json"), written(records))
	p.write(filepath.Join(folder, "summary.json"), `{"made_with": {"code": "c"}, "figures": {}}`)
}

func TestPythonPlaysTheSameChecks(t *testing.T) {
	db, err := postgres.Open("postgresql://nobody@127.0.0.1:1/nothing", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, down := db.RiskState(t.Context())
	if !postgres.Failed(down) {
		t.Fatalf("no failure of the database: %v", down)
	}
	var pool map[string]map[string]string
	reference.Each(t, "pool", func(c struct{ Runs map[string]map[string]string }) error {
		pool = c.Runs
		return nil
	})
	reference.Each(t, "plays", func(c struct {
		Config, Journal, Paper string
		Kinds, Files           map[string]string
		Starts                 [][]string
		Filler                 int
		Steps                  []plan
		Answers                []string
	}) error {
		folder := t.TempDir()
		p := &playing{t: t, folder: folder, root: filepath.Join(folder, "backtests"), down: down,
			now: time.Date(2026, 11, 4, 21, 0, 0, 0, time.UTC), names: &named{known: map[string]bool{}, names: map[string]string{}}}
		p.write(filepath.Join(folder, "config.json"), c.Config)
		for name, content := range c.Files {
			p.write(filepath.Join(p.root, name), content)
		}
		for run, kind := range c.Kinds {
			for name, content := range pool[kind] {
				p.write(filepath.Join(p.root, "runs", run, name), content)
			}
		}
		p.write(filepath.Join(p.root, "_research/experiments.jsonl"), c.Journal)
		p.write(filepath.Join(p.root, "paper/index.json"), c.Paper)
		if c.Filler > 0 {
			p.write(filepath.Join(p.root, "_research/forward/checks.json"), filler(c.Filler))
		}
		for _, run := range []string{"20261102-000000-00000a", "20261102-000000-00000b"} {
			p.names.known[run] = true
		}
		for n := range 100 {
			p.names.known[fmt.Sprintf("20261001-100000-%06x", n)] = true
			p.names.known[fmt.Sprintf("20261002-100000-%06x", n)] = true
		}
		p.lines, p.seen = strings.Count(c.Journal, "\n"), p.listed()

		var answered, started []string
		differs := func(extra string) error {
			i := len(answered) - 1
			if i >= len(c.Answers) || answered[i] != c.Answers[i] {
				want := ""
				if i < len(c.Answers) {
					want = c.Answers[i]
				}
				got := answered[i]
				at := 0
				for at < min(len(got), len(want)) && got[at] == want[at] {
					at++
				}
				from := max(0, at-200)
				return reference.Different(fmt.Sprintf("answer %d %s", i, extra), got[from:], want[from:])
			}
			return nil
		}
		p.made()
		for _, start := range c.Starts {
			var refused any
			entry, err := p.checks.Start(t.Context(), start[0], start[1], "operator")
			if err != nil {
				refused = err.Error()
			} else {
				started = append(started, entry.Text("id"))
			}
			answered = append(answered, p.told("refused", refused))
			if err := differs(start[0] + " " + start[1]); err != nil {
				return err
			}
		}
		for _, step := range c.Steps {
			p.now = p.now.AddDate(0, 0, step.Later)
			p.now = time.Date(p.now.Year(), p.now.Month(), p.now.Day(), step.Hour, 0, 0, 0, time.UTC)
			p.step = step
			entries := []*pyjson.Object{}
			for _, id := range started {
				entries = append(entries, p.kept().In(id))
			}
			if len(step.Finish) > 0 {
				for _, entry := range entries {
					last := entry.In("last")
					run, _ := last.Get("run").(string)
					if run != "" && !pyjson.Truthy(last.Get("settled")) {
						if _, err := os.Stat(filepath.Join(p.root, "runs", run)); err == nil {
							p.finish(run, step.Finish)
						}
					}
				}
			}
			chosen := func(i *int) *pyjson.Object {
				if i == nil || len(entries) == 0 {
					return nil
				}
				return entries[*i%len(entries)]
			}
			if entry := chosen(step.Remake); entry != nil {
				old, again := entry.Text("candidate"), fmt.Sprintf("20261002-100000-%06x", len(answered))
				source, made := filepath.Join(p.root, "runs", old), filepath.Join(p.root, "runs", again)
				_, there := os.Stat(source)
				if _, taken := os.Stat(made); there == nil && taken != nil {
					if err := os.CopyFS(made, fs.FS(os.DirFS(source))); err != nil {
						return err
					}
					p.write(filepath.Join(source, "remade.json"), written(pyjson.Obj("by", again)))
				}
			}
			if entry := chosen(step.Remove); entry != nil {
				if err := os.RemoveAll(filepath.Join(p.root, "runs", entry.Text("candidate"))); err != nil {
					return err
				}
			}
			if step.Favourite || step.Reference {
				for _, entry := range entries {
					run, _ := entry.Get("last_run_settled").(string)
					if run == "" {
						continue
					}
					if _, err := os.Stat(filepath.Join(p.root, "runs", run)); err != nil {
						continue
					}
					if step.Favourite {
						request := read(t, p.read("runs", run, "request.json")).(*pyjson.Object)
						p.write(filepath.Join(p.root, "runs", run, "request.json"), written(request.Set("favourite", true)))
					} else {
						p.write(filepath.Join(p.root, "paper/references.json"), written(pyjson.Obj("live", run)))
					}
				}
			}
			if step.Box != nil {
				p.write(filepath.Join(p.root, "_research/lockbox.json"), *step.Box)
			}
			p.seen = p.listed()
			p.made()
			if step.Busy {
				// Whatever comes of it: a run of the operator's waits in the line.
				_, _ = p.runs.Extend(c.Starts[0][1], &backtests.Again{
					First: day(t, "2026-09-01"), Last: day(t, "2026-09-02"), Name: "Busy",
					Nightly: pyjson.Obj("configuration", "x"), Signals: []*pyjson.Object{pyjson.Obj("action", "long")},
					Positions: []*pyjson.Object{}})
				p.seen = p.listed()
			}
			var stopped any
			if step.Stop != nil && len(started) > 0 {
				if _, err := p.checks.Stop(started[*step.Stop%len(started)]); err != nil {
					stopped = err.Error()
				}
			}
			asked, err := p.checks.CatchUp(context.Background())
			if err != nil {
				return err
			}
			count := 0
			if asked {
				count = 1
			}
			answered = append(answered, p.told("asked", count, "stopped", stopped))
			if err := differs(written(pyjson.Obj("hour", step.Hour, "later", step.Later))); err != nil {
				return err
			}
		}
		whole := []any{}
		for _, id := range started {
			one, err := p.checks.Check(id)
			if err != nil {
				return err
			}
			whole = append(whole, one)
		}
		active := 0
		for _, entry := range p.checks.entries() {
			if entry.Get("state") == Active {
				active++
			}
		}
		last := []any{active}
		for _, part := range []any{p.checks.All(), whole, p.checks.Board(), p.checks.OfExperiments()} {
			last = append(last, digest(reference.Uncounted(p.names.text(written(part)))))
		}
		answered = append(answered, written(last))
		return differs("at the end")
	})
}

// filler are checks there already, their candidates gone.
func filler(count int) string {
	checks := &pyjson.Object{}
	for n := range count {
		id := fmt.Sprintf("f%08x", 0xee000000+n)
		checks.Set(id, pyjson.Obj("id", id, "experiment", fmt.Sprintf("old%d", n), "title", "Old", "family", "old",
			"made_via", nil, "candidate", "20261001-100000-00005a", "first_candidate", "20261001-100000-00005a",
			"start", "2026-11-03", "state", "active", "started_at", "2026-11-01T00:00:00Z", "by", nil, "ended_at", nil,
			"why", nil, "last", nil, "judgement", nil, "path", []any{}, "days", []any{}, "said", nil, "history", []any{}))
	}
	return written(pyjson.Obj("checks", checks))
}

func day(t *testing.T, text string) pytime.Date {
	t.Helper()
	found, err := pytime.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return found
}
