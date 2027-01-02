package saxo

import (
	"context"
	"net/http"

	"github.com/IOITI/wata/internal/pyjson"
)

// Once asks Saxo each thing a single time. A Client waits for the reset of a limit that Saxo refused it for (429), then asks
// again: a service must have its answer. What looks around, or downloads, can do without. It is given that refusal at once,
// as any other, and leaves what is left of the limits to the services that trade, whose session it shares.
//
// Each answer is given whole, nil when it is empty. An error is the login's, a Refusal or a Failure, and is said in no log.
type Once struct{ client *Client }

// Once is the client, asking so.
func (c *Client) Once() Once { return Once{c} }

// Charts are the past prices of an instrument: its samples under Data, and what Saxo says of them under ChartInfo.
func (o Once) Charts(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return o.ask(ctx, "openapi/chart/v3/charts", query)
}

// Instruments are those a search finds, under Data.
func (o Once) Instruments(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return o.ask(ctx, "openapi/ref/v1/instruments/", query)
}

// InstrumentsDetails is what Saxo says of how several instruments are traded, under Data.
func (o Once) InstrumentsDetails(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return o.ask(ctx, "openapi/ref/v1/instruments/details", query)
}

// InfoPrices are the quotes of several instruments of one type, under Data.
func (o Once) InfoPrices(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return o.ask(ctx, "openapi/trade/v1/infoprices/list", query)
}

func (o Once) ask(ctx context.Context, path string, query *pyjson.Object) (*pyjson.Object, error) {
	c, r := o.client, request{method: http.MethodGet, path: path, query: query}
	if err := c.guard(r); err != nil {
		return nil, err
	}
	if err := c.Ready(ctx); err != nil {
		return nil, err
	}
	if err := c.limiter.wait(ctx); err != nil {
		return nil, err
	}
	got, err := c.send(ctx, c.wire, r)
	switch {
	case err != nil && ctx.Err() != nil:
		return nil, ctx.Err() // whoever asked no longer waits
	case err != nil:
		return nil, &Failure{Path: path, cause: err}
	}
	c.limiter.note(ctx, got.headers)
	if got.status/100 != 2 {
		return nil, refuse(got.status, got.reason, got.text())
	}
	if len(got.body) == 0 {
		return nil, nil
	}
	read, err := readJSON(got.body)
	if err != nil {
		return nil, &Failure{Path: path, cause: err}
	}
	answered, err := object(read)
	if err != nil {
		return nil, &Failure{Path: path, cause: err}
	}
	return answered, nil
}
