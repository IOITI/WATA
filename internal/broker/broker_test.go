package broker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
)

// stage is a Saxo that answers what is written for it, tables made up, and all that a broker did with them.
type stage struct {
	t     *testing.T
	play  *pyjson.Object
	begun time.Time

	mu      sync.Mutex
	answers map[string][]*pyjson.Object
	managed []*pyjson.Object
	events  []event
	ids     map[string]bool // of the requests that left
}

type event struct {
	at   int64
	what string
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

func (s *stage) note(what ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event{time.Since(s.begun).Round(time.Millisecond).Milliseconds(), written(what)})
}

func (s *stage) moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.Sub(s.begun).Round(time.Millisecond).Milliseconds()
}

func (s *stage) failing(name string) error {
	if slices.Contains(s.play.List("fails"), any(name)) {
		return errors.New("no " + name)
	}
	return nil
}

// Saxo

func (s *stage) answer(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	s.note("asked", kind, asked)
	s.mu.Lock()
	some := s.answers[kind]
	answer := some[0]
	switch {
	case kind != "place" && kind != "cancel": // what Saxo shows at that moment, however many ask
		answer = some[min(len(some)-1, int(time.Since(s.begun).Round(time.Millisecond)/(700*time.Millisecond)))]
	case len(some) > 1: // one after the other
		s.answers[kind] = some[1:]
	}
	s.mu.Unlock()
	saxo.InLine(ctx)
	after, _ := pyjson.Real(answer.Get("after"))
	if err := pause(ctx, time.Duration(math.Round(after*1000))*time.Millisecond); err != nil {
		return nil, err
	}
	if silent := answer.Text("silent"); silent != "" {
		return nil, saxo.Unread(path, &ask.Unanswered{Kind: silent, Words: answer.Text("words")})
	}
	if status, _ := pyjson.Whole(answer.Get("status")); status >= 400 {
		return nil, saxo.Refused(int(status), answer.Text("reason"), answer.Text("body"))
	}
	if answer.Text("body") == "" {
		return nil, nil
	}
	return object(s.t, answer.Text("body")), nil
}

func (s *stage) Place(ctx context.Context, requestID string, order *pyjson.Object) (*pyjson.Object, error) {
	s.leaves(requestID)
	return s.answer(ctx, "place", "openapi/trade/v2/orders", written(order))
}

func (s *stage) Cancel(ctx context.Context, requestID string, account saxo.Account, orderIDs string) (*pyjson.Object, error) {
	s.leaves(requestID)
	if account.Key != "KEY-A" {
		s.t.Errorf("a cancellation is asked for the account %q", account.Key)
	}
	return s.answer(ctx, "cancel", "openapi/trade/v2/orders/"+orderIDs, orderIDs)
}

func (s *stage) leaves(requestID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids[requestID] {
		s.t.Errorf("the id %s was used already", requestID)
	}
	s.ids[requestID] = true
}

func (s *stage) Positions(ctx context.Context, _ saxo.Account) ([]saxo.Position, error) {
	answer, err := s.answer(ctx, "positions", "openapi/port/v1/positions/me", "null")
	return each(answer, saxo.PositionOf), err
}

func (s *stage) ClosedPositions(ctx context.Context, _ saxo.Account, top, _ int) ([]saxo.ClosedPosition, error) {
	answer, err := s.answer(ctx, "closed", "openapi/port/v1/closedpositions/me", strconv.Itoa(top))
	return each(answer, saxo.ClosedPositionOf), err
}

func (s *stage) OpenOrders(ctx context.Context, _ saxo.Account) ([]saxo.OpenOrder, error) {
	answer, err := s.answer(ctx, "orders", "openapi/port/v1/orders/me/", "null")
	return each(answer, saxo.OpenOrderOf), err
}

func (s *stage) Balance(ctx context.Context, _ saxo.Account) (saxo.Balance, error) {
	answer, err := s.answer(ctx, "balance", "openapi/port/v1/balances", "null")
	return saxo.BalanceOf(answer), err
}

func each[T any](answer *pyjson.Object, read func(*pyjson.Object) T) []T {
	var all []T
	for _, row := range answer.Objects("Data") {
		all = append(all, read(row))
	}
	return all
}

// The tables

func (s *stage) OpenPositions(context.Context) ([]postgres.OpenPosition, error) {
	if err := s.failing("rows"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []postgres.OpenPosition
	for _, one := range s.managed {
		all = append(all, postgres.OpenPosition{ID: one.Text("position_id"), Direction: one.Text("action")})
	}
	return all, nil
}

func (s *stage) RecordClosure(_ context.Context, id string, c postgres.Closure) error {
	if err := s.failing("closure"); err != nil {
		return err
	}
	figures := make([]any, 4)
	for i, one := range []*float64{c.Price, c.Total, c.Profit, c.Percent} {
		if one != nil {
			figures[i] = *one
		}
	}
	at := any(nil)
	if !c.At.IsZero() {
		at = pytime.ISO(c.At)
	}
	s.note("closure", id, written(figures), c.Reason, at)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.managed = slices.DeleteFunc(s.managed, func(one *pyjson.Object) bool { return one.Text("position_id") == id })
	return nil
}

func (s *stage) RecordLoss(_ context.Context, at time.Time) error {
	if err := s.failing("loss"); err != nil {
		return err
	}
	s.note("loss", s.moment(at))
	return nil
}

func (s *stage) BestOf(context.Context, string) (float64, error) {
	best, _ := pyjson.Real(s.play.Get("best"))
	return best, s.failing("best")
}

func (s *stage) PercentToday(context.Context) (float64, error) {
	today, _ := pyjson.Real(s.play.Get("today"))
	return today, nil
}

// The records

func (s *stage) RecordOrder(_ context.Context, o postgres.Order) error {
	s.note("order", written(pyjson.Obj(
		"action", none(o.Direction), "buy_sell", o.Side, "order_id", o.ID, "order_amount", pyjson.OrNull(o.Amount), "order_type", o.Type,
		"order_kind", o.Kind, "order_submit_time", s.moment(o.SentAt), "related_order_id", []any{}, "position_id", none(o.PositionID),
		"instrument_name", pyjson.OrNull(o.Instrument.Name), "instrument_symbol", pyjson.OrNull(o.Instrument.Symbol),
		"instrument_uic", pyjson.OrNull(o.Instrument.UIC), "instrument_price", number(o.Price),
		"instrument_currency", pyjson.OrNull(o.Instrument.Currency), "order_cost", number(o.Cost))))
	return nil
}

func (s *stage) RecordExecution(_ context.Context, e postgres.OrderExecution) error {
	s.note("execution", written(pyjson.Obj(
		"order_id", e.OrderID, "purpose", e.Purpose, "position_id", none(e.PositionID), "sent_at", s.moment(e.SentAt),
		"accepted_at", s.moment(e.AcceptedAt), "confirmed_at", s.moment(e.ConfirmedAt), "gave_up_at", s.moment(e.GaveUpAt), "lookups", e.Lookups,
		"outcome", none(e.Outcome), "cancel_accepted", pyjson.OrNull(e.CancelAccepted), "detail", none(e.Detail), "recorded_by", e.RecordedBy)))
	return nil
}

func (s *stage) RecordRequest(_ context.Context, r postgres.OrderRequest) error {
	s.mu.Lock()
	if !s.ids[r.ID] {
		s.t.Errorf("a request is written down under %s, which none left with", r.ID)
	}
	s.mu.Unlock()
	message := none(r.ErrorMessage)
	s.note("request", written(pyjson.Obj(
		"requested_at", s.moment(r.RequestedAt), "answered_at", s.moment(r.AnsweredAt), "recorded_by", r.RecordedBy, "operation", r.Operation,
		"purpose", none(r.Purpose), "position_id", none(r.PositionID), "signal_uuid", none(r.SignalUUID), "action", none(r.Direction),
		"reason", none(r.Reason), "instrument_uic", pyjson.OrNull(r.Instrument.UIC), "asset_type", none(r.AssetType),
		"instrument_name", pyjson.OrNull(r.Instrument.Name), "instrument_symbol", pyjson.OrNull(r.Instrument.Symbol),
		"instrument_currency", pyjson.OrNull(r.Instrument.Currency), "buy_sell", none(r.Side), "amount", number(r.Amount), "order_type", none(r.OrderType),
		"price_seen", number(r.PriceSeen), "outcome", r.Outcome, "order_id", none(r.OrderID), "http_status", pyjson.OrNull(r.HTTPStatus),
		"error_code", pyjson.OrNull(r.ErrorCode), "error_message", message, "request_body", pyjson.OrNull(r.Body), "response_body", pyjson.OrNull(r.Answer))))
	return nil
}

func none(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func number(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

// Handle keeps the lines the services write.
func (s *stage) Handle(_ context.Context, r slog.Record) error { panic("each logger has its own") }

type lines struct {
	*stage
	name string
}

func (l lines) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelInfo }
func (l lines) WithGroup(string) slog.Handler                    { return l }
func (l lines) WithAttrs(attributes []slog.Attr) slog.Handler {
	for _, one := range attributes {
		l.name = one.Value.String()
	}
	return l
}

func (l lines) Handle(_ context.Context, r slog.Record) error {
	level := map[slog.Level]string{slog.LevelInfo: "INFO", slog.LevelWarn: "WARNING", slog.LevelError: "ERROR", logging.LevelCritical: "CRITICAL"}[r.Level]
	l.note("log", l.name, level, r.Message)
	return nil
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := value.(*pyjson.Object)
	return read
}

// acted plays a play out, and gives what it answered and all that it did, in the order of their moments.
func acted(t *testing.T, play *pyjson.Object) (results any, events []event) {
	s := &stage{t: t, play: play, begun: time.Now(), answers: map[string][]*pyjson.Object{}, managed: play.Objects("managed"), ids: map[string]bool{}}
	for kind := range play.In("saxo").All() {
		s.answers[kind] = play.In("saxo").Objects(kind)
	}
	log := slog.New(lines{s, "root"})
	configured, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	configured.Lay("trade.config.general.retry_config", play.In("config").Get("trade.config.general.retry_config"))
	records := NewRecords(s, "trader", log)
	b, err := New(configured, saxo.Account{Key: "KEY-A", ClientKey: "KEY-C"}, s, records, log)
	if err != nil {
		return err.Error(), nil
	}
	cooldown, _ := pyjson.Kept(play.Get("cooldown"))
	sales := &Sales{Broker: b, Tables: s, Cooldown: cooldown, Zone: time.UTC, Log: log, Say: func(_ context.Context, text string) error {
		if err := s.failing("queue"); err != nil {
			return err
		}
		s.note("said", text)
		return nil
	}}
	if enough, is := pyjson.Real(play.Get("enough")); is {
		sales.Enough = &enough
	}
	if play.Get("reports") == true {
		sales.Report = func(context.Context) error {
			s.note("report")
			return s.failing("report")
		}
	}
	var all []any
	for _, step := range play.Objects("steps") {
		all = append(all, one(t.Context(), step, b, sales, records))
		then, _ := pyjson.Real(step.Get("then"))
		time.Sleep(time.Duration(math.Round(then*1000)) * time.Millisecond)
	}
	sales.Wait(time.Minute)
	records.Wait()
	all = append(all, sorted(sales.underWay))
	if worth := b.LastWorth(); worth.At.IsZero() {
		all = append(all, nil)
	} else {
		all = append(all, worth.Value)
	}
	slices.SortFunc(s.events, func(a, b event) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.what, b.what)) })
	return all, s.events
}

func texts(list []any) []string {
	all := make([]string, len(list))
	for i, one := range list {
		all[i], _ = one.(string)
	}
	return all
}

func one(ctx context.Context, step *pyjson.Object, b *Broker, sales *Sales, records *Records) any {
	failure := func(err error) any { return pyjson.Obj("error", Words(err), "funds", saxo.RefusedForFunds(err)) }
	given := step.In("why")
	text := func(name string) *string {
		if held, is := given.Get(name).(string); is {
			return &held
		}
		return nil
	}
	why := Why{
		Purpose: Purpose(given.Text("purpose")), PositionID: given.Text("position_id"), SignalUUID: given.Text("signal_uuid"),
		Direction: given.Text("action"), Reason: given.Text("reason"),
		Instrument: saxo.Instrument{Name: text("instrument_name"), Symbol: text("instrument_symbol"), Currency: text("instrument_currency")},
	}
	if seen, is := pyjson.Real(given.Get("price_seen")); is {
		why.PriceSeen = &seen
	}
	amount, _ := pyjson.Kept(step.Get("amount"))
	uic, _ := pyjson.Whole(step.Get("uic"))
	switch step.Text("do") {
	case "order":
		id, err := b.Order(ctx, saxo.Market{Side: saxo.Side(step.Text("side")), Amount: amount, UIC: int(uic), AssetType: step.Text("type")}, why)
		if err != nil {
			return failure(err)
		}
		return id
	case "protect":
		price, _ := pyjson.Real(step.Get("price"))
		id, err := b.Protect(ctx, saxo.Stop{
			PositionID: step.Text("position"), Amount: amount, UIC: int(uic), AssetType: step.Text("type"), Type: step.Text("order_type"), Price: price,
		}, why)
		if err != nil {
			return failure(err)
		}
		return id
	case "cancel":
		if err := b.Cancel(ctx, step.Text("ids"), why); err != nil {
			return Words(err)
		}
		return true
	case "find":
		trace := NewTrace(ToOpen, "")
		trace.Sent()
		trace.Accepted(step.Text("id"))
		defer records.Keep(trace, nil)
		position, err := b.Find(ctx, trace)
		if err != nil {
			return failure(err)
		}
		return position.ID
	case "close":
		closed, err := sales.Close(ctx, Which{step.Text("direction"), step.Text("but")}, step.Get("later") == true)
		if err != nil {
			return failure(err)
		}
		unsold := []any{}
		slices.SortFunc(closed.Unsold, func(a, b Unsold) int { return cmp.Compare(a.PositionID, b.PositionID) })
		for _, one := range closed.Unsold {
			unsold = append(unsold, []any{one.PositionID, none(one.Direction), one.Reason, one.Why})
		}
		return []any{listOf(closed.Sold), closed.Failed, unsold, listOf(closed.NotListed)}
	case "wait":
		return b.WaitClosed(ctx, texts(step.List("ids")))
	case "power":
		return figure(b.SpendingPower(ctx))(failure)
	}
	return figure(b.Value(ctx))(failure)
}

func figure(value float64, err error) func(func(error) any) any {
	return func(failure func(error) any) any {
		if err != nil {
			return failure(err)
		}
		return value
	}
}

func listOf(ids []string) []any {
	all := []any{}
	for _, id := range ids {
		all = append(all, id)
	}
	return all
}

type played struct {
	In   string
	Want string
}

func TestOrdersAndSalesAreMadeAsPythonMakesThem(t *testing.T) {
	reference.Each(t, "plays", func(c played) (differs error) {
		play, want := object(t, c.In), object(t, c.Want)
		synctest.Test(t, func(t *testing.T) {
			results, events := acted(t, play)
			for i, one := range want.List("events") {
				all := one.([]any)
				at, _ := pyjson.Whole(all[0])
				expected := event{at, written(all[1:])}
				switch {
				case i >= len(events):
					differs = fmt.Errorf("event %d: Go says nothing, Python %v", i, expected)
				case events[i] != expected:
					differs = fmt.Errorf("event %d: Go says %v, Python %v", i, events[i], expected)
				default:
					continue
				}
				return
			}
			if extra := len(want.List("events")); len(events) > extra {
				differs = fmt.Errorf("event %d: Go says %v, Python nothing", extra, events[extra])
			} else if got, answered := written(results), written(want.Get("results")); got != answered {
				differs = fmt.Errorf("its results: Go says %s, Python %s", got, answered)
			}
		})
		return differs
	})
}
