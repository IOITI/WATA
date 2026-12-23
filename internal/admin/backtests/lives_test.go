package backtests

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// The lives of the service, as Python lived them: conformance/reference/console_runs.py and console_lives.py.

// world is what each of them starts from: the scripts, and the configurations by name.
type world struct {
	Scripts map[string]string `json:"scripts"`
	Configs map[string]string `json:"configs"`
}

type life struct {
	Config  string             `json:"config"`
	Data    string             `json:"data"`
	Workers int                `json:"workers"`
	Queued  int                `json:"queued"`
	Longest int                `json:"longest"`
	Kept    *int64             `json:"kept"`
	Kinds   map[string]*string `json:"kinds"`
	Deaf    bool               `json:"deaf"` // what is told of the runs that ended says that it failed
	Works   bool               `json:"works"`
	Steps   []step             `json:"steps"`
}

// step is something asked of the service: what it gave, or how it was refused, the runs it made, what was heard of it
// meanwhile, and every file after it, or their digest.
type step struct {
	Do    string   `json:"do"`
	Given string   `json:"given"`
	Want  *string  `json:"want"`
	Error []string `json:"error"`
	Made  []string `json:"made"`
	Heard []string `json:"heard"`
	Files any      `json:"files"`
}

// living is a life lived in Go.
type living struct {
	*Runs
	root string
	told *life
	code string
	stop func()

	mu       sync.Mutex
	now      time.Time
	fails    string
	heard    []string
	programs map[string]*standIn
	numbered uint32
}

// Read gives the runs their numbers, in turn.
func (l *living) Read(id []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.numbered++
	return copy(id, binary.BigEndian.AppendUint32(nil, l.numbered)[1:]), nil
}

// standIn stands for a program: it ends when a step says so, or when the service stops it.
type standIn struct {
	life  *living
	name  string
	ended chan struct{}
	exit  process.Exit
}

func (p *standIn) Ended() <-chan struct{} { return p.ended }
func (p *standIn) Exit() process.Exit     { return p.exit }
func (p *standIn) Kill()                  { p.end(-9) }
func (p *standIn) Terminate() {
	p.life.hear("asked " + p.name + " to stop")
	p.end(-15)
}

func (p *standIn) end(exit process.Exit) {
	p.life.mu.Lock()
	defer p.life.mu.Unlock()
	delete(p.life.programs, p.name)
	p.exit = exit
	close(p.ended)
}

func (l *living) hear(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard = append(l.heard, line)
}

// Handle hears what the service writes in the log, among the rest.
func (l *living) Handle(_ context.Context, record slog.Record) error {
	level := map[slog.Level]string{slog.LevelWarn: "WARNING"}[record.Level]
	if level == "" {
		level = record.Level.String()
	}
	l.hear(level + " " + record.Message)
	return nil
}
func (l *living) Enabled(context.Context, slog.Level) bool { return true }
func (l *living) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *living) WithGroup(string) slog.Handler            { return l }

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func (l *living) start(name string, arguments []string, output string) (Child, error) {
	folder := "measure"
	modules := map[string]string{runProgram: "src.backtest.run", measureProgram: "src.backtest.turbo_model"}
	said := []string{modules[name]}
	for i := 0; i < len(arguments); i++ {
		switch arguments[i] {
		case "--run":
			folder = filepath.Base(arguments[i+1])
		case "--code": // the digest, which a Python program works out by itself
			i++
			continue
		}
		said = append(said, strings.ReplaceAll(arguments[i], l.root, "<root>"))
	}
	l.hear("started " + text(said))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails != "" {
		return nil, errors.New(l.fails)
	}
	file, err := os.OpenFile(output, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	program := &standIn{life: l, name: folder, ended: make(chan struct{})}
	l.programs[folder] = program
	_, err = file.WriteString("started\n")
	return program, err
}

func (l *living) born() {
	l.Runs = New(Options{
		Folder: filepath.Join(l.root, "backtests"), Prices: filepath.Join(l.root, "prices"), Config: filepath.Join(l.root, "config.json"),
		Data: l.told.Data, Code: l.code, Scripts: pine.NewScripts(filepath.Join(l.root, "ta")),
		Workers: l.told.Workers, Queued: l.told.Queued, Longest: l.told.Longest, AnswersKept: l.told.Kept, Log: slog.New(l),
		Publish: func(kind string, data *pyjson.Object) { l.hear("published " + kind + " " + text(data)) },
		Start:   l.start,
		Now: func() time.Time {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.now
		},
		Random: l,
		Kernel: process.Kernel{Container: filepath.Join(l.root, "cgroup")},
	})
	l.Queued = l.told.Queued // none at all is a limit too
	l.OnFinished(func(id string, state State, request *pyjson.Object) error {
		l.hear(fmt.Sprintf("told %s %s %s", id, state, orElse(request.Get("name"), "None")))
		if l.told.Deaf {
			return errors.New("nobody listens")
		}
		return nil
	})
	if l.told.Kinds != nil {
		digest := ""
		if known := l.told.Kinds["digest"]; known != nil {
			digest = *known
		}
		l.TypeDays(func(_ context.Context, first, last pytime.Date) (*pyjson.Object, error) {
			if why := l.told.Kinds["fails"]; why != nil {
				return nil, errors.New(*why)
			}
			return pyjson.Obj("thresholds", orNull(digest), "first", first.String(), "last", last.String()), nil
		}, func() string { return digest })
	}
}

func (l *living) work() {
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() {
		defer close(over)
		l.Work(ctx)
	}()
	l.stop = func() {
		cancel()
		<-over
	}
}

func (l *living) runs() []string {
	var names []string
	entries, _ := os.ReadDir(filepath.Join(l.root, "backtests", "runs"))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func (l *living) there(of string) string { return strings.ReplaceAll(of, l.root, "<root>") }

// tree is every file of the backtests, as Python names what they hold: their digest, or their texts for whole.
func (l *living) tree(whole bool) any {
	files := map[string]string{}
	base := filepath.Join(l.root, "backtests")
	_ = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		name, _ := filepath.Rel(base, path)
		files[name] = string(content)
		return err
	})
	if whole {
		return files
	}
	digest := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(digest, "%s %d\n%s", path, len(files[path]), files[path])
	}
	return fmt.Sprintf("%x", digest.Sum(nil))[:16]
}

var digested = regexp.MustCompile(`… [0-9a-f]{64}$`)

// brief is a long text as the answers keep it: its beginning, and its digest.
func brief(text string) string {
	runes := []rune(text)
	if len(runes) <= 260 {
		return text
	}
	return fmt.Sprintf("%s… %x", string(runes[:160]), sha256.Sum256([]byte(text)))
}

// told makes of a value given what the database, or the configuration, would give: its moments and its days are marked.
func rowsOf(given *pyjson.Object, key string) []*pyjson.Object {
	if given.Get(key) == nil {
		return nil
	}
	rows := []*pyjson.Object{}
	for _, row := range given.Objects(key) {
		read := &pyjson.Object{}
		for name, value := range row.All() {
			if marked, is := value.(*pyjson.Object); is && marked.Len() == 1 {
				if at := marked.Text("$at"); at != "" {
					value, _, _ = pytime.Parse(at)
				} else if on := marked.Text("$on"); on != "" {
					value, _ = pytime.ParseDate(on)
				} else if number := marked.Text("$decimal"); number != "" {
					value, _ = strconv.ParseFloat(number, 64)
				}
			}
			read.Set(name, value)
		}
		rows = append(rows, read)
	}
	return rows
}

func byOf(given *pyjson.Object) By {
	by := given.In("by")
	return By{by.Text("made_by"), by.Text("made_via"), by.Text("experiment"), by.In("lockbox")}
}

func ordersOf(given *pyjson.Object) *Orders {
	of := given.In("orders")
	if of == nil {
		return nil
	}
	samples := map[string][]float64{}
	for name := range of.In("samples").Keys() {
		samples[name] = []float64{}
		for _, one := range of.In("samples").List(name) {
			number, _ := pyjson.Number(one)
			samples[name] = append(samples[name], number)
		}
	}
	return &Orders{day(of, "from"), day(of, "to"), samples}
}

func day(of *pyjson.Object, key string) pytime.Date {
	found, err := pytime.ParseDate(of.Text(key))
	if err != nil {
		panic(err)
	}
	return found
}

func texts(of *pyjson.Object, key string) []string {
	if of.Get(key) == nil {
		return nil
	}
	all := []string{}
	for _, one := range of.List(key) {
		all = append(all, one.(string))
	}
	return all
}

func number(of *pyjson.Object, key string) *float64 {
	if found, is := pyjson.Number(of.Get(key)); is {
		return &found
	}
	return nil
}

func count(of *pyjson.Object, key string) int {
	found, _ := pyjson.Whole(of.Get(key))
	return int(found)
}

func several(name string, made []string, left []Left, err error) (any, error) {
	return pyjson.Obj(name, made, "kept", objects(left)), err
}

// asked are what may be done to the service, by the name a step gives it.
var asked = map[string]func(l *living, given *pyjson.Object) (any, error){
	"create": func(l *living, given *pyjson.Object) (any, error) {
		body, _ := given.Get("body").(*pyjson.Object)
		return l.Create(body, Given{
			Signals: rowsOf(given, "signals"), Positions: rowsOf(given, "positions"), Orders: ordersOf(given),
			Capital: number(given, "capital"), By: byOf(given),
		})
	},
	"extend": func(l *living, given *pyjson.Object) (any, error) {
		return l.Extend(given.Text("run"), &Again{
			First: day(given, "from"), Last: day(given, "to"), Name: given.Text("name"), Nightly: given.In("nightly"), Forward: given.In("forward"),
			Signals: rowsOf(given, "signals"), Positions: rowsOf(given, "positions"),
		})
	},
	"calibrate": func(l *living, given *pyjson.Object) (any, error) {
		return l.Calibrate(given.Text("run"), &Calibration{given.Text("name"), given.In("changes"), ordersOf(given), given.In("calibrated")})
	},
	"cell": func(l *living, given *pyjson.Object) (any, error) {
		return l.RunCell(given.Text("run"), count(given, "cell"), byOf(given))
	},
	"model_check": func(l *living, given *pyjson.Object) (any, error) {
		return l.ModelCheck(given.Text("run"), byOf(given))
	},
	"stress": func(l *living, given *pyjson.Object) (any, error) {
		return l.Stress(given.Text("run"), given.Text("kind"), byOf(given))
	},
	"without_caps": func(l *living, given *pyjson.Object) (any, error) {
		return l.WithoutCaps(given.Text("run"), byOf(given))
	},
	"cancel": func(l *living, given *pyjson.Object) (any, error) { return l.Cancel(given.Text("run")) },
	"delete": func(l *living, given *pyjson.Object) (any, error) { return nil, l.Delete(given.Text("run")) },
	"delete_many": func(l *living, given *pyjson.Object) (any, error) {
		removed, left, err := l.DeleteAll(texts(given, "runs"))
		return several("removed", removed, left, err)
	},
	"update": func(l *living, given *pyjson.Object) (any, error) {
		of := given.In("changes")
		changes := Changes{Tags: texts(of, "tags")}
		if name, is := of.Get("name").(string); is {
			changes.Name = &name
		}
		if favourite, is := of.Get("favourite").(bool); is {
			changes.Favourite = &favourite
		}
		return l.Update(given.Text("run"), changes)
	},
	"favourites": func(l *living, given *pyjson.Object) (any, error) {
		changed, left, err := l.SetFavourites(texts(given, "runs"), given.Get("favourite") == true)
		return several("changed", changed, left, err)
	},
	"remake": func(l *living, given *pyjson.Object) (any, error) {
		if given.Get("stale") == true {
			return l.Remake(l.Stale())
		}
		chosen, err := l.CheckRemakes(texts(given, "runs"))
		if err != nil {
			return nil, err
		}
		return l.Remake(chosen)
	},
	"remake_preview": func(l *living, _ *pyjson.Object) (any, error) { return l.RemakePreview(), nil },
	"remaking":       func(l *living, _ *pyjson.Object) (any, error) { return l.Remaking(), nil },
	"stop_remaking":  func(l *living, _ *pyjson.Object) (any, error) { return l.StopRemaking() },
	"newest_of":      func(l *living, given *pyjson.Object) (any, error) { return l.NewestOf(given.Text("run")), nil },

	"no_entry": func(l *living, given *pyjson.Object) (any, error) { return nil, l.MarkNoEntry(day(given, "day")) },
	"keep_since": func(l *living, given *pyjson.Object) (any, error) {
		return nil, l.KeepReportSince(given.Text("owner"), day(given, "day"))
	},
	"nothing_to": func(l *living, given *pyjson.Object) (any, error) {
		return nil, l.MarkNothingToReport(given.Text("owner"), day(given, "day"))
	},
	"report_since": func(l *living, given *pyjson.Object) (any, error) {
		since, nothingTo := l.ReportSince(given.Text("owner"))
		return []any{orNull(since), orNull(nothingTo)}, nil
	},
	"newest_report": func(l *living, given *pyjson.Object) (any, error) {
		newest, is := l.NewestReport(given.Text("owner"))
		if !is {
			return nil, nil
		}
		return pyjson.Obj("run_id", newest.Run, "from", orNull(newest.From), "to", orNull(newest.To), "state", string(newest.State)), nil
	},
	"settle_reports": func(l *living, _ *pyjson.Object) (any, error) { return l.SettleReports() },
	"set_reference":  func(l *living, given *pyjson.Object) (any, error) { return l.SetReference(given.Text("run")) },
	"reference":      func(l *living, given *pyjson.Object) (any, error) { return l.ReferenceOf(given.Text("run")), nil },
	"paper":          func(l *living, given *pyjson.Object) (any, error) { return l.Paper(given.Get("reports") == true), nil },
	"stale_paper": func(l *living, _ *pyjson.Object) (any, error) {
		days := []any{}
		for _, one := range l.StalePaperDays() {
			days = append(days, []any{one.Owner, one.Day, one.Run})
		}
		return days, nil
	},
	"prune_paper": func(l *living, given *pyjson.Object) (any, error) {
		kept := map[string]bool{}
		for _, owner := range texts(given, "keep") {
			kept[owner] = true
		}
		return l.PrunePaper(count(given, "days"), day(given, "today"), kept)
	},

	"measure": func(l *living, given *pyjson.Object) (any, error) {
		return l.MeasureTurbos(day(given, "from"), day(given, "to"))
	},
	"turbo_model": func(l *living, _ *pyjson.Object) (any, error) { return l.TurboModel(), nil },
	"storage":     func(l *living, _ *pyjson.Object) (any, error) { return l.Storage(), nil },
	"clear_answers": func(l *living, _ *pyjson.Object) (any, error) {
		gone, freed, err := l.ClearAnswers()
		return pyjson.Obj("removed", gone, "bytes", freed), err
	},
	"prune_answers": func(l *living, _ *pyjson.Object) (any, error) { return l.PruneAnswers() },
	"delete_former": func(l *living, _ *pyjson.Object) (any, error) { return pyjson.Obj("removed", l.DeleteFormer()), nil },

	"get":   func(l *living, given *pyjson.Object) (any, error) { return l.Get(given.Text("run")) },
	"state": func(l *living, given *pyjson.Object) (any, error) { return l.StateOf(given.Text("run")) },
	"list": func(l *living, given *pyjson.Object) (any, error) {
		return l.List(Filter{given.Text("made_by"), given.Text("experiment"), given.Text("script")}, count(given, "offset"), count(given, "limit")), nil
	},
	"line": func(l *living, _ *pyjson.Object) (any, error) {
		return []any{l.OperatorWaiting(), l.WaitingOf("claude"), l.Idle(), l.UnderWay()}, nil
	},
	"results": func(l *living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		days, err := l.Days(run)
		if err != nil {
			return nil, err
		}
		trades, err := l.Trades(run)
		if err != nil {
			return nil, err
		}
		signals, err := l.Signals(run)
		if err != nil {
			return nil, err
		}
		edge, _ := l.Edge(run)
		baseline, _ := l.Baseline(run)
		beside, _ := l.Reconciliation(run)
		check, _ := l.Checked(run)
		on := given.Text("day")
		return pyjson.Obj(
			"days", days, "trades", rowsWith(trades, "day", on), "signals", rowsWith(rowsWith(signals, "day", on), "fate", given.Text("fate")),
			"edge", edge, "baseline", baseline, "reconciliation", beside, "model_check", check,
		), nil
	},
	"sweep":      func(l *living, given *pyjson.Object) (any, error) { return l.Sweep(given.Text("run")) },
	"breakdowns": func(l *living, given *pyjson.Object) (any, error) { return l.Breakdowns(given.Text("run")) },
	"risks": func(l *living, given *pyjson.Object) (any, error) {
		risks, err := l.Risks(given.Text("run"))
		if err != nil {
			return nil, err
		}
		days := []any{}
		for day, risk := range risks {
			said := risk.Object()
			if given.Get("short") == true {
				said = risk.Short()
			}
			days = append(days, []any{day, said})
		}
		return days, nil
	},
	"to_live": func(l *living, given *pyjson.Object) (any, error) { return l.ToLive(given.Text("run")) },
	"kept": func(l *living, given *pyjson.Object) (any, error) {
		return l.Kept(given.Text("run"), given.Text("name"))
	},
	"keep": func(l *living, given *pyjson.Object) (any, error) {
		return nil, l.Keep(given.Text("run"), given.Text("name"), given.Get("content"))
	},
	"judged": func(l *living, given *pyjson.Object) (any, error) {
		judged, err := l.Judged(given.Text("run"))
		if judged == nil {
			return nil, err
		}
		return judged.Object(), err
	},
	"chosen_in": func(l *living, given *pyjson.Object) (any, error) { return l.ChosenIn(given.Text("run")) },
	"identity": func(l *living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		request, err := l.RequestOf(run)
		if err != nil {
			return nil, err
		}
		version, err := l.MadeWith(run)
		return []any{orNull(l.ConfigurationOf(run)), l.StrategyOf(run), orNull(version), request.In("source").In("from_rule").Get("id")}, err
	},
	"twins": func(l *living, given *pyjson.Object) (any, error) {
		return []any{orNull(l.TwinUnderWay(given.Text("run"))), orNull(l.TwinOf(given.Text("run")))}, nil
	},
	"decomposition": func(l *living, given *pyjson.Object) (any, error) { return l.Decomposition(given.Text("run")) },
	"offered":       func(l *living, given *pyjson.Object) (any, error) { return l.Offered(number(given, "balance")) },

	"file": func(l *living, given *pyjson.Object) (any, error) {
		path := filepath.Join(l.root, given.Text("path"))
		content, is := given.Get("text").(string)
		if !is {
			_ = os.Remove(path)
			return nil, nil
		}
		if err := writeText(path, content); err != nil {
			return nil, err
		}
		if used, is := pyjson.Whole(given.Get("used")); is {
			return nil, os.Chtimes(path, time.Unix(used, 0), time.Unix(used, 0))
		}
		return nil, nil
	},
	"end": func(l *living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		folder := filepath.Join(l.root, "backtests", "runs", run)
		if run == "measure" {
			folder = filepath.Join(l.root, "backtests", measureFolder)
		}
		for name, content := range given.In("files").All() {
			if err := writeText(filepath.Join(folder, name), content.(string)); err != nil {
				return nil, err
			}
		}
		if said := given.Text("said"); said != "" {
			output := filepath.Join(folder, outputFile)
			before, err := os.ReadFile(output)
			if err == nil {
				err = writeText(output, string(before)+said)
			}
			if err != nil {
				return nil, err
			}
		}
		for name, content := range given.In("kernel").All() {
			if err := writeText(filepath.Join(l.root, "cgroup", name), content.(string)); err != nil {
				return nil, err
			}
		}
		l.mu.Lock()
		program := l.programs[run]
		l.mu.Unlock()
		program.end(process.Exit(count(given, "code")))
		return nil, nil
	},
	"stop": func(l *living, _ *pyjson.Object) (any, error) {
		l.stop()
		return nil, nil
	},
	"start": func(l *living, given *pyjson.Object) (any, error) {
		l.code = given.Text("code")
		l.born()
		l.work()
		return nil, nil
	},
	"wait": func(l *living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.now = l.now.Add(time.Duration(count(given, "seconds")) * time.Second)
		return nil, nil
	},
	"cannot_start": func(l *living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.fails = given.Text("why")
		return nil, nil
	},
}

func writeText(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// take does a step, and says how it differs from what Python said of it.
func (l *living) take(number int, asks *step) error {
	do, is := asked[asks.Do]
	if !is {
		do, is = reads[asks.Do]
	}
	if !is {
		return fmt.Errorf("step %d: nothing is named %s", number, asks.Do)
	}
	before := l.runs()
	l.mu.Lock()
	l.heard, l.now = nil, l.now.Add(time.Minute)
	l.mu.Unlock()
	value, err := pyjson.UnmarshalString(asks.Given)
	if err != nil {
		return err
	}
	found, err := do(l, value.(*pyjson.Object))
	said := ""
	if err == nil {
		said = text(found)
	}
	synctest.Wait()

	made := slices.DeleteFunc(l.runs(), func(run string) bool { return slices.Contains(before, run) })
	what := fmt.Sprintf("step %d, %s %.300s", number, asks.Do, asks.Given)
	if !slices.Equal(made, asks.Made) {
		return reference.Different(what+": the runs made", made, asks.Made)
	}
	if err := l.answered(what, asks, l.there(said), err); err != nil {
		return err
	}
	heard := make([]string, len(l.heard))
	for i, line := range l.heard {
		heard[i] = l.there(line)
	}
	slices.Sort(heard)
	if !slices.Equal(heard, asks.Heard) {
		return reference.Different(what+": what was heard", strings.Join(heard, "\n  "), strings.Join(asks.Heard, "\n  "))
	}
	return l.left(what, asks.Files)
}

func (l *living) answered(what string, asks *step, said string, err error) error {
	if asks.Error == nil {
		if err != nil {
			return reference.Different(what, err, *asks.Want)
		}
		if digested.MatchString(*asks.Want) {
			if short := brief(said); short != *asks.Want {
				return reference.Different(what, short, *asks.Want)
			}
		} else if said != *asks.Want {
			at := 0
			for at < min(len(said), len(*asks.Want)) && said[at] == (*asks.Want)[at] {
				at++
			}
			from := max(0, at-80)
			return reference.Different(fmt.Sprintf("%s, at %d", what, at), said[from:min(len(said), at+120)], (*asks.Want)[from:min(len(*asks.Want), at+120)])
		}
		return nil
	}
	if err == nil {
		return reference.Different(what, said, asks.Error)
	}
	if asks.Error[0] == "database" && postgres.Failed(err) {
		return nil
	}
	refused, is := errors.AsType[*refuse.Error](err)
	if !is {
		return reference.Different(what, fmt.Sprintf("an error that is no refusal: %v", err), asks.Error)
	}
	kinds := map[string]refuse.Kind{"not found": refuse.NotFound, "invalid": refuse.Invalid, "not possible": refuse.NotPossible}
	if asks.Error[0] == "crash" {
		return nil // refused here, in words of ours
	}
	if words := l.there(err.Error()); refused.Kind != kinds[asks.Error[0]] || words != asks.Error[1] {
		return reference.Different(what, fmt.Sprintf("%v %s", refused.Kind, words), asks.Error)
	}
	return nil
}

func (l *living) left(what string, want any) error {
	digest, short := want.(string)
	found := l.tree(!short)
	if short {
		if found != digest {
			return reference.Different(what+": the files", found, digest)
		}
		return nil
	}
	theirs, ours := want.(map[string]any), found.(map[string]string)
	for _, path := range slices.Sorted(maps.Keys(ours)) {
		if theirs[path] == nil {
			return reference.Different(what+": a file", path, "none")
		}
	}
	for _, path := range slices.Sorted(maps.Keys(theirs)) {
		if content := theirs[path].(string); ours[path] != content {
			line, here, there := apart(ours[path], content)
			return reference.Different(fmt.Sprintf("%s: %s, line %d", what, path, line), here, there)
		}
	}
	return nil
}

// apart is the first line where two texts differ, with what each says there.
func apart(ours, theirs string) (int, string, string) {
	here, there := strings.Split(ours, "\n"), strings.Split(theirs, "\n")
	line := 0
	for line < len(here) && line < len(there) && here[line] == there[line] {
		line++
	}
	around := func(lines []string) string { return strings.Join(lines[max(0, line-2):min(len(lines), line+3)], "\n") }
	return line + 1, around(here), around(there)
}

// before is where a life starts from: its folder holds the scripts and its configuration.
func before(t *testing.T, of *world, told *life) (*living, error) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		return nil, err
	}
	for path, content := range of.Scripts {
		if err := writeText(filepath.Join(root, "ta", path), content); err != nil {
			return nil, err
		}
	}
	if config, is := of.Configs[told.Config]; is {
		if err := writeText(filepath.Join(root, "config.json"), config); err != nil {
			return nil, err
		}
	}
	return &living{
		root: root, told: told, code: "today", programs: map[string]*standIn{},
		now: time.Date(2026, 10, 19, 20, 0, 0, 0, time.UTC),
	}, nil
}

// live lives a life again, in a time of its own.
func live(t *testing.T, of *world, told *life) error {
	t.Helper()
	l, err := before(t, of, told)
	if err != nil {
		return err
	}
	synctest.Test(t, func(*testing.T) {
		l.born()
		if told.Works {
			l.work()
			defer func() { l.stop() }()
			synctest.Wait()
		}
		for i := range told.Steps {
			if err = l.take(i+1, &told.Steps[i]); err != nil {
				return
			}
		}
	})
	return err
}

func worldOf(t *testing.T) *world {
	t.Helper()
	var of world
	reference.Each(t, "world", func(read world) error {
		of = read
		return nil
	})
	return &of
}

func TestARunIsAskedForAsPythonReadsIt(t *testing.T) {
	of := worldOf(t)
	reference.Each(t, "asked", func(told life) error { return live(t, of, &told) })
}

func TestTheServiceLivesAsPythons(t *testing.T) {
	of := worldOf(t)
	for _, subject := range []string{"stories", "lives"} {
		t.Run(subject, func(t *testing.T) {
			reference.Each(t, subject, func(told life) error { return live(t, of, &told) })
		})
	}
}
