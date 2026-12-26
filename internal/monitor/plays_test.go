package monitor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
)

// floor is the monitor's outside in a play: Saxo and its stream tell what they told Python at the same moment, the rows are
// made up. conformance/reference/monitor.py is the same in Python.
type floor struct {
	*brokertest.Stage
	broker.Days // never asked: the report is another's (internal/broker)

	positions []*pyjson.Object
	told      []int64
	answers   []*pyjson.Object
	given     map[string]int64 // which of them, by moment, kind and question
	listed    map[int64]int64  // which of them the stream told, by moment

	mu      sync.Mutex
	ended   map[string]bool // the rows closed
	adopted []postgres.OpenPosition
	reasons map[string]string // of WATA's sales
	toSell  []postgres.ToSell
}

func (f *floor) ToSell(context.Context) ([]postgres.ToSell, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.toSell), nil
}

func (f *floor) ReplaceToSell(_ context.Context, wanted []postgres.ToSell) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toSell = slices.Clone(wanted)
	return nil
}

func newFloor(t *testing.T, play, want *pyjson.Object) *floor {
	f := &floor{
		Stage: brokertest.New(t, play), positions: play.Objects("positions"), answers: want.Objects("answers"),
		given: map[string]int64{}, listed: map[int64]int64{}, ended: map[string]bool{}, reasons: map[string]string{},
	}
	for _, one := range want.List("events") {
		switch event := one.([]any); event[1] {
		case "asked":
			f.given[brokertest.Written([]any{event[0], event[2], event[3]})] = whole(event[4])
		case "told":
			f.listed[whole(event[0])] = whole(event[2])
		}
	}
	for _, one := range play.List("told") {
		f.told = append(f.told, whole(one))
	}
	f.Answer = f.answer
	return f
}

func whole(value any) int64 {
	n, _ := pyjson.Whole(value)
	return n
}

func real(value any) float64 {
	x, _ := pyjson.Real(value)
	return x
}

func milli(count int64) time.Duration { return time.Duration(count) * time.Millisecond }

func (f *floor) now() int64 { return time.Since(f.Begun).Round(time.Millisecond).Milliseconds() }

// until waits for a moment of the play, and says whether ctx still goes on.
func (f *floor) until(ctx context.Context, at int64) bool {
	return pause.For(ctx, time.Until(f.Begun.Add(milli(at)))) == nil
}

// during says whether now is between the two moments of a list.
func (f *floor) during(span any) bool {
	both, is := span.([]any)
	return is && whole(both[0]) <= f.now() && f.now() < whole(both[1])
}

// Saxo

func (f *floor) answer(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	index, is := f.given[brokertest.Written([]any{f.now(), kind, asked})]
	if !is {
		f.Note("asked", kind, asked, "never by Python at that moment")
		return nil, errors.New("Python asked nothing then")
	}
	f.Note("asked", kind, asked, index)
	answer := f.answers[index]
	if body, is := answer.Get("body").(*pyjson.Object); is && body.Has("rows") {
		answer = pyjson.Obj("after", answer.Get("after"), "body", pyjson.Obj("Data", f.made(body)))
	}
	return f.Given(ctx, path, answer)
}

// made are positions as Saxo lists them: what never changes of each, with its quote and its state.
func (f *floor) made(body *pyjson.Object) []any {
	all := []any{}
	for _, one := range body.List("rows") {
		row := one.([]any)
		number := whole(row[0])
		listed, base := &pyjson.Object{}, &pyjson.Object{}
		for key, value := range f.positions[number].In("one").All() {
			listed.Set(key, value)
		}
		for key, value := range listed.In("PositionBase").All() {
			base.Set(key, value)
		}
		base.Set("CanBeClosed", row[3])
		base.Set("Status", row[4])
		listed.Set("PositionBase", base)
		if row[1] != nil || number%2 == 1 {
			listed.Set("PositionView", pyjson.Obj("Bid", row[1], "Ask", row[2]))
		}
		all = append(all, listed)
	}
	return all
}

// The stream

func (f *floor) Connected() bool { return !slices.ContainsFunc(f.Play.List("cut"), f.during) }

func (f *floor) LastHeard() time.Time {
	var last time.Time
	for _, at := range f.told {
		if at <= f.now() {
			last = f.Begun.Add(milli(at))
		}
	}
	return last
}

func (f *floor) Forget(sold ...string) []string {
	all := make([]any, len(sold))
	for i, id := range slices.Sorted(slices.Values(sold)) {
		all[i] = id
	}
	f.Note("forgot", all)
	return sold
}

// tell has the monitor told the positions at the moments written for it, the newest alone once it is done with those told.
func (f *floor) tell(ctx context.Context, m *monitor) {
	for i := 0; i < len(f.told); i++ {
		if !f.until(ctx, f.told[i]) {
			return
		}
		for i+1 < len(f.told) && f.told[i+1] <= f.now() {
			i++
		}
		if !f.until(ctx, onItsOwn(f.told[i], f.now())) {
			return
		}
		index, is := f.listed[f.now()]
		if !is {
			f.Note("told", "never to Python at that moment")
			return
		}
		f.Note("told", index)
		var held []saxo.Position
		for _, one := range f.made(f.answers[index]) {
			held = append(held, saxo.PositionOf(one.(*pyjson.Object)))
		}
		m.positionsTold(ctx, held)
	}
}

// onItsOwn is the first moment from now on that has the millisecond of its tenth of a second of what came at a moment: two
// things that come from outside never fall on one moment, whose order would be chance.
func onItsOwn(moment, now int64) int64 {
	const tenth = 100
	return max(moment, now+((moment-now)%tenth+tenth)%tenth)
}

// The rows

// unanswered is a table that did not answer in time, as the driver says it.
type unanswered struct{}

func (unanswered) Error() string { return "" }
func (unanswered) Kind() string  { return "TimeoutError" }
func (unanswered) Unwrap() error { return context.DeadlineExceeded }

// table is one of the tables, which may fail for a while, or be slow.
func (f *floor) table(ctx context.Context, name string) error {
	for _, one := range f.Play.List("tables") {
		fault := one.([]any)
		if fault[2] != name || !f.during(fault[:2]) {
			continue
		}
		if fault[3] == nil {
			return errors.New("no " + name)
		}
		if pause.For(ctx, milli(whole(fault[3]))) == nil {
			return nil
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return unanswered{}
		}
		return ctx.Err()
	}
	return nil
}

func (f *floor) rows() []postgres.OpenPosition {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := []postgres.OpenPosition{}
	for _, one := range f.positions {
		if row := one.List("row"); row[0] != nil && whole(row[0]) <= f.now() {
			direction, _ := row[1].(string)
			all = append(all, postgres.OpenPosition{ID: one.In("one").Text("PositionId"), Direction: direction})
		}
	}
	return slices.DeleteFunc(append(all, f.adopted...), func(one postgres.OpenPosition) bool { return f.ended[one.ID] })
}

func (f *floor) OpenPositions(ctx context.Context) ([]postgres.OpenPosition, error) {
	if err := f.table(ctx, "rows"); err != nil {
		return nil, err
	}
	return f.rows(), nil
}

func (f *floor) PercentToday(ctx context.Context) (float64, error) {
	return real(f.Play.Get("today")), f.table(ctx, "today")
}

func (f *floor) BestOf(ctx context.Context, id string) (float64, error) {
	err := f.table(ctx, "best")
	for _, one := range f.positions {
		if one.In("one").Text("PositionId") == id {
			return real(one.Get("best")), err
		}
	}
	return 0, err
}

func (f *floor) KeepBest(ctx context.Context, id string, percent float64) error {
	err := f.table(ctx, "keep best")
	if err == nil {
		f.Note("best", id, percent)
	}
	return err
}

func (f *floor) KeepWorst(ctx context.Context, id string, percent float64) error {
	err := f.table(ctx, "keep worst")
	if err == nil {
		f.Note("worst", id, percent)
	}
	return err
}

func (f *floor) RecordLoss(ctx context.Context, at time.Time) error {
	if err := f.table(ctx, "loss"); err != nil {
		return err
	}
	return f.Stage.RecordLoss(ctx, at)
}

func (f *floor) RecordClosure(ctx context.Context, id string, c postgres.Closure) error {
	err := f.table(ctx, "closure")
	if err == nil {
		err = f.Stage.RecordClosure(ctx, id, c)
	}
	if err == nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ended[id] = true
	}
	return err
}

func (f *floor) RecordPosition(ctx context.Context, p postgres.Position) error {
	if err := f.table(ctx, "insert"); err != nil {
		return err
	}
	f.Note("position", written(p))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adopted = append(f.adopted, postgres.OpenPosition{ID: p.ID, Direction: p.Direction})
	return nil
}

// written is the row of a position as Python gives it to the tables.
func written(p postgres.Position) *pyjson.Object {
	opened, direction := any(nil), any(nil)
	if !p.OpenedAt.IsZero() {
		opened = pytime.ISO(p.OpenedAt.UTC())
	}
	if p.Direction != "" {
		direction = p.Direction
	}
	resting := make([]any, len(p.Related))
	for i, one := range p.Related {
		resting[i] = one
	}
	return pyjson.Obj(
		"action", direction, "position_id", p.ID, "position_amount", pyjson.OrNull(p.Amount), "position_open_price", pyjson.OrNull(p.OpenPrice),
		"position_total_open_price", pyjson.OrNull(p.OpenTotal), "position_status", "Open", "position_kind", "main", "execution_time_open", opened,
		"order_id", p.OrderID, "related_order_id", resting, "instrument_name", pyjson.OrNull(p.Instrument.Name),
		"instrument_symbol", pyjson.OrNull(p.Instrument.Symbol), "instrument_uic", pyjson.OrNull(p.Instrument.UIC),
		"instrument_currency", pyjson.OrNull(p.Instrument.Currency))
}

func (f *floor) RecordRequest(ctx context.Context, r postgres.OrderRequest) error {
	if r.Purpose == "close" && r.Outcome == "accepted" && r.Reason != "" {
		f.mu.Lock()
		f.reasons[r.PositionID] = r.Reason
		f.mu.Unlock()
	}
	return f.Stage.RecordRequest(ctx, r)
}

func (f *floor) SaleReasons(ctx context.Context, ids []string) (map[string]string, error) {
	if err := f.table(ctx, "reasons"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	all := map[string]string{}
	for _, id := range ids {
		if reason, is := f.reasons[id]; is {
			all[id] = reason
		}
	}
	return all, nil
}

func (f *floor) Purchases(ctx context.Context, orders []string) (map[string]postgres.Purchase, error) {
	if err := f.table(ctx, "purchases"); err != nil {
		return nil, err
	}
	all := map[string]postgres.Purchase{}
	for _, one := range f.positions {
		order, row := one.In("one").In("PositionBase").Text("SourceOrderId"), one.List("row")
		if row[2] == true && slices.Contains(orders, order) {
			direction, _ := row[1].(string)
			all[order] = postgres.Purchase{Direction: direction, RequestedAt: f.Begun}
		}
	}
	return all, nil
}

// UnansweredPurchases are not Python's, which knows none: the test of theirs has them.
func (f *floor) UnansweredPurchases(context.Context, time.Time) ([]postgres.Unanswered, error) {
	return nil, nil
}

func (f *floor) ReplaceLiveValues(ctx context.Context, values []postgres.LiveValue) error {
	if err := f.table(ctx, "live"); err != nil {
		return err
	}
	all := make([]any, len(values))
	for i, one := range values {
		all[i] = []any{one.PositionID, one.Bid, one.Percent, f.Moment(one.SeenAt)}
	}
	f.Note("live", all)
	return nil
}

func (f *floor) Say(ctx context.Context, text string) error {
	f.Note("said", text)
	if long := whole(f.Play.Get("says")); long > 0 && pause.For(ctx, milli(long)) != nil {
		return ctx.Err()
	}
	return nil
}

// over is a monitor over an outside, with the settings of its play, which keeps its files in a folder.
func over(t *testing.T, f *floor, rows rows, folder string) *monitor {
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
	m, err := newMonitor(c, settings, outside{saxo: f, account: saxo.Account{Key: "KEY-A", ClientKey: "KEY-C"}, rows: rows, say: f.Say}, log)
	if err != nil {
		t.Fatal(err)
	}
	m.stream = f
	m.report = func(context.Context) error {
		f.Note("report")
		return nil
	}
	m.sales.Report = m.report
	return m
}

// atWork plays a play out, until some seconds after the monitor is asked to stop, and gives what is left of it.
func atWork(t *testing.T, f *floor, folder string) any {
	m := over(t, f, f, folder)
	working, end := context.WithCancel(t.Context())
	defer end()
	var loops sync.WaitGroup
	after := func(at int64, work func()) {
		loops.Go(func() {
			if f.until(working, at) {
				work()
			}
		})
	}
	after(2, func() { m.keepReconciled(working, m.settings.pace.reconcile) })
	after(3, func() { m.every(working, flatEvery, "Keeping positions flat failed", m.flatten) })
	after(4, func() { m.every(working, watchEvery, "Watching the position stream failed", m.watchStream) })
	after(5, func() { m.publishValues(working, m.settings.pace.values) })
	after(6, func() {
		for goesOn := true; goesOn; goesOn = pause.For(working, 15*time.Second) == nil {
			f.Note("figures", m.figures())
		}
	})
	after(0, func() { m.reconcileOnceSettled(working) })
	after(0, func() { f.tell(working, m) })
	after(0, func() {
		for _, one := range f.Play.List("asked") {
			at := whole(one.([]any)[0])
			if !f.until(working, at) || !f.until(working, onItsOwn(at, f.now())) {
				return
			}
			m.operation(working, []byte(one.([]any)[1].(string)))
		}
	})
	after(0, func() {
		for _, one := range f.Play.List("index") {
			if !f.until(working, whole(one.([]any)[0])) {
				return
			}
			if price := real(one.([]any)[1]); m.index != nil {
				m.index.take(pyjson.MustMarshal(pyjson.Obj("type", "quote", "ref", "capital/US100", "bid", price-0.5, "ask", price+0.5,
					"rx", pytime.Timestamp(time.Now())*1000), pyjson.Style{}))
			}
		}
	})

	lasts := whole(f.Play.Get("lasts"))
	f.until(t.Context(), lasts)
	loops.Go(func() { m.stop(time.Minute) })
	f.until(t.Context(), lasts+8000)
	end()
	loops.Wait()
	m.sales.Wait(time.Minute)
	m.records.Wait()

	selling, open, files := []any{}, []any{}, &pyjson.Object{}
	for _, one := range f.positions {
		if id := one.In("one").Text("PositionId"); m.sales.UnderWay(id) {
			selling = append(selling, id)
		}
	}
	for _, one := range f.rows() {
		open = append(open, one.ID)
	}
	slices.SortFunc(open, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	kept, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range kept {
		text, err := os.ReadFile(filepath.Join(folder, one.Name()))
		if err != nil {
			t.Fatal(err)
		}
		lines := pytext.SplitLines(string(text))
		files.Set(one.Name(), []any{lines[len(lines)-1], fmt.Sprintf("%x", sha256.Sum256(text))})
	}
	return pyjson.Obj("figures", m.figures(), "selling", selling, "written", files, "open", open)
}

type played struct {
	In   string
	Want string
}

func TestPositionsAreWatchedAndSoldAsPythonDoesIt(t *testing.T) {
	reference.Each(t, "plays", func(c played) (differs error) {
		play, want := brokertest.Object(t, c.In), brokertest.Object(t, c.Want)
		folder := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			begins, err := time.Parse("2006-01-02T15:04:05", play.Text("begins"))
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Until(begins))
			f := newFloor(t, play, want)
			differs = f.Differs(atWork(t, f, folder), want)
		})
		return differs
	})
}
