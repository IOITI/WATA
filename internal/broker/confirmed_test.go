package broker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/saxo"
)

var three = saxo.Market{Side: saxo.Buy, Amount: pynum.Whole(3), UIC: 90, AssetType: "WarrantKnockOut"}

// noting keeps the rows of the requests, in the order they are written.
type noting struct {
	*stage
	mu   sync.Mutex
	rows []postgres.OrderRequest
}

func (n *noting) RecordRequest(_ context.Context, r postgres.OrderRequest) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rows = append(n.rows, r)
	return nil
}

func placed(s *stage) (asked []string) {
	for _, one := range s.Told("asked") {
		if strings.Contains(one, `"place"`) {
			asked = append(asked, one)
		}
	}
	return asked
}

// Where WATA has several servers, the one that would take over knows of a purchase before Saxo does.
func TestAPurchaseLeavesOnceTheOtherServerKnowsOfIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		rows := &noting{stage: s}
		sales.Broker.records.rows = rows
		known := []postgres.OrderRequest{}
		sales.Broker.records.Confirm = func(_ context.Context, r postgres.OrderRequest) error {
			time.Sleep(3 * time.Second)
			if len(placed(s)) != 0 {
				t.Error("Saxo has the order while the other server does not know of it")
			}
			known = append(known, r)
			return nil
		}
		id, err := sales.Broker.Order(t.Context(), three, Why{Purpose: ToOpen, Direction: "long"})
		if id != "7100" || err != nil {
			t.Fatalf("%q, %v", id, err)
		}
		sales.Broker.records.Wait()
		if len(known) != 1 || known[0].Outcome != noAnswer || !known[0].AnsweredAt.IsZero() || known[0].Body == nil {
			t.Errorf("the other server knows %+v", known)
		}
		if len(rows.rows) != 1 || rows.rows[0].ID != known[0].ID || rows.rows[0].Outcome != accepted || rows.rows[0].ErrorMessage != "" {
			t.Errorf("then written: %+v", rows.rows)
		}
	})
}

func TestAPurchaseThatTheOtherServerMayNotKnowOfIsNotSent(t *testing.T) {
	for name, one := range map[string]struct {
		confirm func() error
		why     string
	}{
		"it does not say so":  {func() error { return errors.New("the connection was lost") }, "Exception: the connection was lost)"},
		"it does not in time": {func() error { return fmt.Errorf("the commit: %w", context.DeadlineExceeded) }, "it was not confirmed in time)"},
		"a fault":             {func() error { panic("a nil followed") }, "RuntimeError: a nil followed)"},
	} {
		synctest.Test(t, func(t *testing.T) {
			s, sales := selling(t, taken)
			rows := &noting{stage: s}
			sales.Broker.records.rows = rows
			sales.Broker.records.Confirm = func(context.Context, postgres.OrderRequest) error { return one.confirm() }
			_, err := sales.Broker.Order(t.Context(), three, Why{Purpose: ToOpen, Direction: "long"})
			sales.Broker.records.Wait()
			unsent := (*saxo.NotSent)(nil)
			if !errors.As(err, &unsent) || Kind(err) != saxo.KindNotSent || len(placed(s)) != 0 {
				t.Fatalf("%s: %v, and Saxo was asked %v", name, err, placed(s))
			}
			if want := "The order was not sent. The server that would take over could not be told of it first (" + one.why; err.Error() != want {
				t.Errorf("%s: it says %q", name, err)
			}
			// Its row says that nothing of it is at Saxo: the position monitor looks for no position of it.
			if len(rows.rows) != 1 || rows.rows[0].Outcome != "error" || *rows.rows[0].ErrorCode != postgres.NotSent || rows.rows[0].AnsweredAt.IsZero() {
				t.Errorf("%s: written %+v", name, rows.rows)
			}
		})
	}
}

// Every second that a sale waits costs: it asks nobody.
func TestASaleWaitsForNoOtherServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		sales.Broker.records.Confirm = func(context.Context, postgres.OrderRequest) error {
			t.Error("a sale waits to be confirmed")
			return nil
		}
		if closed, err := sales.Close(t.Context(), Which{}, true); err != nil || len(closed.Sold) != 1 || len(placed(s)) != 1 {
			t.Errorf("%+v, %v", closed, err)
		}
		sales.Wait(time.Minute)
	})
}
