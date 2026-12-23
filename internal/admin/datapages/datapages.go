// Package datapages answers the Data pages of the console: the providers of the prices WATA keeps, and their assets.
//
// Saxo's assets are read from the price recorder's tables, Capital.com's from the Capital.com feed's tables, Dukascopy's
// from the files its downloader wrote. All answer in the same shapes, so that one page shows any of them: bars, range
// bars, what goes on the chart beside them, statistics. A provider and an asset key are matched against what they can be
// before any query is run or any path is built.
package datapages

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/liveprices"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

const (
	recorderSection = "trade.config.price_recorder"
	capitalSection  = "trade.config.capital_feed"

	// Dukascopy's days are parsed again for each view: a month at a time, and statistics as long at most.
	historyMostDays = providers.HistoryMostDays
)

// Pages are the Data pages.
type Pages struct {
	Zone                   *time.Location
	Config                 *config.Config // as the console started with it
	Prices                 string         // the folder of the price history
	History                *providers.History
	Downloads              *downloads.Downloads
	BacktestsOn, EditingOn bool
	Editor                 *editor.Editor
	Desk                   *operator.Desk
	DB                     *postgres.DB
	Book                   *book.Book
	Live                   *liveprices.Prices
	// Restart says whether a service runs on another configuration than the one on the disk.
	Restart func(ctx context.Context, service string) bool
	Now     func() time.Time // the clock, pytime.Now without one
}

// Routes are the Data pages' routes.
func (p *Pages) Routes(doors operator.Doors) {
	in, editing := doors.SignedIn, doors.Editing
	in.Get("/api/data/providers", p.providers)
	in.Get("/api/data/providers/{provider}", p.provider)
	in.Get("/api/data/providers/saxo/config", p.recorderConfig)
	editing.Put("/api/data/providers/saxo/config", p.saveRecorder)
	in.Get("/api/data/providers/capital/config", p.capitalConfig)
	editing.Put("/api/data/providers/capital/config", p.saveCapital)
	in.Get("/api/data/providers/saxo/availability", p.availability)
	in.Get("/api/data/providers/dukascopy/instruments", p.instruments)
	in.Post("/api/data/providers/dukascopy/instruments", p.addInstrument, http.StatusCreated)
	in.Delete("/api/data/providers/dukascopy/instruments/{label}", p.removeInstrument, http.StatusNoContent)
	in.Get("/api/data/providers/dukascopy/coverage", p.coverage)
	in.Post("/api/data/providers/dukascopy/fetch", p.fetch, http.StatusAccepted)
	in.Post("/api/data/providers/dukascopy/fetch/stop", p.stopFetch)
	in.Put("/api/data/providers/dukascopy/keep", p.keep)
	in.Get("/api/data/assets", p.assets)
	in.Get("/api/data/assets/{provider}/{key}", p.asset)
	in.Get("/api/data/assets/{provider}/{key}/bars", p.bars)
	in.Get("/api/data/assets/{provider}/{key}/range-bars", p.rangeBars)
	in.Get("/api/data/assets/{provider}/{key}/context", p.context)
	in.Get("/api/data/assets/{provider}/{key}/statistics", p.statistics)
	in.Get("/api/data/assets/{provider}/{key}/volume", p.volume)
	in.Get("/api/data/assets/{provider}/{key}/live", p.live)
}

func (p *Pages) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return pytime.Now()
}

func (p *Pages) today() pytime.Date { return pytime.DateOf(p.now().In(p.Zone)) }

func (p *Pages) queries() queries { return queries{p.DB, p.Zone.String()} }

// period is some days of the trading timezone, both included, and their bounds.
type period struct {
	first, last pytime.Date
	start, end  time.Time
}

func (p *Pages) bounds(first, last pytime.Date) (start, end time.Time) {
	return first.Localize(0, 0, 0, p.Zone), last.Add(1).Localize(0, 0, 0, p.Zone)
}

// days are those asked for, today by default.
type days struct {
	From *pytime.Date `query:"from"`
	To   *pytime.Date `query:"to"`
}

func (p *Pages) period(asked days) (period, error) {
	one := period{first: p.today()}
	if asked.From != nil {
		one.first = *asked.From
	} else if asked.To != nil {
		one.first = *asked.To
	}
	one.last = one.first
	if asked.To != nil {
		one.last = *asked.To
	}
	if one.last.Before(one.first) {
		return one, refuse.Invalidf("The period ends before it starts")
	}
	if one.last.Sub(one.first) >= bars.MostDays {
		return one, refuse.Invalidf("The period is longer than %d days", bars.MostDays)
	}
	one.start, one.end = p.bounds(one.first, one.last)
	return one, nil
}

func (o period) atMost(longest int, said string) error {
	if o.last.Sub(o.first) >= longest {
		return refuse.Invalidf("%s", said)
	}
	return nil
}

func (o period) historyWithin(provider string) error {
	if provider == providers.Dukascopy {
		return o.atMost(historyMostDays, fmt.Sprintf("The Dukascopy history is read %d days at a time at most", historyMostDays))
	}
	return nil
}

// recorder are the recorder's settings as the services started with them, nil when they are not valid.
func (p *Pages) recorder() *history.Recorder {
	settings, err := history.RecorderFrom(p.Config)
	if err != nil {
		return nil //nolint:nilerr // settings that are not valid are none, as Python
	}
	return settings
}

// dayOf is the day of the trading timezone a moment of an asset falls on, nil without one.
func (p *Pages) dayOf(epoch any) any {
	seconds, is := whole(epoch)
	if !is {
		return nil
	}
	return pytime.DateOf(time.Unix(seconds, 0).In(p.Zone)).String()
}

// whole reads a whole number as the database and the files give them.
func whole(value any) (int64, bool) {
	switch value := value.(type) {
	case int:
		return int64(value), true
	case int32:
		return int64(value), true
	case int64:
		return value, true
	}
	return 0, false
}

func (p *Pages) history() (*providers.History, error) {
	if p.History == nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The Dukascopy history is not available")
	}
	return p.History, nil
}

// downloads are the downloads of Dukascopy's history, when they are switched on (with the backtests).
func (p *Pages) downloads() (*downloads.Downloads, error) {
	if !p.BacktestsOn {
		return nil, web.Refuse(http.StatusForbidden, "Downloads are disabled in the configuration (admin.backtests_enabled)")
	}
	if p.Downloads == nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "Downloads are not available")
	}
	return p.Downloads, nil
}

// instrumentAsset is the asset an address names, as the chart's answers describe it.
func (p *Pages) instrumentAsset(ctx context.Context, provider, key string) (*pyjson.Object, error) {
	switch provider {
	case providers.Saxo:
		return p.saxoInstrument(ctx, key)
	case providers.Capital:
		return p.capitalInstrument(ctx, key)
	}
	return p.historyAsset(key)
}

func (p *Pages) saxoInstrument(ctx context.Context, key string) (*pyjson.Object, error) {
	id, err := providers.SaxoID(key)
	if err != nil {
		return nil, err
	}
	row, err := p.queries().priceInstrument(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, refuse.NotFoundf("No recorded instrument %s", pytext.Repr(key))
	}
	return providers.SaxoAsset(row), nil
}

func (p *Pages) capitalRow(ctx context.Context, key string) (*pyjson.Object, error) {
	epic, err := providers.CapitalEpic(key)
	if err != nil {
		return nil, err
	}
	rows, err := p.queries().capitalAssets(ctx, &epic)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, refuse.NotFoundf("No Capital.com instrument %s with a bar", pytext.Repr(key))
	}
	return rows[0], nil
}

func (p *Pages) capitalInstrument(ctx context.Context, key string) (*pyjson.Object, error) {
	row, err := p.capitalRow(ctx, key)
	if err != nil {
		return nil, err
	}
	return providers.CapitalAsset(row), nil
}

func (p *Pages) historyAsset(key string) (*pyjson.Object, error) {
	files, err := p.history()
	if err != nil {
		return nil, err
	}
	label, err := providers.Label(key)
	if err != nil {
		return nil, err
	}
	asset, err := files.Asset(label)
	if err != nil {
		return nil, err
	}
	if asset == nil {
		return nil, refuse.NotFoundf("No day of Dukascopy history under %s", pytext.Repr(key))
	}
	return asset, nil
}

func (p *Pages) historyAssets() ([]*pyjson.Object, error) {
	if p.History == nil {
		return nil, nil
	}
	var found []*pyjson.Object
	for _, label := range p.History.Labels() {
		asset, err := p.History.Asset(label)
		if err != nil {
			return nil, err
		}
		if asset != nil {
			found = append(found, asset)
		}
	}
	return found, nil
}

// sign is what the Capital.com feed last wrote of itself, nil when it never did.
func sign(state *pyjson.Object) *health.Sign {
	if state == nil {
		return nil
	}
	one := &health.Sign{}
	one.At, _ = state.Get("updated_at").(time.Time)
	one.State, _ = state.Get("state").(string)
	one.Detail, _ = state.Get("detail").(string)
	one.Figures, _ = state.Get("figures").(*pyjson.Object)
	return one
}

// feedState is the state row of the Capital.com feed, nil when it never ran.
func (p *Pages) feedState(ctx context.Context) (*pyjson.Object, error) {
	state, err := p.DB.Object(ctx, "SELECT updated_at, started_at, version, environment, state, detail, figures FROM capital_feed_state WHERE id = 1")
	if state != nil {
		if figures, is := state.Get("figures").(*pyjson.Object); !is || figures.Len() == 0 {
			state.Set("figures", &pyjson.Object{})
		}
	}
	return state, err
}

// sectionOf is a section of config.json as it is on the disk, its secrets masked, and the revision it was read at.
func (p *Pages) sectionOf(path string) (section *pyjson.Object, revision any, err error) {
	loaded, err := p.Editor.Section(path)
	if err != nil {
		return nil, nil, err
	}
	section, is := loaded.Get("section").(*pyjson.Object)
	if !is {
		section = &pyjson.Object{}
	}
	return section, loaded.Get("revision"), nil
}

func (p *Pages) allowedIndices() ([]string, error) {
	loaded, err := p.Editor.Load()
	if err != nil {
		return nil, err
	}
	found := []string{}
	written, _ := loaded.Get("config").(*pyjson.Object)
	trade, _ := written.Get("trade").(*pyjson.Object)
	rules, _ := trade.Get("rules").([]any)
	for _, one := range rules {
		rule, is := one.(*pyjson.Object)
		if !is || rule.Get("rule_type") != "allowed_indices" {
			continue
		}
		settings, _ := rule.Get("rule_config").(*pyjson.Object)
		ids, _ := settings.Get("indice_ids").(*pyjson.Object)
		if ids != nil {
			found = slices.Sorted(ids.Keys())
		}
		return found, nil
	}
	return found, nil
}

// What the pages say of a Dukascopy history: where it comes from, which nothing here asks, and what its files divide
// their prices by.
const (
	dukascopySource = "https://datafeed.dukascopy.com/datafeed"
	dukascopyScale  = 1000
)
