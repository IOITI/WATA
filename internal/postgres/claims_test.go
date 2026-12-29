package postgres_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// Two services never have a position at once; the end of one's connection gives back all it had.
func TestAPositionIsClaimedByOneServiceAtATime(t *testing.T) {
	database := postgrestest.New(t)
	open := func() *postgres.Claims {
		db, err := postgres.Open(database.Address(), postgres.Options{Max: 2}, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		return db.Claims()
	}
	trader, monitor := open(), open()
	defer monitor.Close()
	takes := func(c *postgres.Claims, id string, want bool, when string) {
		t.Helper()
		var mine bool
		for range 40 { // what is given back is so beside
			if mine = c.Take(t.Context(), id); mine == want {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Errorf("%s: taken %t, and not %t", when, mine, want)
	}
	takes(trader, "5001", true, "a position nobody has")
	takes(trader, "5001", true, "one it has already")
	for range 3 {
		if monitor.Take(t.Context(), "5001") {
			t.Error("two services have a position")
		}
	}
	takes(monitor, "5002", true, "another position")
	trader.Give("5009") // which it never had
	trader.Give("5001")
	takes(monitor, "5001", true, "one that was given back")
	monitor.Give("5001")
	takes(trader, "5001", true, "given back again")
	trader.Close()
	takes(monitor, "5001", true, "one whose service has ended")
}

// A service that hangs with a position keeps it from being sold for so long, and no longer.
func TestAPositionIsNotLeftForLongToAnotherService(t *testing.T) {
	database := postgrestest.New(t)
	open := func() *postgres.Claims {
		db, err := postgres.Open(database.Address(), postgres.Options{Max: 2}, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		claims := db.Claims()
		t.Cleanup(claims.Close)
		return claims
	}
	hung, monitor := open(), open()
	for range 40 { // its connection may still be opening
		if hung.Take(t.Context(), "5001"); !monitor.Take(t.Context(), "5001") {
			break
		}
		monitor.Give("5001")
		time.Sleep(25 * time.Millisecond)
	}
	for _, had := range []struct {
		long time.Duration
		mine bool
	}{{0, false}, {15 * time.Second, false}, {5 * time.Second, true}, {0, true}} {
		monitor.HadBefore("5001", had.long)
		if mine := monitor.Take(t.Context(), "5001"); mine != had.mine {
			t.Fatalf("after %s more: taken %t", had.long, mine)
		}
	}
	if monitor.Take(t.Context(), "5002") != true || hung.Take(t.Context(), "5002") {
		t.Error("another position is not claimed as before")
	}
}

// While the database does not answer, each service sells as if it were alone, and is not held back.
func TestAClaimHoldsNoSaleBackWhileTheDatabaseIsAway(t *testing.T) {
	db, err := postgres.Open("postgresql://nobody@192.0.2.1:5432/none", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler)) // an address that never answers
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	claims, from := db.Claims(), time.Now()
	for range 5 {
		if !claims.Take(t.Context(), "5001") {
			t.Error("a sale is refused for want of a database")
		}
	}
	if long := time.Since(from); long > 2*time.Second {
		t.Errorf("five sales are held back for %s", long)
	}
}

// A purchase is written as it leaves and once Saxo answered, in either order; one whose answer never came is found.
func TestAPurchaseIsKnownWithoutItsAnswer(t *testing.T) {
	database := postgrestest.New(t)
	db, err := postgres.Open(database.Address(), postgres.Options{Max: 2}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	uic, amount, status := 5001, 3.0, 500
	leaves := func(id string) postgres.OrderRequest {
		return postgres.OrderRequest{ID: id, RequestedAt: at, Operation: "place", Purpose: "open", Direction: "long", SignalUUID: "s", Side: "Buy",
			Instrument: postgres.Instrument{UIC: &uic}, Amount: &amount, Outcome: "no_answer", ErrorMessage: "Sent"}
	}
	answered := func(id, outcome string) postgres.OrderRequest {
		r := leaves(id)
		r.AnsweredAt, r.Outcome, r.ErrorMessage = at.Add(time.Second), outcome, ""
		return r
	}
	accepted, late, gateway := answered("accepted", "accepted"), answered("late", "accepted"), answered("gateway", "refused")
	accepted.OrderID, late.OrderID, gateway.HTTPStatus = "7001", "7002", &status
	unsized, refused := leaves("of no size"), answered("too late", "refused")
	unsized.Amount, refused.HTTPStatus = nil, new(499)
	for _, one := range []postgres.OrderRequest{
		unsized, refused,
		leaves("accepted"), accepted, late, leaves("late"), leaves("silent"), gateway, answered("refused", "refused"), answered("no id", "error"), leaves("accepted"),
	} {
		if err := db.RecordRequest(t.Context(), one); err != nil {
			t.Fatal(err)
		}
	}
	found, err := db.Purchases(t.Context(), []string{"7001", "7002"})
	if err != nil || len(found) != 2 {
		t.Errorf("those accepted are %v (%v)", found, err)
	}
	sent, err := db.UnansweredPurchases(t.Context(), at)
	ids := []any{}
	for _, one := range sent {
		ids = append(ids, one.ID)
		if one.UIC != 5001 || one.Amount != 3 || one.Direction != "long" || one.SignalUUID != "s" || !one.RequestedAt.Equal(at) {
			t.Errorf("%+v", one)
		}
	}
	if got := string(pyjson.MustMarshal(ids, pyjson.Style{})); err != nil || got != `["gateway", "no id", "silent"]` {
		t.Errorf("those without an answer are %s (%v)", got, err)
	}
	if later, err := db.UnansweredPurchases(t.Context(), at.Add(time.Microsecond)); err != nil || len(later) != 0 {
		t.Errorf("since then: %v (%v)", later, err)
	}
}
