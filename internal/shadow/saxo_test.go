package shadow

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

func TestOnlyWhatReadsOrFollowsMayLeave(t *testing.T) {
	budget, err := NewBudget(RequestsAMinute)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		method, path string
		leaves       bool
	}{
		{http.MethodGet, "openapi/port/v1/positions/me", true},
		{http.MethodGet, "openapi/port/v1/orders/me/", true},
		{http.MethodGet, "openapi/ref/v1/instruments/details/1/Stock", true},
		{http.MethodGet, "openapi/trade/v1/infoprices/list", true},
		{http.MethodGet, "openapi/root/v1/sessions/capabilities/", true},
		{http.MethodPost, "openapi/port/v1/positions/subscriptions", true},
		{http.MethodDelete, "openapi/trade/v1/infoprices/subscriptions/context/reference", true},
		{http.MethodPost, "openapi/trade/v2/orders", false},
		{http.MethodDelete, "openapi/trade/v2/orders/1,2", false},
		{http.MethodPatch, "openapi/trade/v2/orders", false},
		{http.MethodGet, "openapi/trade/v2/orders", false},
		{http.MethodPost, "openapi/trade/v2/orders/precheck", false},
		{http.MethodPatch, "openapi/root/v1/sessions/capabilities/", false},
		{http.MethodPut, "openapi/root/v1/sessions/capabilities/", false},
		{http.MethodPost, "openapi/trade/v1/prices/subscriptions", false},
		{http.MethodPost, "openapi/port/v1/positions/subscriptionsX", false},
		{http.MethodPost, "openapi/port/v1/positions/subscriptions/../../../trade/v2/orders", false},
		{http.MethodGet, "openapi/port/v1/../../trade/v2/orders", false},
		{http.MethodDelete, "openapi/port/v1/accounts/me", false},
	} {
		if err := budget.allowed(one.method, one.path); (err == nil) != one.leaves {
			t.Errorf("%s %s: leaves %v, want %v", one.method, one.path, err == nil, one.leaves)
		}
	}
	if _, _, refused := budget.Used(); refused != 12 {
		t.Errorf("%d refused", refused)
	}
}

func TestAShareOfTheRequests(t *testing.T) {
	for _, wrong := range []int{0, -1, 41, 120} {
		if _, err := NewBudget(wrong); err == nil {
			t.Errorf("%d a minute was given", wrong)
		}
	}
	budget, _ := NewBudget(3)
	for range 3 {
		if err := budget.Take(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	short, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	if err := budget.Take(short); err == nil {
		t.Error("a fourth request was let go within the minute")
	}
	budget.made[0] = budget.made[0].Add(-time.Minute) // a minute after the first
	if err := budget.Take(context.Background()); err != nil {
		t.Error(err)
	}
	if asked, _, _ := budget.Used(); asked != 4 {
		t.Errorf("%d asked", asked)
	}
}

type held struct{}

func (h held) Token(context.Context) (string, error) { return "", nil }

func TestNoOrderLeaves(t *testing.T) {
	budget, _ := NewBudget(RequestsAMinute)
	var noted []string
	e := NewExchange(saxo.Environment{API: "http://127.0.0.1:9/", Stream: "http://127.0.0.1:9/"}, held{}, budget,
		func(kind, detail string) { noted = append(noted, kind+": "+detail) }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer e.Close()
	ctx := context.Background()

	_, err := e.Place(ctx, "1", pyjson.Obj("BuySell", "Buy", "Amount", int64(12), "Uic", int64(7)))
	if err == nil || err.Error() != NotSent {
		t.Errorf("a purchase: %v", err)
	}
	answer, err := e.Place(ctx, "2", pyjson.Obj("BuySell", "Sell", "Amount", int64(12), "Uic", int64(7)))
	if err != nil || saxo.OrderID(answer) != "shadow-1" {
		t.Errorf("a sale: %v %v", answer, err)
	}
	if _, err := e.Cancel(ctx, "3", saxo.Account{}, "55,56"); err != nil {
		t.Error(err)
	}
	if err := e.TakeFullTrading(ctx); err != nil {
		t.Error(err)
	}
	want := []string{"order: Buy 12 of 7", "order: Sell 12 of 7", "cancel: orders 55,56", "session: the full trading level would be asked for"}
	if len(noted) != len(want) {
		t.Fatalf("noted %q", noted)
	}
	for i := range want {
		if noted[i] != want[i] {
			t.Errorf("noted %q, want %q", noted[i], want[i])
		}
	}
	if asked, _, _ := budget.Used(); asked != 0 {
		t.Errorf("%d requests were made", asked)
	}
	// A sale not sent is held as working while Saxo lists a position of the instrument, and forgotten once it does not.
	uic := 7
	listed := []saxo.Position{{UIC: &uic}}
	e.positions = func(context.Context, saxo.Account) ([]saxo.Position, error) { return listed, nil }
	e.openOrders = func(context.Context, saxo.Account) ([]saxo.OpenOrder, error) { return nil, nil }
	working := func() int {
		if _, err := e.Positions(ctx, saxo.Account{}); err != nil {
			t.Fatal(err)
		}
		orders, err := e.OpenOrders(ctx, saxo.Account{})
		if err != nil {
			t.Fatal(err)
		}
		return len(orders)
	}
	if held := working(); held != 1 {
		t.Errorf("%d working while the position is listed", held)
	}
	listed = nil
	if held := working(); held != 0 {
		t.Errorf("%d working once the position is gone", held)
	}
}
