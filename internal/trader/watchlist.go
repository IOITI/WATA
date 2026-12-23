package trader

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/turbo"
)

// watchlist asks the watchlist manager for the best turbo of a direction, which it keeps ready: some 30 ms, where a search
// at Saxo takes a second.
type watchlist struct {
	client  *ask.Client
	address string
	on      bool
	stale   bool // one that is too old is taken too
}

func newWatchlist(c *config.Config) *watchlist {
	set := c.Section("trade.config.watchlist_manager")
	truth := func(key string, otherwise bool) bool {
		if !set.Has(key) {
			return otherwise
		}
		return pyjson.Truthy(set.Get(key))
	}
	address, is := set.Get("service_url").(string)
	if !is {
		address = "http://watchlist_manager1:8081"
	}
	return &watchlist{
		client:  ask.New(seconds(kept(set, "request_timeout_seconds", 1).Float()), keepsConnection),
		address: strings.TrimRight(address, "/") + "/watchlist/best", on: truth("enabled", true), stale: truth("accept_stale", false),
	}
}

// best is the turbo to buy, nil when the watchlist has none now, or cannot be asked.
func (w *watchlist) best(ctx context.Context, underlying any, direction turbo.Direction, log *slog.Logger) (*pyjson.Object, error) {
	if !w.on || !pyjson.Truthy(underlying) {
		return nil, nil //nolint:nilnil // none is an answer
	}
	log = logging.Named(log, "src.trade.watchlist_client")
	params := pyjson.Obj("direction", string(direction), "underlying_uic", underlying)
	answer, err := w.client.Do(ctx, ask.Request{
		Method: http.MethodGet, URL: w.address, Query: url.Values{"direction": {string(direction)}, "underlying_uic": {pytext.Str(underlying)}},
	})
	if err == nil && answer.Status == http.StatusNotFound {
		return nil, nil //nolint:nilnil // none is an answer
	}
	if err == nil {
		err = answer.Refused()
	}
	if err != nil {
		log.Info(fmt.Sprintf("Watchlist lookup failed for params=%s: %s", pytext.ReprOf(params), err))
		return nil, nil //nolint:nilnil // the search at Saxo is then made
	}
	found, err := answer.Object()
	if err != nil {
		return nil, err
	}
	if pyjson.Truthy(found.In("watchlist").Get("stale")) && !w.stale {
		log.Info("Ignoring stale watchlist entry for params=" + pytext.ReprOf(params))
		return nil, nil //nolint:nilnil // as if there were none
	}
	return found, nil
}
