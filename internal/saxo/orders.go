package saxo

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"net/http"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// An order is made (Market, Stop) apart from its sending (Place), because whoever sends one first writes down what leaves
// and under which id: the journal of the requests keeps every order as it left, whatever became of it.

// Side is which way an order goes.
type Side string

// The two sides.
const (
	Buy  Side = "Buy"
	Sell Side = "Sell"
)

// closing is the side that closes a position of an amount: over 0 it was bought, and is sold.
func closing(amount pynum.Number) Side {
	if amount.Float() > 0 {
		return Sell
	}
	return Buy
}

// size is an amount as an order gives it: without its sign, which its side says, and whole or not as Saxo gave it.
func size(amount pynum.Number) any {
	size := math.Abs(amount.Float())
	if amount.IsWhole() {
		return int64(size)
	}
	return size
}

// Market is an order for so many of an instrument, at the price it finds.
type Market struct {
	Side      Side
	Amount    pynum.Number
	UIC       int
	AssetType string
}

// Order is the order as it leaves, for an account.
func (m Market) Order(account Account) *pyjson.Object {
	return pyjson.Obj(
		"Uic", m.UIC, "AssetType", m.AssetType, "Amount", size(m.Amount), "BuySell", string(m.Side), "ManualOrder", false,
		"OrderType", "Market", "AmountType", "Quantity", "OrderDuration", pyjson.Obj("DurationType", "DayOrder"),
		"AccountKey", account.Key)
}

// Sale is the order that closes a position whole. One that Saxo gives without its size or its instrument cannot be sold,
// and the error says what is missing, as Python did.
func (p Position) Sale() (Market, error) {
	switch {
	case !p.Amount.Known:
		return Market{}, &odd{"KeyError", "'Amount'"}
	case p.UIC == nil:
		return Market{}, &odd{"KeyError", "'Uic'"}
	case p.AssetType == "":
		return Market{}, &odd{"KeyError", "'AssetType'"}
	}
	return Market{closing(p.Amount.Number), p.Amount.Number, *p.UIC, p.AssetType}, nil
}

// Stop is an order that rests on a position at Saxo and closes it once its price falls to a level: the net under the
// position monitor's own exits, for when it cannot act.
type Stop struct {
	PositionID string
	Amount     pynum.Number // the position's
	UIC        int
	AssetType  string
	Type       string // Saxo's type of order: StopIfTraded...
	Price      float64
}

// Order is the order as it leaves, for an account.
func (s Stop) Order(account Account) *pyjson.Object {
	return pyjson.Obj("PositionId", s.PositionID, "Orders", []any{pyjson.Obj(
		"Uic", s.UIC, "AssetType", s.AssetType, "Amount", size(s.Amount), "BuySell", string(closing(s.Amount)),
		"OrderType", s.Type, "OrderPrice", s.Price, "OrderDuration", pyjson.Obj("DurationType", "GoodTillCancel"),
		"ManualOrder", false, "AccountKey", account.Key)})
}

// RequestID is a new id, for an order or a cancellation, that no other has.
func RequestID() string {
	id := [16]byte{}
	_, _ = rand.Read(id[:])                         // it never fails
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80 // a random UUID says that it is one
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// Place sends an order under the id its request is written down with (RequestID), and gives Saxo's answer.
//
// Each has an id of its own: without one, Saxo refuses an order identical to one of the last 15 seconds (409), and a sale
// tried again is identical. An order held back by a limit leaves again under the same id: it is the same.
func (c *Client) Place(ctx context.Context, requestID string, order *pyjson.Object) (*pyjson.Object, error) {
	return c.one(ctx, request{
		name: "Order", method: http.MethodPost, path: "openapi/trade/v2/orders", body: order, id: requestID, want: http.StatusOK,
	})
}

// Cancel takes back orders that rest at Saxo, their ids between commas, and gives Saxo's answer.
func (c *Client) Cancel(ctx context.Context, requestID string, account Account, orderIDs string) (*pyjson.Object, error) {
	return c.one(ctx, request{
		name: "CancelOrders", method: http.MethodDelete, path: "openapi/trade/v2/orders/" + orderIDs,
		query: pyjson.Obj("AccountKey", account.Key), id: requestID, want: http.StatusOK,
	})
}

// OrderID is the id of the order Saxo took, "" when its answer gives none.
func OrderID(answer *pyjson.Object) string { return identifier(answer.Get("OrderId")) }

// StopID is the id of the stop Saxo took, which it may give among the orders of its position.
func StopID(answer *pyjson.Object) string {
	if id := OrderID(answer); id != "" {
		return id
	}
	orders, _ := answer.Get("Orders").([]any)
	for _, one := range orders {
		order, _ := one.(*pyjson.Object)
		if id := OrderID(order); id != "" {
			return id
		}
	}
	return ""
}
