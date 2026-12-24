package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
)

// The questions are stories (conformance/reference/engine.py): what Python's engine asked of the outside in a minute or so
// of some trouble, what it was answered, and when, to the microsecond. This engine must ask the same.

// line is something asked of the outside: its moment, what it is, with what, how long the answer took, and the answer.
type line struct {
	at    time.Duration
	what  string
	given string
	takes time.Duration
	reply *pyjson.Object
}

func (l *line) UnmarshalJSON(data []byte) error {
	read, err := pyjson.Unmarshal(data)
	if err != nil {
		return err
	}
	parts := read.([]any)
	l.at, l.takes = time.Duration(parts[0].(int64))*time.Microsecond, time.Duration(parts[3].(int64))*time.Microsecond
	l.what, l.given = parts[1].(string), parts[2].(string)
	read, err = pyjson.UnmarshalString(parts[4].(string))
	l.reply, _ = read.(*pyjson.Object)
	return err
}

// told are the lines of a story, played one after the other by the goroutine that asks them.
type told struct {
	begins time.Time
	lines  []line
	played int
	wrong  error // the first thing that was not asked as in the story
}

// next is asked something: it must be the next line, whose answer it gives in the line's time.
func (s *told) next(ctx context.Context, what string, given any) (*pyjson.Object, error) {
	if s.wrong != nil {
		return nil, nil //nolint:nilerr // said once, at the end
	}
	at, whole := time.Since(s.begins), written(given)
	if s.played == len(s.lines) {
		s.wrong = fmt.Errorf("after the last line, at %v: %s %s", at, what, pytext.Head(whole, 600))
		return nil, nil
	}
	wanted := s.lines[s.played]
	s.played++
	if wanted.what != what || wanted.given != brief(whole) || wanted.at != at {
		s.wrong = fmt.Errorf("line %d of %d: at %v, %s %s\nin the story: at %v, %s %s",
			s.played, len(s.lines), at, what, pytext.Head(whole, 1500), wanted.at, wanted.what, wanted.given)
		return nil, nil
	}
	if pauseOf(ctx, wanted.takes) != nil {
		return nil, ctx.Err()
	}
	if raised, is := wanted.reply.Get("raises").([]any); is {
		return wanted.reply, failure(raised[0].(string), raised[1])
	}
	return wanted.reply, nil
}

func pauseOf(ctx context.Context, long time.Duration) error {
	if long == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}

// over is what was not told as in the story, if anything.
func (s *told) over() error {
	if s.wrong == nil && s.played < len(s.lines) {
		left := s.lines[s.played]
		return fmt.Errorf("%d lines of the story are left, from: at %v, %s %s", len(s.lines)-s.played, left.at, left.what, left.given)
	}
	return s.wrong
}

// Enabled and the rest make the engine's log lines of the story too.
type spoken struct {
	*told
	name string
}

func (spoken) Enabled(context.Context, slog.Level) bool { return true }
func (s spoken) WithAttrs([]slog.Attr) slog.Handler     { return s }
func (s spoken) WithGroup(string) slog.Handler          { return s }
func (s spoken) Handle(ctx context.Context, record slog.Record) error {
	_, _ = s.next(ctx, "log", []string{levels[record.Level], s.name, record.Message})
	return nil
}

var levels = map[slog.Level]string{slog.LevelDebug: "DEBUG", slog.LevelInfo: "INFO", slog.LevelWarn: "WARNING", slog.LevelError: "ERROR"}

func written(given any) string {
	return string(pyjson.MustMarshal(given, pyjson.Style{Unicode: true, Default: func(value any) (any, error) {
		at, is := value.(time.Time)
		if !is {
			return nil, fmt.Errorf("a %T is no part of a story", value)
		}
		return moment(at), nil
	}}))
}

const keptCharacters = 40

// brief is a long text by its beginning and its digest, but for WATA_WHOLE, which has the stories written whole.
func brief(text string) string {
	if utf8.RuneCountInString(text) <= keptCharacters+14 || os.Getenv("WATA_WHOLE") != "" {
		return text
	}
	return pytext.Head(text, keptCharacters) + "… " + digest([]byte(text))
}

func digest(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])[:12]
}

func moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return pytime.ISO(at)
}

// inShort is some bars by their number, the first, the last and the digest of all.
func inShort(made []bars.Candle) []any {
	whole, err := runner.Text(made, false)
	if err != nil || len(made) == 0 {
		return []any{0, nil, nil, digest(whole)}
	}
	first, _ := runner.Text(made[:1], false)
	last, _ := runner.Text(made[len(made)-1:], false)
	return []any{len(made), pyjson.Raw(first[1 : len(first)-1]), pyjson.Raw(last[1 : len(last)-1]), digest(whole)}
}

// closed is the database, as pgx says it when it went away.
type closed struct{ words string }

func (c closed) Error() string        { return c.words }
func (c closed) Is(target error) bool { return target == syscall.ECONNRESET } //nolint:errorlint // the very one

func failure(kind string, said any) error {
	words, _ := said.(string)
	switch kind {
	case "ConnectionResetError":
		return closed{words}
	case "RunnerDown":
		return &runner.Down{Why: words}
	case "RunnerFailed":
		return &runner.Failed{Said: said.(*pyjson.Object)}
	case "Unreachable":
		return errors.New(words)
	case "CredentialsUnavailable", "NoWebServerToken":
		return errors.New(kind)
	}
	return &ask.Unanswered{Kind: kind, Words: words}
}

// outside is all that an engine reaches, but for its runners.
type outside struct {
	*told
	recordedFrom int64
	sources      map[string]string // the scripts, by their digest
	snapshots    []string
	within       time.Duration // the web server is waited for
}

func (o *outside) programs() (pine.Programs, error) {
	reply, err := o.next(context.Background(), "rules", nil)
	if err != nil || reply == nil {
		return pine.Programs{}, err
	}
	of, _ := pyjson.Whole(reply.Get("gives"))
	read, err := pyjson.UnmarshalString(o.snapshots[of])
	if err != nil {
		return pine.Programs{}, err
	}
	parts := read.([]any)
	found := pine.Programs{Contested: map[string]bool{}}
	for _, one := range parts[0].([]any) {
		program := &pine.Program{Rule: pine.ReadRule(one.(*pyjson.Object))}
		program.Source = o.sources[program.Script.SHA256]
		for _, library := range program.Libraries {
			program.LibrarySources = append(program.LibrarySources, o.sources[library.SHA256])
		}
		found.Ready = append(found.Ready, program)
	}
	for id, why := range parts[1].(*pyjson.Object).All() {
		found.Refused = append(found.Refused, pine.Refused{ID: id, Why: why.(string)})
	}
	for _, indice := range parts[2].([]any) {
		found.Contested[indice.(string)] = true
	}
	return found, nil
}

func (o *outside) CapitalWrittenUntil(ctx context.Context) (until int64, there bool, err error) {
	reply, err := o.next(ctx, "covered", nil)
	until, there = pyjson.Whole(reply.Get("gives"))
	return until, there, err
}

func (o *outside) CapitalAsset(ctx context.Context, epic string) (asset postgres.CapitalAsset, there bool, err error) {
	reply, err := o.next(ctx, "instrument", epic)
	found, there := reply.Get("gives").(*pyjson.Object)
	if !there || err != nil {
		return asset, false, err
	}
	asset.ID, _ = pyjson.Whole(found.Get("id"))
	if decimals, is := pyjson.Whole(found.Get("decimals")); is {
		asset.Decimals = new(int(decimals))
	}
	return asset, true, nil
}

func (o *outside) CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	reply, err := o.next(ctx, "rows", []int64{instrument, from.Unix(), until.Unix()})
	if err != nil || reply == nil {
		return bars.Rows{}, err
	}
	rows := recorded(instrument, max(from.Unix(), o.recordedFrom), until.Unix())
	if count, _ := pyjson.Whole(reply.Get("gives")); int(count) != rows.Len() {
		o.wrong = fmt.Errorf("%d rows are recorded from %v to %v, %d in the story", rows.Len(), from, until, count)
	}
	return rows, nil
}

// recorded are the ten seconds of an instrument, by the rule of the stories.
func recorded(instrument, from, until int64) bars.Rows {
	var rows bars.Rows
	price := func(place int64) int64 {
		wave := place%260 - 130
		return 230_000 + 9_000*instrument + 4*max(wave, -wave) + place*7919%97
	}
	for place := (from + 9) / 10; place < (until+9)/10; place++ {
		if place%89 == 17 || place%211 >= 100 && place%211 < 108 {
			continue
		}
		opened, last := price(place), price(place+1)
		tenths := [4]int64{opened, max(opened, last) + place*31%13, min(opened, last) - place*17%11, last}
		prices := func(more int64) bars.OHLC {
			return bars.OHLC{
				Open: float64(tenths[0]+more) / 10, High: float64(tenths[1]+more) / 10,
				Low: float64(tenths[2]+more) / 10, Close: float64(tenths[3]+more) / 10,
			}
		}
		asked := prices(12)
		if place%17 == 5 {
			asked = bars.OHLC{Open: bars.Missing(), High: bars.Missing(), Low: bars.Missing(), Close: bars.Missing()}
		}
		rows.Add(place*10, prices(0), asked, place*13%40)
	}
	return rows
}

func (o *outside) JournalSignal(ctx context.Context, s postgres.RaisedSignal) (id int64, isNew bool, err error) {
	reply, err := o.next(ctx, "journal", pyjson.Obj(
		"rule_id", s.RuleID, "rule_name", s.RuleName, "script_id", s.ScriptID, "script_version", s.ScriptVersion, "asset", s.Asset, "side", s.Side,
		"bars", s.Bars, "bar_time", moment(s.BarTime), "bar_closed_at", moment(s.BarClosedAt), "alert_key", s.AlertKey, "alert_title", pyjson.OrNull(s.AlertTitle),
		"alert_message", s.AlertMessage, "action", pyjson.TextOrNull(s.Action), "indice", s.Index, "confidence", pyjson.OrNull(s.Confidence), "mode", s.Mode,
		"raised_at", moment(s.RaisedAt), "outcome", s.Outcome, "detail", pyjson.TextOrNull(s.Detail),
	))
	id, isNew = pyjson.Whole(reply.Get("gives"))
	return id, isNew, err
}

func (o *outside) CompleteSignal(ctx context.Context, id int64, s postgres.SentSignal) error {
	_, err := o.next(ctx, "complete", []any{id, s.Outcome, moment(s.At), pyjson.OrNull(s.HTTPStatus), pyjson.TextOrNull(s.UUID), pyjson.OrNull(s.Detail)})
	return err
}

func (o *outside) WriteEngineState(ctx context.Context, s postgres.EngineState) error {
	if s.State == "error" {
		// The tick that failed was handed over just before: whether its rows still wait is the luck of what writes them.
		s.Figures.In("monitoring").Set("waiting", nil)
	}
	_, err := o.next(ctx, "state", pyjson.Obj(
		"updated_at", moment(s.UpdatedAt), "started_at", moment(s.StartedAt), "version", s.Version, "state", s.State, "detail", s.Detail, "figures", s.Figures,
	))
	return err
}

func (o *outside) ReplaceRuleStates(ctx context.Context, states []postgres.RuleState) error {
	given := make([]*pyjson.Object, len(states))
	for i, s := range states {
		given[i] = pyjson.Obj("rule_id", s.RuleID, "updated_at", moment(s.UpdatedAt), "state", s.State, "detail", pyjson.TextOrNull(s.Detail), "mode", s.Mode)
		if s.ScriptVersion != nil {
			given[i].Set("script_version", *s.ScriptVersion).Set("bars", *s.Bars).
				Set("last_bar_time", moment(s.LastBarTime)).Set("last_alert_at", moment(s.LastAlertAt))
		}
		given[i].Set("figures", s.Figures)
	}
	_, err := o.next(ctx, "rule states", given)
	return err
}

func (o *outside) token(ctx context.Context) (string, error) {
	reply, err := o.next(ctx, "token", nil)
	return reply.Text("gives"), err
}

func (o *outside) post(ctx context.Context, r ask.Request) (*ask.Answer, error) {
	headers := &pyjson.Object{}
	for _, name := range slices.Sorted(maps.Keys(r.Headers)) {
		headers.Set(name, r.Headers[name])
	}
	within := r.Within
	if within == 0 {
		within = o.within
	}
	reply, err := o.next(ctx, "post", []any{r.URL, r.JSON, headers, within.Seconds()})
	if err != nil {
		return nil, err
	}
	answer := &ask.Answer{}
	if gives, is := reply.Get("gives").([]any); is {
		status, _ := pyjson.Whole(gives[0])
		answer.Status, answer.Body = int(status), []byte(gives[1].(string))
	}
	return answer, nil
}

func (o *outside) tell(ctx context.Context, text string) error {
	_, err := o.next(ctx, "tell", text)
	return err
}

// beside is where the engine's measures of itself are kept.
type beside struct{ *told }

func (b beside) WriteMonitoring(ctx context.Context, ticks []postgres.EngineTick, runs []postgres.RuleRun) error {
	ticked, ran := make([]*pyjson.Object, len(ticks)), make([]*pyjson.Object, len(runs))
	for i, t := range ticks {
		deferred := t.Deferred
		if deferred == nil {
			deferred = []string{}
		}
		ticked[i] = pyjson.Obj(
			"tick_at", moment(t.At), "ended_at", moment(t.EndedAt), "milliseconds", t.Took, "read_ms", t.Read, "rows_read", t.RowsRead, "write_ms", t.Wrote,
			"covered_until", moment(t.CoveredUntil), "rules_on", t.RulesOn, "runs", t.Runs, "loads", t.Loads, "failed", t.Failed, "deferred_rules", deferred,
			"skipped", t.Skipped, "restarted", t.Restarted, "error", pyjson.TextOrNull(t.Error), "runner_starts", pyjson.OrNull(t.RunnerStarts),
			"shadow_runner_starts", pyjson.OrNull(t.ShadowRunnerStarts), "live_rss_mb", pyjson.OrNull(t.LiveRSS), "live_peak_mb", pyjson.OrNull(t.LivePeak),
			"shadow_rss_mb", pyjson.OrNull(t.ShadowRSS), "shadow_peak_mb", pyjson.OrNull(t.ShadowPeak), "figures", t.Figures,
		)
	}
	for i, r := range runs {
		ran[i] = pyjson.Obj(
			"rule_id", r.RuleID, "tick_at", moment(r.Tick), "mode", r.Mode, "runner", r.Runner, "kind", r.Kind, "started_at", moment(r.StartedAt),
			"ended_at", moment(r.EndedAt), "done_at", moment(r.DoneAt), "milliseconds", r.Took, "pinets_ms", pyjson.OrNull(r.PineTS), "bars_given", r.BarsGiven,
			"bars_held", pyjson.OrNull(r.BarsHeld), "bar_closed_at", moment(r.BarClosedAt), "asks", r.Asks, "asks_ms", r.AsksTook, "alerts", r.Alerts,
			"signals", r.Signals, "outcome", r.Outcome, "detail", pyjson.TextOrNull(r.Detail), "figures", r.Figures,
		)
	}
	_, err := b.next(ctx, "write", []any{ticked, ran})
	return err
}

func (b beside) PurgeMonitoring(ctx context.Context, before time.Time) (int64, error) {
	reply, err := b.next(ctx, "purge", moment(before))
	removed, _ := pyjson.Whole(reply.Get("gives"))
	return removed, err
}

// playedRunner is one of the two runners of a story.
type playedRunner struct {
	*outside
	engine   *engine
	name     string
	running  bool
	starts   int
	asked    int
	versions runner.Versions
}

func (r *playedRunner) Start(ctx context.Context) (runner.Versions, error) {
	r.starts++
	if _, err := r.next(ctx, "start", r.name); err != nil {
		return runner.Versions{}, err
	}
	r.versions, r.running = runner.Versions{PineTS: "0.13.1+zone-format", Node: "v24.1.0"}, true
	return r.versions, nil
}

func (r *playedRunner) Stop() {
	r.running = false
	_, _ = r.next(context.Background(), "stop", r.name)
}

func (r *playedRunner) Running() bool             { return r.running }
func (r *playedRunner) Versions() runner.Versions { return r.versions }
func (r *playedRunner) Starts() int               { return r.starts }
func (r *playedRunner) Memory() (process.Memory, bool) {
	more := float64(r.asked) / 2
	return process.Memory{Held: 200 + more, Most: 210.5 + more}, r.running
}

func (r *playedRunner) request(ctx context.Context, message *pyjson.Object) (*pyjson.Object, error) {
	r.asked++
	reply, err := r.next(ctx, "request", []any{r.name, message})
	if reply.Get("gone") == true {
		r.running = false
	}
	if err != nil {
		return nil, err
	}
	asks := reply.List("asks")
	for _, one := range asks {
		given := one.(*pyjson.Object)
		asked := runner.Ask{Ticker: given.Text("ticker"), Timeframe: given.Text("timeframe")}
		if from, is := pyjson.Number(given.Get("from")); is {
			asked.From = &from
		}
		if to, is := pyjson.Number(given.Get("to")); is {
			asked.To = &to
		}
		var said any
		if made, err := r.engine.series(ctx, asked); err != nil {
			said = err.Error()
		} else {
			said = inShort(made)
		}
		_, _ = r.next(ctx, "series", said)
	}
	gives, _ := reply.Get("gives").(*pyjson.Object)
	return gives, nil
}

func (r *playedRunner) Load(ctx context.Context, load *runner.Load) (*runner.Answer, error) {
	return answered(r.request(ctx, load.Message(inShort(load.Bars))))
}

func (r *playedRunner) Append(ctx context.Context, rule string, made []bars.Candle) (*runner.Answer, error) {
	return answered(r.request(ctx, pyjson.Obj("op", "append", "rule", rule, "bars", inShort(made))))
}

func answered(said *pyjson.Object, err error) (*runner.Answer, error) {
	if err != nil {
		return nil, err
	}
	return runner.ReadAnswer(said), nil
}

func (r *playedRunner) Check(ctx context.Context, rule string) (*runner.Checked, error) {
	said, err := r.request(ctx, pyjson.Obj("op", "check", "rule", rule))
	if err != nil {
		return nil, err
	}
	return runner.ReadChecked(said), nil
}

func (r *playedRunner) Unload(ctx context.Context, rule string) error {
	_, err := r.request(ctx, pyjson.Obj("op", "unload", "rule", rule))
	return err
}

// section is the configuration of a story.
type section struct{ engine any }

func (s section) Value(path string) any {
	switch path {
	case "trade.config.ta_engine":
		return s.engine
	case "trade.config.signal_polling":
		return pyjson.Obj("service_url", "http://web.test/")
	}
	return nil
}

func TestTheEngineDoesWhatPythonDoes(t *testing.T) {
	scripts := map[string]string{}
	reference.Each(t, "sources", func(q struct{ SHA256, Source string }) error {
		scripts[q.SHA256] = q.Source
		return nil
	})
	type story struct {
		Begins, Lasts    int64
		RecordedFrom     int64 `json:"recorded_from"`
		Section, Sources string
		Snapshots        []string
		Lines, Beside    []line
	}
	reference.Each(t, "stories", func(q story) (different error) {
		synctest.Test(t, func(t *testing.T) {
			begins := time.UnixMicro(q.Begins).UTC()
			time.Sleep(time.Until(begins))
			given, err := pyjson.UnmarshalString(q.Section)
			if err != nil {
				t.Fatal(err)
			}
			settings, err := pine.ReadEngineSettings(section{given})
			if err != nil {
				t.Fatal(err)
			}
			sources, err := pyjson.UnmarshalString(q.Sources)
			if err != nil {
				t.Fatal(err)
			}
			whole, aside := &told{begins: begins, lines: q.Lines}, &told{begins: begins, lines: q.Beside}
			around := &outside{told: whole, recordedFrom: q.RecordedFrom, sources: scripts, snapshots: q.Snapshots, within: settings.RequestTimeout}
			e, err := newEngine(settings)
			if err != nil {
				t.Fatal(err)
			}
			e.pythons = true
			e.version, e.sources, e.log = "0.1", rules.SourcesFrom(sources), slog.New(spoken{whole, "src.ta_engine.engine"})
			e.programs, e.feed, e.journal, e.tell = around.programs, around, around, around.tell
			e.hand = &sender{address: settings.WebServer, ask: around.post, read: around.token, log: slog.New(spoken{whole, "src.ta_engine.sender"})}
			e.measured = newMonitoring(beside{aside}, settings.MonitoringDays, slog.New(spoken{aside, "src.ta_engine.monitoring"}))
			e.live = liveSlot(&playedRunner{outside: around, engine: e, name: "live"}, settings)
			e.shadow = shadowSlot(&playedRunner{outside: around, engine: e, name: "shadow"}, settings)
			ctx, end := context.WithTimeout(t.Context(), time.Duration(q.Lasts)*time.Microsecond)
			defer end()
			e.serve(ctx, func() {})
			different = errors.Join(whole.over(), aside.over())
		})
		return different
	})
}
