package broker

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// selling makes the sales of a stage that holds one position, whose order is answered by placed.
func selling(t *testing.T, placed string) (*stage, *Sales) {
	t.Helper()
	const position = `{"PositionId": "5001", "PositionBase": {"Amount": 3, "Uic": 90, "AssetType": "WarrantKnockOut", "CanBeClosed": true}}`
	answer := func(body string) []any { return []any{pyjson.Obj("after", 0.01, "status", 200, "body", body)} }
	s := brokertest.New(t, pyjson.Obj("best", 1.0, "today", 2.0, "managed", []any{pyjson.Obj("position_id", "5001", "action", "long")}, "saxo", pyjson.Obj(
		"positions", answer(`{"Data": [`+position+`]}`),
		"closed", answer(`{"Data": [{"ClosedPosition": {"OpeningPositionId": "5001", "OpenPrice": 5.0, "ClosingPrice": 5.5, "Amount": 3}}]}`),
		"place", []any{object(t, placed)},
	)))
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	b, err := New(c, saxo.Account{Key: "KEY-A"}, s, NewRecords(s, "trader", log), log)
	if err != nil {
		t.Fatal(err)
	}
	return s, &Sales{Broker: b, Tables: s, Zone: time.UTC, Log: log, Say: s.Say}
}

const taken = `{"after": 0.2, "status": 200, "body": "{\"OrderId\": \"7100\"}"}`

func TestAPositionIsSoldOnceWhoeverDecidesIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		var sold atomic.Int32
		var all sync.WaitGroup
		for n := range 20 {
			all.Go(func() {
				time.Sleep(time.Duration(n*15) * time.Millisecond) // before, during and after the first sale's answer
				closed, err := sales.Close(t.Context(), Which{}, true)
				if err != nil {
					t.Error(err)
					return
				}
				sold.Add(int32(len(closed.Sold)))
			})
		}
		all.Wait()
		sales.Wait(time.Minute)
		sales.Broker.records.Wait()
		if asked := s.Told("asked"); sold.Load() != 1 || len(slices.DeleteFunc(asked, func(one string) bool { return !strings.Contains(one, `"place"`) })) != 1 {
			t.Errorf("it was sold %d times: %v", sold.Load(), s.Told("asked"))
		}
		if sales.UnderWay("5001") {
			t.Error("the position is not given back once its end is written down")
		}
	})
}

// Python loses such a sale: what it raises there stops the closing whole, and nobody takes the position over.
func TestASaleThatFailedIsHandedOverThoughItCannotBeSaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, sales := selling(t, `{"after": 0.2, "status": 400, "reason": "Bad Request", "body": ""}`)
		sales.Say = func(context.Context, string) error { return errors.New("no queue") }
		closed, err := sales.Close(t.Context(), Which{}, true)
		if err != nil || closed.Failed != 1 || len(closed.Unsold) != 1 || closed.Unsold[0].PositionID != "5001" {
			t.Errorf("it gives %+v, %v", closed, err)
		}
		if sales.UnderWay("5001") {
			t.Error("a sale that failed keeps the position, and nobody can sell it any more")
		}
		sales.Broker.records.Wait()
	})
}

func TestNothingButTheOrderMakesASaleFail(t *testing.T) {
	for name, wrong := range map[string]func() error{
		"rows that cannot be written": func() error { return errors.New("no table") },
		"a fault in writing them":     func() error { panic("no such column") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, sales := selling(t, taken)
				sales.Broker.records.rows = broken{s, wrong}
				sales.Tables = brokenTables{s, wrong}
				sales.Say = func(context.Context, string) error { return wrong() }
				closed, err := sales.Close(t.Context(), Which{}, false)
				if err != nil || len(closed.Sold) != 1 || closed.Failed != 0 || len(closed.Unsold) != 0 {
					t.Errorf("it gives %+v, %v", closed, err)
				}
				if sales.UnderWay("5001") {
					t.Error("the position is kept, and nobody can sell it any more")
				}
				sales.Broker.records.Wait()
			})
		})
	}
}

// A fault on the way to an order is a sale that failed, whose position is given back; it is tried again, by the monitor.
func TestAFaultBeforeTheOrderGivesThePositionBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		sales.Broker.saxo = faulty{s}
		closed, err := sales.Close(t.Context(), Which{}, true)
		if err != nil || closed.Failed != 1 || len(closed.Unsold) != 1 || closed.Unsold[0].Why != "RuntimeError: no such field" {
			t.Errorf("it gives %+v, %v", closed, err)
		}
		if sales.UnderWay("5001") {
			t.Error("the position is kept, and nobody can sell it any more")
		}
		sales.Broker.records.Wait()
	})
}

type faulty struct{ *stage }

func (faulty) Place(context.Context, string, *pyjson.Object) (*pyjson.Object, error) {
	panic("no such field")
}

type broken struct {
	*stage
	wrong func() error
}

func (b broken) RecordOrder(context.Context, postgres.Order) error              { return b.wrong() }
func (b broken) RecordExecution(context.Context, postgres.OrderExecution) error { return b.wrong() }
func (b broken) RecordRequest(context.Context, postgres.OrderRequest) error     { return b.wrong() }

type brokenTables struct {
	*stage
	wrong func() error
}

func (b brokenTables) RecordClosure(context.Context, string, postgres.Closure) error {
	return b.wrong()
}

func TestARowHoldsWhatWasKnownWhenItWasKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		trace := NewTrace(ToClose, "5001")
		trace.Sent()
		trace.Accepted("7100")
		sales.Broker.records.Keep(trace, nil)
		trace.Looked()
		trace.Confirmed("")
		sales.Broker.records.Keep(trace, nil)
		sales.Broker.records.Wait()
		first, last := 0, 0
		for _, one := range s.Told("execution") {
			if strings.Contains(one, `"lookups": 0, "outcome": null`) {
				first++
			}
			if strings.Contains(one, `"lookups": 1, "outcome": "confirmed"`) {
				last++
			}
		}
		if first != 1 || last != 1 {
			t.Errorf("the two rows are %v", s.Told("execution"))
		}
	})
}

func TestTheReportOfADayIsAskedEarlyOnceADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, sales := selling(t, taken)
		asked, enough := 0, 1.5
		sales.Enough, sales.Report = &enough, func(context.Context) error { asked++; return errors.New("no queue") }
		for range 3 {
			sales.Book(t.Context(), "5001", "Explicit Close (All)", NewTrace(ToClose, "5001"))
		}
		if asked != 1 {
			t.Errorf("it is asked %d times in a day", asked)
		}
		time.Sleep(24 * time.Hour)
		sales.Book(t.Context(), "5001", "Explicit Close (All)", NewTrace(ToClose, "5001"))
		if asked != 2 {
			t.Errorf("it is asked %d times in two days", asked)
		}
		sales.Broker.records.Wait()
	})
}
