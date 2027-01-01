package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

// floor is the trader's outside in a play: Saxo, the watchlist and the search answer what they answered Python at the same
// moment, the rows are made up.
type floor struct {
	*brokertest.Stage
	broker.Days // never asked: the report is another's (internal/broker)

	answers []*pyjson.Object
	given   map[string]int64 // which of them, by moment, kind and question

	details map[int]*pyjson.Object

	mu   sync.Mutex
	risk postgres.RiskState
	held []string // the ids of the positions WATA manages
}

func newFloor(t *testing.T, play, want *pyjson.Object) *floor {
	f := &floor{Stage: brokertest.New(t, play), given: map[string]int64{}, details: map[int]*pyjson.Object{}}
	f.answers = want.Objects("answers")
	for _, one := range want.List("events") {
		if event := one.([]any); event[1] == "asked" {
			index, _ := pyjson.Whole(event[4])
			f.given[brokertest.Written([]any{event[0], event[2], event[3]})] = index
		}
	}
	f.Answer = f.answer
	for _, one := range play.Objects("managed") {
		f.held = append(f.held, one.Text("position_id"))
	}
	at := func(key string) time.Time {
		since, is := pyjson.Whole(play.In("risk").Get(key))
		if !is {
			return time.Time{}
		}
		return f.Begun.Add(milli(since))
	}
	f.risk = postgres.RiskState{
		LastLoss: at("last_loss"), PausedSince: at("paused"), PausedByAccountGuard: at("by_guard"), PausedByEdgeGuard: at("by_edge"), ResumedAt: at("resumed"),
	}
	return f
}

// Log leaves out what a rehearsal took of the machine, which is never the same.
func (f *floor) Log() *slog.Logger { return slog.New(lines{f.Stage.Log().Handler()}) }

type lines struct{ slog.Handler }

var effortful = regexp.MustCompile(`processor \d+ ms, \d+ page`)

func (l lines) WithAttrs(attributes []slog.Attr) slog.Handler {
	return lines{l.Handler.WithAttrs(attributes)}
}
func (l lines) Handle(ctx context.Context, r slog.Record) error {
	r.Message = effortful.ReplaceAllString(r.Message, "processor ? ms, ? page")
	return l.Handler.Handle(ctx, r)
}

func milli(count int64) time.Duration { return time.Duration(count) * time.Millisecond }

func (f *floor) now() int64 { return time.Since(f.Begun).Round(time.Millisecond).Milliseconds() }

// raised is an error of the search, as Python raised it.
type raised struct{ kind, words string }

func (r *raised) Kind() string  { return r.kind }
func (r *raised) Error() string { return r.words }

func (f *floor) answer(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	index, is := f.given[brokertest.Written([]any{f.now(), kind, asked})]
	if !is {
		f.Note("asked", kind, asked, "never by Python at that moment")
		return nil, errors.New("Python asked nothing then")
	}
	f.Note("asked", kind, asked, index)
	answer := f.answers[index]
	if of := answer.List("raises"); of != nil {
		after, _ := pyjson.Real(answer.Get("after"))
		time.Sleep(time.Duration(math.Round(after*1000)) * time.Millisecond)
		return nil, &raised{of[0].(string), of[1].(string)}
	}
	return f.Given(ctx, path, answer)
}

const capabilities = "openapi/root/v1/sessions/capabilities/"

func (f *floor) Session(ctx context.Context) (saxo.Session, error) {
	level, err := f.answer(ctx, "session", capabilities, nil)
	return saxo.Session{TradeLevel: level.Text("TradeLevel"), DataLevel: level.Text("DataLevel")}, err
}

func (f *floor) TakeFullTrading(ctx context.Context) error {
	_, err := f.answer(ctx, "full", capabilities, nil)
	return err
}

// The turbos

func (f *floor) best(ctx context.Context, underlying any, direction turbo.Direction, _ *slog.Logger) (*pyjson.Object, error) {
	found, err := f.answer(ctx, "watchlist", "", []any{underlying, string(direction)})
	if found.Len() == 0 {
		return nil, err
	}
	return found, err
}

func (f *floor) Find(ctx context.Context, s finder.Search) (*pyjson.Object, error) {
	return f.answer(ctx, "turbos", "", []any{s.Exchange, s.Underlying, string(s.Direction)})
}

// Details are asked once for each turbo, as finder.Finder does.
func (f *floor) Details(ctx context.Context, uic int, assetType string) (*pyjson.Object, error) {
	if f.details[uic] == nil {
		path := fmt.Sprintf("openapi/ref/v1/instruments/details/%d/%s", uic, assetType)
		told, err := f.answer(ctx, "details", path, []any{uic, assetType})
		if err != nil {
			return nil, err
		}
		f.details[uic] = told
	}
	return f.details[uic], nil
}

// The rows

func (f *floor) RiskState(context.Context) (postgres.RiskState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.risk, f.Failing("risk")
}

func (f *floor) RecordLoss(ctx context.Context, at time.Time) error {
	err := f.Stage.RecordLoss(ctx, at)
	if err == nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.risk.LastLoss = at
	}
	return err
}

func (f *floor) PauseByAccountGuard(_ context.Context, at time.Time) error {
	if err := f.Failing("pause"); err != nil {
		return err
	}
	f.Note("paused", f.Moment(at))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.risk.PausedSince, f.risk.PausedByAccountGuard = at, at
	return nil
}

func (f *floor) HighestBalance(context.Context, time.Time) (*float64, error) {
	if highest, is := pyjson.Real(f.Play.Get("highest")); is {
		return &highest, f.Failing("highest")
	}
	return nil, f.Failing("highest")
}

func (f *floor) PercentToday(ctx context.Context) (float64, error) {
	if err := f.Failing("today"); err != nil {
		return 0, err
	}
	return f.Stage.PercentToday(ctx)
}

func (f *floor) ProfitToday(context.Context) (float64, error) {
	made, _ := pyjson.Real(f.Play.Get("made"))
	return made, f.Failing("made")
}

func (f *floor) BalanceBefore(context.Context, pytime.Date) (*float64, error) {
	if before, is := pyjson.Real(f.Play.Get("before")); is {
		return &before, f.Failing("before")
	}
	return nil, f.Failing("before")
}

func (f *floor) TradesToday(context.Context) (int, error) {
	count, _ := pyjson.Whole(f.Play.Get("trades"))
	return int(count), f.Failing("trades")
}

func (f *floor) ResultsToday(context.Context) (results []float64, err error) {
	for _, one := range f.Play.List("results") {
		percent, _ := pyjson.Real(one)
		results = append(results, percent)
	}
	return results, f.Failing("results")
}

func (f *floor) RecordOrder(ctx context.Context, o postgres.Order) error {
	if err := f.Failing("order"); err != nil {
		return err
	}
	return f.Stage.RecordOrder(ctx, o)
}

func (f *floor) RecordPosition(_ context.Context, p postgres.Position) error {
	if err := f.Failing("position"); err != nil {
		return err
	}
	opened, status := any(nil), p.Status
	if !p.OpenedAt.IsZero() {
		opened = pytime.ISO(p.OpenedAt.UTC())
	}
	if status == "" {
		status = "Open"
	}
	resting := make([]any, len(p.Related))
	for i, one := range p.Related {
		resting[i] = one
	}
	f.Note("position", pyjson.Obj(
		"action", p.Direction, "position_id", p.ID, "position_amount", pyjson.OrNull(p.Amount), "position_open_price", pyjson.OrNull(p.OpenPrice),
		"position_total_open_price", pyjson.OrNull(p.OpenTotal), "position_status", status, "position_kind", "main", "execution_time_open", opened,
		"order_id", p.OrderID, "related_order_id", resting, "instrument_name", pyjson.OrNull(p.Instrument.Name),
		"instrument_symbol", pyjson.OrNull(p.Instrument.Symbol), "instrument_uic", pyjson.OrNull(p.Instrument.UIC),
		"instrument_currency", pyjson.OrNull(p.Instrument.Currency)))
	f.Hold(p.ID, p.Direction)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = append(f.held, p.ID)
	return nil
}

func (f *floor) RecordClosure(ctx context.Context, id string, c postgres.Closure) error {
	err := f.Stage.RecordClosure(ctx, id, c)
	if err == nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.held = slices.DeleteFunc(f.held, func(one string) bool { return one == id })
	}
	return err
}

func (f *floor) KeepStop(_ context.Context, positionID, orderID string) error {
	if err := f.Failing("stop"); err != nil {
		return err
	}
	f.Note("stop", positionID, []any{orderID})
	return nil
}

func (f *floor) RecordDecision(_ context.Context, d postgres.Decision) error {
	if err := f.Failing("journal"); err != nil {
		return err
	}
	f.Note("journal", pyjson.Obj(
		"signal_uuid", d.SignalUUID, "action", nullable(d.Action), "indice", nullable(d.Index), "confidence", pyjson.OrNull(d.Confidence),
		"signal_timestamp", f.Moment(d.SignalAt), "received_timestamp", f.Moment(d.ReceivedAt), "alert_timestamp", f.Moment(d.AlertAt),
		"decided_at", f.Moment(d.DecidedAt), "outcome", d.Outcome, "reason", nullable(d.Reason), "position_id", nullable(d.PositionID),
		"order_id", nullable(d.OrderID)))
	return nil
}

// publish is the queue of the position monitor's.
func (f *floor) publish(_ context.Context, message []byte) error {
	if err := f.Failing("monitor"); err != nil {
		return err
	}
	f.Note("handed", "trading-ops", string(message))
	return nil
}

// The login

func (f *floor) renewal() []any {
	var now []any
	for _, one := range f.Play.List("login") {
		if since, _ := pyjson.Whole(one.([]any)[0]); since <= f.now() {
			now = one.([]any)
		}
	}
	return now
}

func (f *floor) Refused() string {
	why, _ := f.renewal()[1].(string)
	return why
}

func (f *floor) Lapses(context.Context) (time.Time, error) {
	if err := f.Failing("login"); err != nil {
		return time.Time{}, err
	}
	if at, is := pyjson.Whole(f.renewal()[2]); is {
		return f.Begun.Add(milli(at)), nil
	}
	return time.Time{}, nil
}

// server is the web server's signals, as its poller gives them.
type server struct {
	*floor
	left    []arrival
	latest  []*pyjson.Object // the last of each index, in the order they were first seen
	down    [][2]int64
	holds   int64
	pausing time.Duration
}

type arrival struct {
	at     int64
	signal *pyjson.Object
}

func newServer(f *floor) *server {
	polls := f.Play.In("polls")
	s := &server{floor: f}
	s.holds, _ = pyjson.Whole(polls.Get("held"))
	every, _ := pyjson.Whole(polls.Get("every"))
	s.pausing = milli(every)
	for _, one := range polls.List("down") {
		since, _ := pyjson.Whole(one.([]any)[0])
		until, _ := pyjson.Whole(one.([]any)[1])
		s.down = append(s.down, [2]int64{since, until})
	}
	for _, one := range f.Play.List("signals") {
		at, _ := pyjson.Whole(one.([]any)[0])
		s.left = append(s.left, arrival{at, one.([]any)[1].(*pyjson.Object)})
	}
	return s
}

func (s *server) held() bool          { return s.holds > 0 }
func (s *server) pace() time.Duration { return s.pausing }

func (s *server) reached() error {
	for _, one := range s.down {
		if now := s.now(); one[0] <= now && now < one[1] {
			time.Sleep(4 * time.Millisecond)
			return &ask.Unanswered{Kind: "ConnectError", Words: "All connection attempts failed"}
		}
	}
	return nil
}

func (s *server) arrived() []*pyjson.Object {
	var all []*pyjson.Object
	for len(s.left) > 0 && s.left[0].at <= s.now() {
		all, s.left = append(all, s.left[0].signal), s.left[1:]
	}
	return all
}

func (s *server) next(ctx context.Context) ([]*pyjson.Object, error) {
	if !s.held() {
		return s.all(ctx)
	}
	for end := s.now() + s.holds; ; {
		if err := s.reached(); err != nil {
			return nil, err
		}
		if fresh := s.arrived(); len(fresh) > 0 || s.now() >= end {
			return fresh, nil
		}
		until := end
		if len(s.left) > 0 {
			until = min(until, s.left[0].at)
		}
		for _, one := range s.down {
			if one[0] > s.now() {
				until = min(until, one[0])
			}
		}
		_ = pause.For(ctx, milli(until-s.now()))
		if s.now() < until {
			return nil, ctx.Err()
		}
	}
}

func (s *server) all(ctx context.Context) ([]*pyjson.Object, error) {
	if err := s.reached(); err != nil {
		return nil, err
	}
	for _, one := range s.arrived() {
		same := func(kept *pyjson.Object) bool { return pyjson.Equal(kept.Get("indice"), one.Get("indice")) }
		if i := slices.IndexFunc(s.latest, same); i >= 0 {
			s.latest[i] = one
		} else {
			s.latest = append(s.latest, one)
		}
	}
	found, read := slices.Clone(s.latest), s.now()+4
	_ = pause.For(ctx, 4*time.Millisecond)
	if s.now() < read {
		return nil, ctx.Err()
	}
	return found, nil
}

// over is a trader over a floor and a watchlist, with the settings of the floor's play, which keeps its files in a folder.
func over(t *testing.T, f *floor, watchlist shortlist, folder string) (*trader, *config.Config) {
	t.Helper()
	c, log := brokertest.Configured(t, f.Play, folder), f.Log()
	settings, err := settingsOf(c)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := rules.Lines(c.Text("trade.config.general.timezone", "Europe/Paris"), c.Rule("risk_management"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		log.Info(line)
	}
	trader, err := newTrader(c, settings, outside{
		saxo: f, account: saxo.Account{Key: "KEY-A", ClientKey: "KEY-C"}, login: f, turbos: f, watchlist: watchlist, rows: f, say: f.Say,
		hand: toMonitor(f.publish, log),
	}, log)
	if err != nil {
		t.Fatal(err)
	}
	trader.report = func(context.Context) error {
		f.Note("report")
		return f.Failing("report")
	}
	trader.sales.Report = trader.report
	return trader, c
}

// atWork plays a play out, from the trader's start to its stop, and gives what is left of it.
func atWork(t *testing.T, f *floor, folder string) any {
	trader, c := over(t, f, f, folder)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	lasts, _ := pyjson.Whole(f.Play.Get("lasts"))
	time.AfterFunc(milli(lasts), stop)
	between, end := context.WithCancel(t.Context())
	var warm sync.WaitGroup
	if every := c.Number("trade.config.general.keep_warm_interval_seconds", 30); every > 0 {
		warm.Go(func() { trader.keepReady(between, seconds(every)) })
	}
	signals := newServer(f)
	in := &inbox{log: trader.log, journal: trader.journal, replays: 10, seen: recent{most: 256}}
	trader.run(ctx, signals, in)
	end()
	warm.Wait()
	trader.finish()

	timings, selling, open := &pyjson.Object{}, []any{}, []any{}
	for _, one := range must(os.ReadDir(folder))(t) {
		timings.Set(one.Name(), string(must(os.ReadFile(filepath.Join(folder, one.Name())))(t)))
	}
	slices.Sort(f.held)
	for _, id := range f.held {
		open = append(open, id)
	}
	for _, id := range []string{"5001", "5002", "6001", "6002", "6003", "6004", "6005", "6006"} {
		if trader.sales.UnderWay(id) {
			selling = append(selling, id)
		}
	}
	return pyjson.Obj("watch", trader.watch.figures(), "selling", selling, "timings", timings, "open", open)
}

func must[T any](value T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

type played struct {
	In   string
	Want string
}

func TestSignalsAreTradedAsPythonTradesThem(t *testing.T) {
	reference.Each(t, "plays", func(c played) (differs error) {
		play, want := brokertest.Object(t, c.In), brokertest.Object(t, c.Want)
		folder := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			begins := must(time.Parse("2006-01-02T15:04:05.000", play.Text("begins")))(t)
			time.Sleep(time.Until(begins))
			f := newFloor(t, play, want)
			differs = f.Differs(atWork(t, f, folder), want)
			// A purchase that fails on the balance leaves its search for a turbo running, as Python's gather does: it ends
			// before the bubble does.
			time.Sleep(time.Hour)
		})
		return differs
	}, reference.Renamed{
		Was: "until someone logs in again (watasaxoauth, or the admin's Saxo page).",
		Is:  "until you sign in again (the System page, Saxo connection, or watasaxoauth on the server).",
	})
}
