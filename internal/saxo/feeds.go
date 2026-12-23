package saxo

import (
	"context"
	"net/http"

	"github.com/IOITI/wata/internal/pyjson"
)

// Feed is something Saxo sends over a stream (package stream) once it is asked to, by a subscription.
type Feed struct {
	path                  string
	begin, end, endOfThem string // the names of its requests
}

// The feeds WATA follows. An InfoPrice is an indicative quote, refreshed about every half minute for a turbo.
var (
	PositionFeed  = Feed{"openapi/port/v1/positions/subscriptions", "PositionListSubscription", "PositionSubscriptionRemove", "PositionSubscriptionRemoveMultiple"}
	InfoPriceFeed = Feed{"openapi/trade/v1/infoprices/subscriptions", "CreateInfoPriceSubscription", "RemoveInfoPriceSubscriptionById", "RemoveInfoPriceSubscriptionsByTag"}
	PriceFeed     = Feed{"openapi/trade/v1/prices/subscriptions", "CreatePriceSubscription", "PriceSubscriptionRemove", "PriceSubscriptionRemoveByTag"}
)

// Subscribe asks for a feed, and gives Saxo's answer, which holds the first state of what will be told.
func (c *Client) Subscribe(ctx context.Context, feed Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	return c.one(ctx, request{name: feed.begin, method: http.MethodPost, path: feed.path, body: asked, want: http.StatusCreated})
}

// Unsubscribe ends a subscription of a stream, by its context and its own reference; all of the feed on that stream when the
// reference is "".
func (c *Client) Unsubscribe(ctx context.Context, feed Feed, contextID, reference string) error {
	r := request{name: feed.end, method: http.MethodDelete, path: feed.path + "/" + contextID + "/" + reference, want: http.StatusAccepted, silent: true}
	if reference == "" {
		r.name = feed.endOfThem
		if feed == InfoPriceFeed {
			r.path = feed.path + "/" + contextID // asked, this one alone, without the last slash
		}
	}
	_, err := c.ask(ctx, r)
	return err
}
