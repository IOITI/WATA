package broker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/saxo"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestAClosingThatCannotSeeThePositionsLeavesThemAllToBeSold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, sales := selling(t, taken)
		sales.Broker.saxo = blind{sales.Broker.saxo}
		for _, is := range []struct {
			which  Which
			unsold int
		}{{Which{}, 1}, {Which{Direction: "long"}, 1}, {Which{Direction: "short"}, 0}, {Which{But: "5001"}, 0}} {
			closed, err := sales.Close(t.Context(), is.which, true)
			if err != nil || closed.Unread == nil || len(closed.Unsold) != is.unsold || len(closed.Sold)+closed.Failed != 0 {
				t.Errorf("%+v: it gives %+v, %v", is.which, closed, err)
			}
		}
	})
}

type blind struct{ Saxo }

func (blind) Positions(context.Context, saxo.Account) ([]saxo.Position, error) {
	return nil, errors.New("no answer")
}

// Saxo's list may still hold a position whose end was found.
func TestAPositionWhoseEndWasFoundIsNotSoldAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		for range 3 {
			if _, err := sales.Close(t.Context(), Which{}, false); err != nil {
				t.Error(err)
			}
		}
		sales.Broker.records.Wait()
		placed := slices.DeleteFunc(s.Told("asked"), func(one string) bool { return !strings.Contains(one, `"place"`) })
		if len(placed) != 1 || !sales.Ended("5001") || sales.Ended("5002") {
			t.Errorf("it is sold %d times", len(placed))
		}
	})
}

// awayUntil are the rows of the requests, which the database takes only once it is back.
type awayUntil struct {
	*stage
	back time.Time

	mu    sync.Mutex
	tried int
	rows  []postgres.OrderRequest
}

func (k *awayUntil) RecordRequest(_ context.Context, r postgres.OrderRequest) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried++; time.Now().Before(k.back) {
		return errors.New("the database is away")
	}
	k.rows = append(k.rows, r)
	return nil
}

// A purchase is written down as it leaves, then with Saxo's answer, for as long as it takes: its position is found by it.
func TestAPurchaseIsWrittenDownWhateverBecomesOfTheService(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, sales := selling(t, taken)
		rows := &awayUntil{stage: s}
		sales.Broker.records.rows = rows
		market := saxo.Market{Side: saxo.Buy, Amount: pynum.Whole(3), UIC: 90, AssetType: "WarrantKnockOut"}
		going := make(chan struct{})
		go func() {
			defer close(going)
			if _, err := sales.Broker.Order(t.Context(), market, Why{Purpose: ToOpen, Direction: "long"}); err != nil {
				t.Error(err)
			}
		}()
		time.Sleep(100 * time.Millisecond) // Saxo takes 200 to answer
		rows.mu.Lock()
		if len(rows.rows) != 1 || !rows.rows[0].AnsweredAt.IsZero() || rows.rows[0].Outcome != "no_answer" {
			t.Errorf("before Saxo's answer: %+v", rows.rows)
		}
		rows.mu.Unlock()
		<-going
		sales.Broker.records.Wait()
		if last := rows.rows[len(rows.rows)-1]; len(rows.rows) != 2 || last.ID != rows.rows[0].ID || last.Outcome != "accepted" || last.OrderID != "7100" || last.ErrorMessage != "" {
			t.Errorf("after it: %+v", rows.rows)
		}
	})
}

func TestTheRowOfAPurchaseIsTriedUntilTheDatabaseIsBack(t *testing.T) {
	for purpose, written := range map[Purpose]int{ToOpen: 1, ToClose: 0} {
		synctest.Test(t, func(t *testing.T) {
			s, sales := selling(t, taken)
			rows := &awayUntil{stage: s, back: time.Now().Add(3 * time.Minute)}
			sales.Broker.records.rows = rows
			if _, err := sales.Broker.Order(t.Context(), saxo.Market{Side: saxo.Buy, Amount: pynum.Whole(3), UIC: 90, AssetType: "WarrantKnockOut"}, Why{Purpose: purpose}); err != nil {
				t.Error(err)
			}
			time.Sleep(time.Hour)
			rows.mu.Lock()
			defer rows.mu.Unlock()
			if len(rows.rows) != written || rows.tried > 12 {
				t.Errorf("%s: %d rows written in %d tries", purpose, len(rows.rows), rows.tried)
			}
			if times := strings.Count(strings.Join(s.Told("log"), ""), "Could not keep request"); times > 2 {
				t.Errorf("%s: said %d times", purpose, times)
			}
		})
	}
}
