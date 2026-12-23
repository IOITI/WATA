package datapages

import (
	"context"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// What of the Capital.com side waits for the feed's own settings, hours and files (internal/capital).

var notHereYet = web.Refuse(http.StatusNotImplemented, "The Capital.com feed's pages are not served from here yet")

func (p *Pages) capitalDetails(context.Context) (any, error) { return nil, notHereYet }

func (p *Pages) capitalAssetDetails(ctx context.Context, key string) (any, error) {
	if _, err := p.capitalRow(ctx, key); err != nil {
		return nil, err
	}
	return nil, notHereYet
}

func (p *Pages) capitalTrading(context.Context, []any) (func(time.Time) bool, error) {
	return nil, notHereYet
}

// isoDates writes the moments and days of a live message, as the Python's encoder does.
func isoDates(value any) (any, error) {
	switch value := value.(type) {
	case time.Time:
		return pytime.ISO(value), nil
	case pytime.Date:
		return value.String(), nil
	}
	return value, nil
}
