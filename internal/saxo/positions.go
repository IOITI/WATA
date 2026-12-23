package saxo

import (
	"context"
	"net/http"

	"github.com/IOITI/wata/internal/pyjson"
)

// Position is one the account holds, as Saxo lists it or as its stream tells it.
type Position struct {
	ID          string
	OrderID     string // of the order that opened it
	Amount      Figure // under 0 when it was sold short
	OpenPrice   Figure
	OpenedAt    string // as Saxo writes it
	Status      string
	CanBeClosed bool
	Resting     []string // the orders that rest on it, such as its protective stop
	Bid, Ask    Figure
	Instrument

	Raw *pyjson.Object // all Saxo gives of it; not to be changed
}

// PositionOf reads a position.
func PositionOf(raw *pyjson.Object) Position {
	base, view := part(raw, "PositionBase"), part(raw, "PositionView")
	p := Position{
		ID:          identifier(raw.Get("PositionId")),
		OrderID:     identifier(base.Get("SourceOrderId")),
		Amount:      figure(base.Get("Amount")),
		OpenPrice:   figure(base.Get("OpenPrice")),
		OpenedAt:    text(base.Get("ExecutionTimeOpen")),
		Status:      text(base.Get("Status")),
		CanBeClosed: pyjson.Truthy(base.Get("CanBeClosed")),
		Bid:         figure(view.Get("Bid")),
		Ask:         figure(view.Get("Ask")),
		Instrument:  shown(raw),
		Raw:         raw,
	}
	p.AssetType = text(base.Get("AssetType"))
	if uic, is := pyjson.Whole(base.Get("Uic")); is {
		uic := int(uic)
		p.UIC = &uic
	}
	resting, _ := base.Get("RelatedOpenOrders").([]any)
	for _, one := range resting {
		order, _ := one.(*pyjson.Object)
		if id := identifier(order.Get("OrderId")); id != "" {
			p.Resting = append(p.Resting, id)
		}
	}
	return p
}

// Sold says whether Saxo sold the position, or is selling it. It keeps one listed so on the accounts whose positions it
// nets at the end of the day.
func (p Position) Sold() bool { return p.Status == "Closed" || p.Status == "Closing" }

// ClosedPosition is one Saxo has sold.
type ClosedPosition struct {
	PositionID                            string // its id while it was open
	Amount, OpenPrice, ClosePrice, Profit Figure
	ClosedAt                              string // as Saxo writes it
	Instrument

	Raw *pyjson.Object
}

func closedPositionOf(raw *pyjson.Object) ClosedPosition {
	closed := part(raw, "ClosedPosition")
	return ClosedPosition{
		PositionID: identifier(closed.Get("OpeningPositionId")),
		Amount:     figure(closed.Get("Amount")),
		OpenPrice:  figure(closed.Get("OpenPrice")),
		ClosePrice: figure(closed.Get("ClosingPrice")),
		Profit:     figure(closed.Get("ProfitLossOnTrade")),
		ClosedAt:   text(closed.Get("ExecutionTimeClose")),
		Instrument: shown(raw),
		Raw:        raw,
	}
}

func shown(raw *pyjson.Object) Instrument {
	display := part(raw, "DisplayAndFormat")
	return Instrument{Name: given(display.Get("Description")), Symbol: given(display.Get("Symbol")), Currency: given(display.Get("Currency"))}
}

// held asks for what the account holds, or held.
func (c *Client) held(ctx context.Context, r request) ([]*pyjson.Object, error) {
	answer, err := c.one(ctx, r)
	if err != nil {
		return nil, err
	}
	return heldIn(answer)
}

// heldIn are the rows of what the account holds. A position that is not listed is taken for sold: a Data of nothing, an
// empty list for the other questions, is an error here.
func heldIn(answer *pyjson.Object) ([]*pyjson.Object, error) {
	switch data := answer.Get("Data").(type) {
	case []any, string, *pyjson.Object:
	default:
		if answer.Has("Data") {
			return nil, noList(data)
		}
	}
	return rows(answer)
}

// Positions are those the account holds.
func (c *Client) Positions(ctx context.Context, account Account) ([]Position, error) {
	rows, err := c.held(ctx, request{
		name: "PositionsMe", method: http.MethodGet, path: "openapi/port/v1/positions/me", want: http.StatusOK,
		query: pyjson.Obj("ClientKey", account.ClientKey, "AccountKey", account.Key,
			"FieldGroups", "PositionBase,PositionView,DisplayAndFormat,ExchangeInfo"),
	})
	return each(rows, PositionOf), err
}

// ClosedPositions are the last ones Saxo sold, at most top of them after the first skip.
func (c *Client) ClosedPositions(ctx context.Context, account Account, top, skip int) ([]ClosedPosition, error) {
	rows, err := c.held(ctx, request{
		name: "ClosedPositionsMe", method: http.MethodGet, path: "openapi/port/v1/closedpositions/me", want: http.StatusOK,
		query: pyjson.Obj("$top", top, "$skip", skip, "AccountKey", account.Key,
			"FieldGroups", "ClosedPosition,ClosedPositionDetails,DisplayAndFormat,ExchangeInfo"),
	})
	return each(rows, closedPositionOf), err
}

// OpenOrder is an order that still works at Saxo: a sale accepted and not filled yet is one.
type OpenOrder struct {
	ID   string
	Side Side
	UIC  int
}

// OpenOrders are the account's.
func (c *Client) OpenOrders(ctx context.Context, account Account) ([]OpenOrder, error) {
	rows, err := c.list(ctx, request{
		name: "GetOpenOrdersMe", method: http.MethodGet, path: "openapi/port/v1/orders/me/", want: http.StatusOK,
		query: pyjson.Obj("ClientKey", account.ClientKey, "FieldGroups", "DisplayAndFormat"),
	})
	return each(rows, openOrderOf), err
}

func openOrderOf(raw *pyjson.Object) OpenOrder {
	uic, _ := pyjson.Whole(raw.Get("Uic"))
	return OpenOrder{identifier(raw.Get("OrderId")), Side(text(raw.Get("BuySell"))), int(uic)}
}

func each[T any](rows []*pyjson.Object, read func(*pyjson.Object) T) []T {
	all := make([]T, len(rows))
	for i, row := range rows {
		all[i] = read(row)
	}
	return all
}
