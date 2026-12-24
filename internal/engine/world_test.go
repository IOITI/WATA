package engine

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules"
)

// begins is when a test's engine begins: a Thursday in the morning, its rules having started again at 21:15 the day before.
var begins = time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)

// world is an engine with all that it reaches: a feed that writes when told to, two runners, a journal, a web server.
type world struct {
	*testing.T
	*engine
	ctx   context.Context
	rules []*pine.Program

	covered   int64    // the feed has written all its ten seconds before it
	from      int64    // and began then
	sought    []string // the epics asked for by name
	read      []string // the rows asked for: of which epic, from when to when after begins
	gone      error    // the database, while it does not answer
	forLive   *fakeRunner
	forShadow *fakeRunner
	server    *webServer
	measures  *measuresKept

	did       []string // the signals' way, step by step
	journaled []postgres.RaisedSignal
	became    []postgres.SentSignal
	now       postgres.EngineState
	fares     map[string]postgres.RuleState
	told      []string
}

type measuresKept struct {
	ticks []postgres.EngineTick
	runs  []postgres.RuleRun
}

func (m *measuresKept) WriteMonitoring(_ context.Context, ticks []postgres.EngineTick, runs []postgres.RuleRun) error {
	m.ticks, m.runs = append(m.ticks, ticks...), append(m.runs, runs...)
	return nil
}
func (*measuresKept) PurgeMonitoring(context.Context, time.Time) (int64, error) { return 0, nil }

// around tells a story about an engine and its rules, on a clock that goes as fast as nothing is left to do. The first tick
// comes one and a half seconds after the feed wrote the bars of begins.
func around(t *testing.T, story func(w *world), rules ...*pine.Program) {
	t.Helper()
	aroundWith(t, func(*pine.EngineSettings) {}, story, rules...)
}

func aroundWith(t *testing.T, set func(*pine.EngineSettings), story func(w *world), programs ...*pine.Program) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(begins.Add(settled)))
		settings := pine.DefaultEngineSettings()
		settings.HistoryDays, settings.WebServer = 0, "http://web.test"
		set(&settings)
		e, err := newEngine(settings)
		if err != nil {
			t.Fatal(err)
		}
		w := &world{
			T: t, engine: e, ctx: t.Context(), rules: programs, covered: begins.Unix(), from: begins.Add(-11 * time.Hour).Unix(),
			server: &webServer{answers: []any{taken}, tokens: []string{"secret"}}, measures: &measuresKept{},
		}
		w.forLive, w.forShadow = &fakeRunner{world: w, name: "live"}, &fakeRunner{world: w, name: "shadow"}
		e.version, e.log = "test", slog.New(slog.DiscardHandler)
		e.sources = rules.SourcesFrom(pyjson.Obj("us100", "engine"))
		e.programs, e.feed, e.journal, e.tell = w.asWritten, w, w, w.telegram
		e.hand = handedTo(w.server)
		e.live, e.shadow = liveSlot(w.forLive, settings), shadowSlot(w.forShadow, settings)
		e.measured = newMonitoring(w.measures, 7, e.log)
		go e.measured.run(t.Context())
		story(w)
	})
}

// tick is the engine's turn, now.
func (w *world) tick() {
	w.Helper()
	if err := w.engine.tick(w.ctx); err != nil {
		w.Errorf("the tick failed: %v", err)
	}
	synctest.Wait()
}

// after has the feed write so many more ten seconds, then the engine its turn as soon as it would have it at the latest.
func (w *world) after(count int64) {
	w.Helper()
	w.covered += 10 * count
	w.until(time.Unix(w.covered, 0).Add(settled))
	w.tick()
}

func (w *world) until(at time.Time) { time.Sleep(time.Until(at)) }

func (w *world) asWritten() (pine.Programs, error) {
	written := pine.Programs{Contested: map[string]bool{}}
	live := map[string]int{}
	for _, rule := range w.rules {
		// Read again from the file each time.
		again := *rule
		written.Ready = append(written.Ready, &again)
		if rule.Mode == pine.Live {
			live[rule.Indice]++
		}
	}
	for index, count := range live {
		written.Contested[index] = count > 1
	}
	return written, w.gone
}

func (w *world) CapitalWrittenUntil(context.Context) (int64, bool, error) {
	return w.covered, w.covered != 0, w.gone
}

// recordedEpics are those of the feed, by their ids. It records the second one since the engine's last restart time.
var recordedEpics = []string{"US100", "GOLD"}

func (w *world) CapitalAsset(_ context.Context, epic string) (postgres.CapitalAsset, bool, error) {
	w.sought = append(w.sought, epic)
	id := slices.Index(recordedEpics, epic)
	return postgres.CapitalAsset{ID: int64(id), Decimals: new(1)}, id >= 0, w.gone
}

func (w *world) CapitalBars(_ context.Context, id int64, from, until time.Time) (bars.Rows, error) {
	w.read = append(w.read, fmt.Sprintf("%s %d to %d", recordedEpics[id], from.Unix()-begins.Unix(), until.Unix()-begins.Unix()))
	first := max(from.Unix(), w.from)
	if id > 0 {
		first = max(first, begins.Add(-10*time.Hour-45*time.Minute).Unix())
	}
	var rows bars.Rows
	for at := first; at < until.Unix(); at += 10 {
		price := 24_000 + float64(at/10%7)
		bid := bars.OHLC{Open: price, High: price + 2, Low: price - 1, Close: price + 1}
		rows.Add(at, bid, bars.OHLC{Open: price + 1, High: price + 3, Low: price, Close: price + 2}, 1)
	}
	return rows, w.gone
}

func (w *world) JournalSignal(_ context.Context, s postgres.RaisedSignal) (id int64, isNew bool, err error) {
	for _, before := range w.journaled {
		if before.RuleID == s.RuleID && before.BarTime.Equal(s.BarTime) && before.AlertKey == s.AlertKey {
			return 0, false, nil
		}
	}
	w.journaled = append(w.journaled, s)
	w.did = append(w.did, "journaled "+s.Outcome)
	return int64(len(w.journaled)), true, nil
}

func (w *world) CompleteSignal(_ context.Context, id int64, s postgres.SentSignal) error {
	w.became = append(w.became, s)
	w.did = append(w.did, fmt.Sprintf("%d %s", id, s.Outcome))
	return nil
}

func (w *world) WriteEngineState(_ context.Context, state postgres.EngineState) error {
	w.now = state
	return nil
}

func (w *world) ReplaceRuleStates(_ context.Context, states []postgres.RuleState) error {
	w.fares = map[string]postgres.RuleState{}
	for _, state := range states {
		w.fares[state.RuleID] = state
	}
	return nil
}

func (w *world) telegram(_ context.Context, text string) error {
	w.told = append(w.told, text)
	return nil
}

// signals are the bodies posted to the web server, but for the rehearsals.
func (w *world) signals() (posted []*pyjson.Object) {
	for i, path := range w.server.paths() {
		if path == "/internal/signal" {
			posted = append(posted, w.server.asked[i].JSON.(*pyjson.Object))
		}
	}
	return posted
}

func (w *world) is(what string, got, want any) {
	w.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		w.Errorf("%s: %v, not %v", what, got, want)
	}
}

// why is what became of the last signal, and its reason.
func (w *world) why() string {
	last := w.became[len(w.became)-1]
	if last.Detail == nil {
		return last.Outcome
	}
	return last.Outcome + ": " + *last.Detail
}

// heard is what the operator was told since it was last asked.
func (w *world) heard() string {
	heard := strings.Join(w.told, "\n")
	w.told = nil
	return heard
}

// fakeRunner is a runner that raises what a test says, on the bars it says.
type fakeRunner struct {
	world    *world
	name     string
	running  bool
	starts   int
	asked    []string // the requests: load, append, check, unload, those of another rule than the first with its name
	loads    []*runner.Load
	given    []bars.Candle             // the last bars it was given
	raises   func(at int64) []string   // the titles of the alerts of the bar that opened then, in seconds after begins
	holds    func(rule string) string  // why a rule's run is not continued, "" when it is
	differs  []string                  // what a check finds, nil when the two runs agree
	compares *int64                    // the bars a check compares, 3 when it does not say
	fails    map[string]error          // by request, for good
	ends     map[string]bool           // by request, once
	takes    map[string]time.Duration  // by request
	asking   func(ctx context.Context) // what the scripts ask for as they run
	messages map[string]string         // of the alerts, by title
}

func (r *fakeRunner) Start(context.Context) (runner.Versions, error) {
	r.starts++
	time.Sleep(r.takes["start"])
	if err := r.fails["start"]; err != nil {
		return runner.Versions{}, err
	}
	r.running = true
	return r.Versions(), nil
}
func (r *fakeRunner) Stop()         { r.running = false }
func (r *fakeRunner) Running() bool { return r.running }
func (r *fakeRunner) Versions() runner.Versions {
	return runner.Versions{PineTS: "0.13.1", Node: "v24"}
}
func (r *fakeRunner) Starts() int                    { return r.starts }
func (r *fakeRunner) Memory() (process.Memory, bool) { return process.Memory{}, false }

func (r *fakeRunner) request(ctx context.Context, what, rule string) error {
	if rule != aRule().ID {
		what += " " + rule
	}
	r.asked = append(r.asked, what)
	kind, _, _ := strings.Cut(what, " ")
	if r.asking != nil {
		r.asking(ctx)
	}
	if !r.running {
		return &runner.Down{Why: "The Pine runner is not running"}
	}
	time.Sleep(r.takes[kind])
	if r.ends[kind] {
		delete(r.ends, kind)
		r.running = false
		return &runner.Down{Why: "The Pine runner ended (exit code 9)"}
	}
	return r.fails[kind]
}

func (r *fakeRunner) mode(rule string, wanted bool) (mode runner.Mode) {
	if !wanted {
		return runner.Mode{}
	}
	if r.holds == nil {
		return runner.Mode{Whole: "this runner runs every rule whole"}
	}
	why := r.holds(rule)
	return runner.Mode{Continued: why == "", Whole: why, ForHeap: strings.HasPrefix(why, "the runner's heap")}
}

func (r *fakeRunner) answer(rule string, given []bars.Candle, wanted bool) *runner.Answer {
	r.given = given
	answer := &runner.Answer{Bars: int64(len(given)), Milliseconds: 3, Plots: &pyjson.Object{}, Mode: r.mode(rule, wanted)}
	for _, bar := range given {
		if r.raises == nil {
			break
		}
		for _, title := range r.raises(bar.OpenTime/1000 - begins.Unix()) {
			answer.Alerts = append(answer.Alerts, pine.ReadAlert(pyjson.Obj(
				"type", "alertcondition", "id", "alertcondition_"+title, "title", title, "message", r.messages[title], "time", bar.OpenTime,
			)))
		}
	}
	return answer
}

func (r *fakeRunner) Load(ctx context.Context, load *runner.Load) (*runner.Answer, error) {
	r.loads = append(r.loads, load)
	if err := r.request(ctx, "load", load.Rule); err != nil {
		return nil, err
	}
	return r.answer(load.Rule, load.Bars, *load.Continued), nil
}

func (r *fakeRunner) Append(ctx context.Context, rule string, made []bars.Candle) (*runner.Answer, error) {
	if err := r.request(ctx, "append", rule); err != nil {
		return nil, err
	}
	return r.answer(rule, made, true), nil
}

func (r *fakeRunner) Check(ctx context.Context, rule string) (*runner.Checked, error) {
	if err := r.request(ctx, "check", rule); err != nil {
		return nil, err
	}
	same := r.differs == nil
	compared := *cmp.Or(r.compares, new(int64(3)))
	return &runner.Checked{Bars: 120, Compared: compared, Same: &same, Differences: r.differs, Milliseconds: 40, Mode: r.mode(rule, same)}, nil
}

func (r *fakeRunner) Unload(ctx context.Context, rule string) error {
	return r.request(ctx, "unload", rule)
}

// ran are the runs of the last tick, by the first letter of their rules, with the bars each was given.
func (w *world) ran() string {
	var ran []string
	at := w.measures.ticks[len(w.measures.ticks)-1].At
	for _, run := range w.measures.runs {
		if run.Tick.Equal(at) {
			ran = append(ran, fmt.Sprintf("%.1s %s %d", run.RuleID, run.Kind, run.BarsGiven))
		}
	}
	return strings.Join(ran, ", ")
}

// sinceLast is what the runner was asked since this was last asked.
func (r *fakeRunner) sinceLast() string {
	asked := strings.Join(r.asked, ", ")
	r.asked = nil
	return asked
}

// on is a runner that raises alerts on some bars, by the seconds after begins they opened at.
func on(title string, bars ...int64) func(at int64) []string {
	return func(at int64) []string {
		if slices.Contains(bars, at) {
			return []string{title}
		}
		return nil
	}
}

const script = "//@version=6\nindicator(\"Cross\")\nalertcondition(true, \"Up\")\nalertcondition(true, \"Down\")\n"

// aRule is a rule in shadow, on bars of a minute: long on "Up", a message for "Down". The changes are keys of rules.json.
func aRule(changes ...any) *pine.Program {
	rule := pyjson.Obj(
		"id", "aaaaaaaaaaaa", "name", "Cross on US100", "asset", pyjson.Obj("provider", "capital", "key", "US100"), "side", "bid",
		"bars", pyjson.Obj("type", "time", "timeframe", "1"),
		"script", pyjson.Obj("id", "cccccccccccc", "name", "Cross", "version", 1, "sha256", digest([]byte(script))), "libraries", []any{},
		"inputs", []any{pyjson.Obj("id", "in_0", "value", 8)}, "alerts", []any{does("Up", "long"), does("Down", "message")},
		"alert_calls", "ignore", "confidence_plot", nil, "indice", "us100", "mode", "shadow",
	)
	for i := 0; i < len(changes); i += 2 {
		rule.Set(changes[i].(string), changes[i+1])
	}
	return &pine.Program{Rule: pine.ReadRule(rule), Source: script}
}

func does(title, action string) *pyjson.Object { return pyjson.Obj("title", title, "action", action) }
