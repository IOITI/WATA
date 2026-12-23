package message

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// read reads a value as WATA's JSON gives it: the kinds of its numbers kept. The answers write a float in hexadecimal,
// as a text.
func read(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return floats(value)
}

func floats(value any) any {
	switch v := value.(type) {
	case string:
		var x reference.Float
		if strings.Contains(v, "0x") && json.Unmarshal(fmt.Appendf(nil, "%q", v), &x) == nil {
			return float64(x)
		}
	case []any:
		for i, one := range v {
			v[i] = floats(one)
		}
	case *pyjson.Object:
		for key, one := range v.All() {
			v.Set(key, floats(one))
		}
	}
	return value
}

func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	t.Helper()
	found, _ := read(t, raw).(*pyjson.Object)
	return found
}

// lines keeps what is logged: LEVEL message.
type lines struct {
	slog.Handler
	said []string
}

func (l *lines) Enabled(context.Context, slog.Level) bool { return true }
func (l *lines) Handle(_ context.Context, r slog.Record) error {
	l.said = append(l.said, r.Level.String()+" "+r.Message)
	return nil
}

type step struct {
	Kind, Title, Text string
	Values            json.RawMessage
	Turbo             json.RawMessage
	Position, Order   json.RawMessage
	Name, Error       string
	Status            int
	Answer            json.RawMessage
	Code, Reason      string
	Sent              json.RawMessage
	Operation, Entity string
}

func (s step) add(t *testing.T, to *Trade) {
	failure := errors.New(s.Error)
	switch s.Kind {
	case "text":
		to.Section(s.Title, s.Text)
	case "values":
		to.Values(s.Title, object(t, s.Values))
	case "chosen":
		turbo := object(t, s.Turbo)
		text := func(key string) string { return turbo.Get(key).(string) }
		to.Chosen(Turbo{
			Description: text("description"), Symbol: text("symbol"), Currency: text("currency"), Ask: turbo.Get("latest_ask"),
			AskTime: text("ask_time"), CostBuy: turbo.Get("cost_buy"), CostSell: turbo.Get("cost_sell"),
		})
	case "opened":
		position, order := object(t, s.Position), object(t, s.Order)
		to.Opened(Position{
			Instrument: position.Get("instrument_name"), Currency: position.Get("instrument_currency"), OpenPrice: position.Get("position_open_price"),
			Amount: position.Get("position_amount"), Total: position.Get("position_total_open_price"), OpenedAt: position.Get("execution_time_open"),
			ID: position.Get("position_id"), Order: order.Get("order_id"), OrderCost: order.Get("order_cost"),
		})
	case "failed":
		to.Failed(s.Name, failure)
	case "refused":
		to.OrderRefused(failure, Refusal{Status: s.Status, Answer: read(t, s.Answer), Code: s.Code, Reason: s.Reason, Order: object(t, s.Sent)})
	case "lost":
		to.PositionNotFound(failure)
	case "unwritten":
		to.NotRecorded(failure, s.Operation, s.Entity)
	default:
		t.Fatal("no such step: " + s.Kind)
	}
}

func TestATradesMessageIsPythons(t *testing.T) {
	type question struct {
		Signal json.RawMessage
		Steps  []step
		Want   string
		Log    []string
	}
	reference.Each(t, "trades", func(c question) error {
		heard := &lines{}
		trade := NewTrade(object(t, c.Signal), slog.New(heard))
		for _, one := range c.Steps {
			one.add(t, trade)
		}
		if got := trade.String(); got != c.Want {
			return reference.Different(string(c.Signal), got, c.Want)
		}
		want := []string{}
		for _, line := range c.Log {
			want = append(want, strings.Replace(line, "WARNING root ", "WARN ", 1))
		}
		if !slices.Equal(heard.said, want) {
			return reference.Different(string(c.Signal)+": the log", heard.said, want)
		}
		return nil
	})
}

func TestASectionsMarginIsTakenAwayAsPythonDoes(t *testing.T) {
	type question struct{ Text, Want string }
	reference.Each(t, "sections", func(c question) error {
		trade := NewTrade(&pyjson.Object{}, slog.New(&lines{}))
		trade.sections = nil
		trade.Section("x", c.Text)
		if got := trade.sections[0]; got != c.Want {
			return reference.Different(fmt.Sprintf("%q", c.Text), fmt.Sprintf("%q", got), fmt.Sprintf("%q", c.Want))
		}
		return nil
	})
}

func TestATurbosNameIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Description string
		Want        *struct{ Name, Kind, BuySell, Price, From string }
	}
	reference.Each(t, "turbos", func(c question) error {
		got, is := ReadTurboName(c.Description)
		if is != (c.Want != nil) {
			return reference.Different(fmt.Sprintf("%q", c.Description), is, c.Want != nil)
		}
		if is && got != (TurboName{c.Want.Name, c.Want.Kind, c.Want.BuySell, c.Want.Price, c.Want.From}) {
			return reference.Different(fmt.Sprintf("%q", c.Description), got, *c.Want)
		}
		return nil
	})
}

// history is what a report is asked on.
type history struct {
	Day             string
	Trades          [][5]json.RawMessage // position, direction, closed, percent, profit
	Days            map[string]reference.Float
	Real, Best, Max map[string]reference.Float
	Balance         *reference.Float
	Milestones      json.RawMessage
	Fails           bool
}

func day(t *testing.T, text string) pytime.Date {
	t.Helper()
	found, err := pytime.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func numbers(t *testing.T, raw json.RawMessage) []pynum.Number {
	var found []pynum.Number
	all, _ := read(t, raw).([]any)
	for _, one := range all {
		number, is := pyjson.Kept(one)
		if !is {
			t.Fatalf("%v is no number", one)
		}
		found = append(found, number)
	}
	return found
}

func (h history) report(t *testing.T) (*Report, error) {
	t.Helper()
	asked := History{Milestones: numbers(t, h.Milestones)}
	for _, row := range h.Trades {
		var trade ClosedTrade
		var closed string
		var percent, profit reference.Float
		for i, into := range []any{&trade.Position, &trade.Direction, &closed, &percent, &profit} {
			if err := json.Unmarshal(row[i], into); err != nil {
				t.Fatal(err)
			}
		}
		at, _, err := pytime.Parse(closed)
		if err != nil {
			t.Fatal(err)
		}
		trade.Closed, trade.Percent, trade.Profit = at, float64(percent), float64(profit)
		asked.Trades = append(asked.Trades, trade)
	}
	for text, profit := range h.Days {
		asked.Days = append(asked.Days, DayProfit{day(t, text), float64(profit)})
	}
	byDay := func(of map[string]reference.Float) map[pytime.Date]float64 {
		found := map[pytime.Date]float64{}
		for text, value := range of {
			found[day(t, text)] = float64(value)
		}
		return found
	}
	asked.Real, asked.Best, asked.Max = byDay(h.Real), byDay(h.Best), byDay(h.Max)
	if h.Balance != nil {
		worth := float64(*h.Balance)
		asked.Balance = &worth
	}
	return NewReport(day(t, h.Day), asked)
}

// whether holds Go to failing where Python does: the words changed after Python 3.12, and TestAMilestoneNoCalendarHolds
// has those of today.
func whether(asked string, fails bool, err error) error {
	if fails != (err != nil) {
		return reference.Different(asked+": it fails", err, fails)
	}
	return nil
}

func TestTheDailyReportIsPythons(t *testing.T) {
	type question struct {
		history
		Want string
	}
	reference.Each(t, "reports", func(c question) error {
		report, err := c.report(t)
		if c.Fails || err != nil {
			return whether(c.Day, c.Fails, err)
		}
		if got := report.String(); got != c.Want {
			return reference.Different(c.Day, got, c.Want)
		}
		return nil
	})
}

func TestTheReportsFiguresArePythons(t *testing.T) {
	type question struct {
		history
		Want json.RawMessage
	}
	reference.Each(t, "report_objects", func(c question) error {
		report, err := c.report(t)
		if c.Fails || err != nil {
			return whether(c.Day, c.Fails, err)
		}
		pretty := pyjson.Style{Indent: 1}
		got, want := pyjson.MustMarshal(report.Object(), pretty), pyjson.MustMarshal(read(t, c.Want), pretty)
		if string(got) != string(want) {
			return reference.Different(c.Day, firstLine(string(got), string(want)), firstLine(string(want), string(got)))
		}
		return nil
	})
}

// firstLine is the first line of a text that another does not have, with the one before it.
func firstLine(of, other string) string {
	there := strings.Split(other, "\n")
	before := ""
	for i, line := range strings.Split(of, "\n") {
		if i >= len(there) || line != there[i] {
			return fmt.Sprintf("line %d: %s %s", i+1, before, line)
		}
		before = line
	}
	return "the same, as far as it goes"
}

func TestAMilestoneIsReachedWhenPythonSaysSo(t *testing.T) {
	type question struct {
		Balance    *reference.Float
		Average    reference.Float
		Milestones json.RawMessage
		Kind, Day  string
		Want       json.RawMessage
		Fails      bool
	}
	reference.Each(t, "milestones", func(c question) error {
		today, r := day(t, c.Day), &Report{}
		if c.Balance != nil {
			worth := float64(*c.Balance)
			r.balance = &worth
		}
		after, horizon := afterWeeks(today), weeksAhead
		if c.Kind == "month" {
			after, horizon = afterMonths(today), monthsAhead
		}
		asked := fmt.Sprintf("%v at %v %% a %s, for %s", c.Balance, float64(c.Average), c.Kind, c.Milestones)
		found, err := r.project(numbers(t, c.Milestones), float64(c.Average), horizon, after)
		if c.Fails || err != nil {
			return whether(asked, c.Fails, err)
		}
		got, want := pyjson.MustMarshal(projected(found), pyjson.Style{}), pyjson.MustMarshal(read(t, c.Want), pyjson.Style{})
		if string(got) != string(want) {
			return reference.Different(asked, string(got), string(want))
		}
		return nil
	})
}

func TestAMilestoneNoCalendarHolds(t *testing.T) {
	today, worth := pytime.NewDate(2026, time.December, 23), 100.0
	_, err := NewReport(today, History{
		Trades:  []ClosedTrade{{Position: "1", Direction: "long", Closed: today.At(15, 0, 0, time.UTC), Percent: 0.01, Profit: 0.01}},
		Balance: &worth,
	})
	if err == nil || err.Error() != "year must be in 1..9999, not 11043" {
		t.Errorf("a gain of 0.01 %% a month from 100 euros to five millions: %v", err)
	}
}

func TestTheAccountsKeysAreInNoMessage(t *testing.T) {
	order := pyjson.Obj("AccountKey", "secret-1", "Uic", 1, "Orders", []any{pyjson.Obj("ClientKey", "secret-2", "Amount", 3)})
	trade := NewTrade(&pyjson.Object{}, slog.New(&lines{}))
	trade.OrderRefused(errors.New("refused"), Refusal{Status: 400, Order: order})
	if said := trade.String(); strings.Contains(said, "secret") || strings.Contains(said, "Key") || !strings.Contains(said, `"Amount": 3`) {
		t.Errorf("the message of a refused order:\n%s", said)
	}
	if !order.Has("AccountKey") {
		t.Error("the order itself lost its account")
	}
}

func TestAReportWithoutATradeSaysSo(t *testing.T) {
	report, err := NewReport(pytime.NewDate(2026, time.December, 23), History{})
	if err != nil {
		t.Fatal(err)
	}
	said := report.String()
	for _, want := range []string{"Winning Streak: 0 Days (Last win: N/A)", "🟢 LONGS (0 trades | 0W - 0L)", "🟩 Avg Win: N/A | 🟥 Avg Loss: N/A"} {
		if !strings.Contains(said, want) {
			t.Errorf("it does not say %q:\n%s", want, said)
		}
	}
	for _, without := range []string{"MONTHS", "YEARS", "MILESTONES", "Balance"} {
		if strings.Contains(said, without) {
			t.Errorf("it says %q:\n%s", without, said)
		}
	}
}
