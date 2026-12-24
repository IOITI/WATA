package broker

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

// written are the rows as they were asked to be written.
type written struct {
	mu         sync.Mutex
	orders     []postgres.Order
	executions []postgres.OrderExecution
	requests   []postgres.OrderRequest
}

func (w *written) RecordOrder(_ context.Context, o postgres.Order) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.orders = append(w.orders, o)
	return nil
}
func (w *written) RecordExecution(_ context.Context, e postgres.OrderExecution) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.executions = append(w.executions, e)
	return nil
}
func (w *written) RecordRequest(_ context.Context, r postgres.OrderRequest) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, r)
	return nil
}

// An order Saxo never took is no order; of one it took, the first ending marked is the one kept.
func TestTheFirstEndingOfAnOrderIsTheOneKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := &written{}
		records := NewRecords(rows, "trader", slog.New(slog.DiscardHandler))
		never := NewTrace(ToOpen, "")
		never.Sent()
		never.Failed("refused", nil)
		records.Keep(never, &postgres.Order{ID: "never"})

		seen := NewTrace(ToClose, "p1")
		seen.Sent()
		seen.Accepted("7100")
		seen.Confirmed("")
		seen.GaveUp("too late", new(bool))
		seen.Failed("too late", nil)
		records.Keep(seen, nil)

		lost := NewTrace(ToOpen, "")
		lost.Sent()
		lost.Accepted("7101")
		lost.Failed(strings.Repeat("é", longestDetail+1), nil)
		lost.Confirmed("p9")
		records.Keep(lost, nil)
		records.Wait()

		if len(rows.orders) != 0 || len(rows.executions) != 2 {
			t.Fatalf("written: %v %+v", rows.orders, rows.executions)
		}
		for _, row := range rows.executions {
			switch row.OrderID {
			case "7100":
				if row.Outcome != confirmed || row.PositionID != "p1" || row.Detail != "" || !row.GaveUpAt.IsZero() || row.CancelAccepted != nil {
					t.Errorf("seen, then given up: %+v", row)
				}
			case "7101":
				if row.Outcome != failed || row.PositionID != "" || !row.ConfirmedAt.IsZero() || row.Detail != strings.Repeat("é", longestDetail) {
					t.Errorf("failed, then seen: %s %q", row.Outcome, row.PositionID)
				}
			}
		}
	})
}

// What is kept of a request holds no key of the account at any depth, no more of a text than a row takes, and says when a
// stop cut it before Saxo answered.
func TestWhatIsKeptOfARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := &written{}
		records := NewRecords(rows, "trader", slog.New(slog.DiscardHandler))
		long := strings.Repeat("x", longestDetail+10)
		order := pyjson.Obj("AccountKey", "made-up-account", "ClientKey", "made-up-client", "Uic", 7)
		body := pyjson.Obj("AccountKey", "made-up-account", "ClientKey", "made-up-client",
			"Orders", []any{order}, "Note", "n")
		records.about(place, body, order, Why{}).failed(context.Canceled, nil)
		records.about(place, pyjson.Obj("Note", long), order, Why{}).failed(errors.New(long), nil)
		records.Wait()
		if len(rows.requests) != 2 {
			t.Fatal(rows.requests)
		}
		for _, row := range rows.requests {
			if strings.HasPrefix(*row.Body, `{"Note": "x`) {
				if len(*row.Body) != longestDetail || len(row.ErrorMessage) != longestDetail || row.Outcome != failed {
					t.Errorf("a long request keeps %d and %d characters", len(*row.Body), len(row.ErrorMessage))
				}
				continue
			}
			if *row.Body != `{"Orders": [{"Uic": 7}], "Note": "n"}` {
				t.Errorf("kept: %s", *row.Body)
			}
			if row.Outcome != noAnswer || row.ErrorMessage != "Stopped before Saxo answered: the service was stopping" {
				t.Errorf("a request a stop cut: %s, %q", row.Outcome, row.ErrorMessage)
			}
		}
	})
}
