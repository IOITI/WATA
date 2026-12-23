package saxo

import (
	"context"
	"net/http"
	"time"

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

// Authorise tells Saxo that a stream goes on with this token, the login's as it is now: a stream ends with the token it was
// opened with. Its error is a Refusal when Saxo answered otherwise than it does to a token it takes.
//
// It is asked apart from the other requests, on a connection of its own: nothing of theirs, a limit waited for, delays it.
func (c *Client) Authorise(ctx context.Context, contextID, token string) error {
	own := c.wire.another()
	own.patience, own.older = 10*time.Second, true
	defer own.close()
	address := c.environment.Stream + "oapi/streaming/ws/authorize?contextid=" + contextID
	answer, err := own.send(ctx, http.MethodPut, address, headersWith(token), nil)
	if err == nil && answer.status != http.StatusAccepted {
		return refuse(answer.status, answer.reason, answer.text())
	}
	return err
}
