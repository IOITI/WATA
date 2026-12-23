package saxo

import (
	"context"
	"fmt"
	"math"
	"net/http"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/turbo"
)

// The questions about instruments are asked in as many ways as there are services: each writes its own query, in the order
// it goes, and is given Saxo's rows as they are, which the watchlist keeps and hands on whole.

// Instruments are those a search finds.
func (c *Client) Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return c.list(ctx, request{name: "Instruments", method: http.MethodGet, path: "openapi/ref/v1/instruments/", query: query, want: http.StatusOK})
}

// InstrumentsDetails is what Saxo says of how several instruments are traded.
func (c *Client) InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return c.list(ctx, request{name: "InstrumentsDetails", method: http.MethodGet, path: "openapi/ref/v1/instruments/details", query: query, want: http.StatusOK})
}

// InstrumentDetails is what Saxo says of how one instrument is traded: the orders it takes, its smallest step of price...
func (c *Client) InstrumentDetails(ctx context.Context, account Account, uic int, assetType string) (*pyjson.Object, error) {
	return c.one(ctx, request{
		name: "InstrumentDetails", method: http.MethodGet, path: fmt.Sprintf("openapi/ref/v1/instruments/details/%d/%s", uic, assetType),
		query: pyjson.Obj("AccountKey", account.Key), want: http.StatusOK,
	})
}

// InfoPrices are the quotes of several instruments of one type.
func (c *Client) InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return c.list(ctx, request{name: "InfoPrices", method: http.MethodGet, path: "openapi/trade/v1/infoprices/list", query: query, want: http.StatusOK})
}

// PricesOf is what a row of quotes, or of the stream's, says a turbo costs.
func PricesOf(row *pyjson.Object) turbo.Prices {
	quote := part(row, "Quote")
	bid, ask := figure(quote.Get("Bid")), figure(quote.Get("Ask"))
	return turbo.Prices{
		Bid: bid.Float(), HasBid: bid.Known, Ask: ask.Float(), HasAsk: ask.Known,
		NoMarket:     quote.Get("PriceTypeAsk") == "NoMarket" || quote.Get("PriceTypeBid") == "NoMarket" || quote.Get("MarketState") == "Closed",
		DelayMinutes: int(math.Max(figure(quote.Get("DelayedByMinutes")).Float(), 0)),
	}
}
