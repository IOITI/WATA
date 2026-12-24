// Package brokertest is the stage that the trader's and the position monitor's plays are given on: a Saxo that answers what is
// written for it and tables that are made up, with all that is asked of them, written down, said and logged, each at its
// moment. conformance/reference/broker.py is the same in Python.
package brokertest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

// Stage is a Saxo that answers what is written for it, tables made up, and all that is done with them.
type Stage struct {
	Play  *pyjson.Object
	Begun time.Time
	// Answer is what Saxo answers to a question of a kind (place, cancel, positions...), once it took its time: what the play
	// has written for that kind, unless a test puts another in its place.
	Answer func(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error)

	t       *testing.T
	mu      sync.Mutex
	events  []Event
	answers map[string][]*pyjson.Object
	managed []*pyjson.Object
	ids     map[string]bool // of the requests that left
}

// Event is something that was done, so many milliseconds after the beginning.
type Event struct {
	At   int64
	What string
}

// New sets the stage of a play, which begins now.
func New(t *testing.T, play *pyjson.Object) *Stage {
	s := &Stage{t: t, Play: play, Begun: time.Now(), answers: map[string][]*pyjson.Object{}, managed: play.Objects("managed"), ids: map[string]bool{}}
	for kind := range play.In("saxo").All() {
		s.answers[kind] = play.In("saxo").Objects(kind)
	}
	s.Answer = s.written
	return s
}

// Log is that of a service, whose lines are among the events.
func (s *Stage) Log() *slog.Logger { return slog.New(lines{s, "root"}) }

// Say is what a service says to the operator with, while there is a "queue".
func (s *Stage) Say(_ context.Context, text string) error {
	if err := s.Failing("queue"); err != nil {
		return err
	}
	s.Note("said", text)
	return nil
}

// Told are the events of a kind until now.
func (s *Stage) Told(kind string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []string
	for _, one := range s.events {
		if strings.HasPrefix(one.What, `["`+kind+`"`) {
			all = append(all, one.What)
		}
	}
	return all
}

// Differs says where a play that was given, and what it answered (results), is not as Python gave it, nil when it is.
func (s *Stage) Differs(results any, want *pyjson.Object) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	slices.SortFunc(s.events, func(a, b Event) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.What, b.What)) })
	wanted := want.List("events")
	for i, one := range wanted {
		all, _ := one.([]any)
		at, _ := pyjson.Whole(all[0])
		switch expected := (Event{at, Written(all[1:])}); {
		case i >= len(s.events):
			return fmt.Errorf("event %d: Go says nothing, Python %v", i, expected)
		case s.events[i] != expected:
			return fmt.Errorf("event %d: Go says %v, Python %v", i, s.events[i], expected)
		}
	}
	if len(s.events) > len(wanted) {
		return fmt.Errorf("event %d: Go says %v, Python nothing", len(wanted), s.events[len(wanted)])
	}
	if got, answered := Written(results), Written(want.Get("results")); got != answered {
		return fmt.Errorf("its results: Go says %s, Python %s", got, answered)
	}
	return nil
}

// Written is a value as both languages write it in an event.
func Written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

// Note keeps something that is done now.
func (s *Stage) Note(what ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, Event{time.Since(s.Begun).Round(time.Millisecond).Milliseconds(), Written(what)})
}

// Moment is a time as the events have it.
func (s *Stage) Moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.Sub(s.Begun).Round(time.Millisecond).Milliseconds()
}

// Failing is why something cannot be done in this play, nil when it can.
func (s *Stage) Failing(name string) error {
	if slices.Contains(s.Play.List("fails"), any(name)) {
		return errors.New("no " + name)
	}
	return nil
}

// Saxo

func (s *Stage) written(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	s.Note("asked", kind, asked)
	s.mu.Lock()
	some := s.answers[kind]
	answer := some[0]
	switch {
	case kind != "place" && kind != "cancel": // what Saxo shows at that moment, however many ask
		answer = some[min(len(some)-1, int(time.Since(s.Begun).Round(time.Millisecond)/(700*time.Millisecond)))]
	case len(some) > 1: // one after the other
		s.answers[kind] = some[1:]
	}
	s.mu.Unlock()
	return s.Given(ctx, path, answer)
}

// Given is an answer as Saxo's client gives it back, once it took its time: its body, or what went wrong.
func (s *Stage) Given(ctx context.Context, path string, answer *pyjson.Object) (*pyjson.Object, error) {
	saxo.InLine(ctx)
	after, _ := pyjson.Real(answer.Get("after"))
	select {
	case <-time.After(time.Duration(math.Round(after*1e6)) * time.Microsecond):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if silent := answer.Text("silent"); silent != "" {
		return nil, saxo.Unread(path, &ask.Unanswered{Kind: silent, Words: answer.Text("words")})
	}
	if status, _ := pyjson.Whole(answer.Get("status")); status >= 400 {
		return nil, saxo.Refused(int(status), answer.Text("reason"), answer.Text("body"))
	}
	if body, is := answer.Get("body").(*pyjson.Object); is {
		return Object(s.t, Written(body)), nil
	}
	if answer.Text("body") == "" {
		return nil, nil
	}
	return Object(s.t, answer.Text("body")), nil
}

func (s *Stage) Place(ctx context.Context, requestID string, order *pyjson.Object) (*pyjson.Object, error) {
	s.leaves(requestID)
	return s.Answer(ctx, "place", "openapi/trade/v2/orders", order)
}

func (s *Stage) Cancel(ctx context.Context, requestID string, account saxo.Account, orderIDs string) (*pyjson.Object, error) {
	s.leaves(requestID)
	if account.Key != "KEY-A" {
		s.t.Errorf("a cancellation is asked for the account %q", account.Key)
	}
	return s.Answer(ctx, "cancel", "openapi/trade/v2/orders/"+orderIDs, orderIDs)
}

func (s *Stage) leaves(requestID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids[requestID] {
		s.t.Errorf("the id %s was used already", requestID)
	}
	s.ids[requestID] = true
}

func (s *Stage) Positions(ctx context.Context, _ saxo.Account) ([]saxo.Position, error) {
	answer, err := s.Answer(ctx, "positions", "openapi/port/v1/positions/me", nil)
	return each(answer, saxo.PositionOf), err
}

func (s *Stage) ClosedPositions(ctx context.Context, _ saxo.Account, top, _ int) ([]saxo.ClosedPosition, error) {
	answer, err := s.Answer(ctx, "closed", "openapi/port/v1/closedpositions/me", top)
	return each(answer, saxo.ClosedPositionOf), err
}

func (s *Stage) OpenOrders(ctx context.Context, _ saxo.Account) ([]saxo.OpenOrder, error) {
	answer, err := s.Answer(ctx, "orders", "openapi/port/v1/orders/me/", nil)
	return each(answer, saxo.OpenOrderOf), err
}

func (s *Stage) Balance(ctx context.Context, _ saxo.Account) (saxo.Balance, error) {
	answer, err := s.Answer(ctx, "balance", "openapi/port/v1/balances", nil)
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

// Hold adds a position to those WATA manages.
func (s *Stage) Hold(id, direction string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.managed = append(s.managed, pyjson.Obj("position_id", id, "action", none(direction)))
}

func (s *Stage) OpenPositions(context.Context) ([]postgres.OpenPosition, error) {
	if err := s.Failing("rows"); err != nil {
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

func (s *Stage) RecordClosure(_ context.Context, id string, c postgres.Closure) error {
	if err := s.Failing("closure"); err != nil {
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
	s.Note("closure", id, figures, c.Reason, at)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.managed = slices.DeleteFunc(s.managed, func(one *pyjson.Object) bool { return one.Text("position_id") == id })
	return nil
}

func (s *Stage) RecordLoss(_ context.Context, at time.Time) error {
	if err := s.Failing("loss"); err != nil {
		return err
	}
	s.Note("loss", s.Moment(at))
	return nil
}

func (s *Stage) BestOf(context.Context, string) (float64, error) {
	best, _ := pyjson.Real(s.Play.Get("best"))
	return best, s.Failing("best")
}

func (s *Stage) PercentToday(context.Context) (float64, error) {
	today, _ := pyjson.Real(s.Play.Get("today"))
	return today, nil
}

// The records

func (s *Stage) RecordOrder(_ context.Context, o postgres.Order) error {
	s.Note("order", pyjson.Obj(
		"action", none(o.Direction), "buy_sell", o.Side, "order_id", o.ID, "order_amount", pyjson.OrNull(o.Amount), "order_type", o.Type,
		"order_kind", o.Kind, "order_submit_time", s.Moment(o.SentAt), "related_order_id", []any{}, "position_id", none(o.PositionID),
		"instrument_name", pyjson.OrNull(o.Instrument.Name), "instrument_symbol", pyjson.OrNull(o.Instrument.Symbol),
		"instrument_uic", pyjson.OrNull(o.Instrument.UIC), "instrument_price", pyjson.OrNull(o.Price),
		"instrument_currency", pyjson.OrNull(o.Instrument.Currency), "order_cost", pyjson.OrNull(o.Cost)))
	return nil
}

func (s *Stage) RecordExecution(_ context.Context, e postgres.OrderExecution) error {
	s.Note("execution", pyjson.Obj(
		"order_id", e.OrderID, "purpose", e.Purpose, "position_id", none(e.PositionID), "sent_at", s.Moment(e.SentAt),
		"accepted_at", s.Moment(e.AcceptedAt), "confirmed_at", s.Moment(e.ConfirmedAt), "gave_up_at", s.Moment(e.GaveUpAt), "lookups", e.Lookups,
		"outcome", none(e.Outcome), "cancel_accepted", pyjson.OrNull(e.CancelAccepted), "detail", none(e.Detail), "recorded_by", e.RecordedBy))
	return nil
}

func (s *Stage) RecordRequest(_ context.Context, r postgres.OrderRequest) error {
	if r.AnsweredAt.IsZero() { // a purchase as it leaves, which Python does not write: Saxo may not have it yet
		return nil
	}
	s.mu.Lock()
	if !s.ids[r.ID] {
		s.t.Errorf("a request is written down under %s, which none left with", r.ID)
	}
	s.mu.Unlock()
	message := none(r.ErrorMessage)
	s.Note("request", pyjson.Obj(
		"requested_at", s.Moment(r.RequestedAt), "answered_at", s.Moment(r.AnsweredAt), "recorded_by", r.RecordedBy, "operation", r.Operation,
		"purpose", none(r.Purpose), "position_id", none(r.PositionID), "signal_uuid", none(r.SignalUUID), "action", none(r.Direction),
		"reason", none(r.Reason), "instrument_uic", pyjson.OrNull(r.Instrument.UIC), "asset_type", none(r.AssetType),
		"instrument_name", pyjson.OrNull(r.Instrument.Name), "instrument_symbol", pyjson.OrNull(r.Instrument.Symbol),
		"instrument_currency", pyjson.OrNull(r.Instrument.Currency), "buy_sell", none(r.Side), "amount", pyjson.OrNull(r.Amount), "order_type", none(r.OrderType),
		"price_seen", pyjson.OrNull(r.PriceSeen), "outcome", r.Outcome, "order_id", none(r.OrderID), "http_status", pyjson.OrNull(r.HTTPStatus),
		"error_code", pyjson.OrNull(r.ErrorCode), "error_message", message, "request_body", pyjson.OrNull(r.Body), "response_body", pyjson.OrNull(r.Answer)))
	return nil
}

func none(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// lines keeps those the services write.
type lines struct {
	stage *Stage
	name  string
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
	l.stage.Note("log", l.name, level, r.Message)
	return nil
}

// Object reads a JSON object.
func Object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := value.(*pyjson.Object)
	return read
}

// Configured is the tests' configuration with a play's own rules and settings, which keeps its files in a folder.
func Configured(t *testing.T, play *pyjson.Object, folder string) *config.Config {
	t.Helper()
	text, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	data := Object(t, string(text))
	list := data.In("trade").List("rules")
	for name, own := range play.In("rules").All() {
		rule := &pyjson.Object{}
		if i := slices.IndexFunc(list, func(one any) bool { return one.(*pyjson.Object).Get("rule_type") == name }); i >= 0 {
			rule = list[i].(*pyjson.Object).In("rule_config")
		} else {
			list = append(list, pyjson.Obj("rule_type", name, "rule_name", name, "rule_config", rule))
		}
		for key, value := range own.(*pyjson.Object).All() {
			rule.Set(key, value)
		}
	}
	data.In("trade").Set("rules", list)
	data.In("logging").In("persistant").Set("log_path", folder)
	c, err := config.New(data)
	if err != nil {
		t.Fatal(err)
	}
	for path, value := range play.In("set").All() {
		c.Lay(path, value)
	}
	return c
}
