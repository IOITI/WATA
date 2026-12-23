package datapages

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// What the recorder's dialog edits: every setting of its section, with what it is without one.
var recorderKeys = []struct {
	name    string
	without any
}{
	{"enabled", false}, {"refresh_interval_seconds", 300}, {"max_instruments", 150}, {"refresh_rate_ms", 1000},
	{"instruments", []any{}}, {"retention_months", 0}, {"alert_after_seconds", 300}, {"record_volume", false},
}

func recorderDefaults() *pyjson.Object {
	defaults := &pyjson.Object{}
	for _, key := range recorderKeys {
		defaults.Set(key.name, key.without)
	}
	return defaults
}

type nothing struct{}

// spanOf is the earliest first and the latest last of some assets, nil when none says.
func spanOf(assets []*pyjson.Object) (first, last any) {
	var earliest, latest int64
	for _, asset := range assets {
		if at, is := whole(asset.Get("first_t")); is && (first == nil || at < earliest) {
			earliest, first = at, at
		}
		if at, is := whole(asset.Get("last_t")); is && (last == nil || at > latest) {
			latest, last = at, at
		}
	}
	return first, last
}

// daysOf is the same of the days of Dukascopy's files.
func daysOf(assets []*pyjson.Object) (first, last any) {
	var firsts, lasts []string
	for _, asset := range assets {
		if day, is := asset.Get("first_day").(string); is {
			firsts = append(firsts, day)
		}
		if day, is := asset.Get("last_day").(string); is {
			lasts = append(lasts, day)
		}
	}
	if len(firsts) > 0 {
		first = slices.MinFunc(firsts, strings.Compare)
	}
	if len(lasts) > 0 {
		last = slices.MaxFunc(lasts, strings.Compare)
	}
	return first, last
}

// begun is what a provider's page starts with: the catalogue's entry and how it is.
func begun(provider string, status health.Status, detail string, enabled, active bool) *pyjson.Object {
	said := &pyjson.Object{}
	for _, entry := range providers.Catalog {
		if entry.ID == provider {
			said = entry.Object()
		}
	}
	return said.Set("status", string(status)).Set("detail", detail).Set("enabled", enabled).Set("active", active)
}

const noDatabase = "The database is unavailable"

// heartbeat is the recorder's state from its last line of coverage, and whether it wrote one lately.
func (p *Pages) recorderState(on bool, last *pyjson.Object, now time.Time) (health.Status, string) {
	settings := p.recorder()
	if settings == nil {
		return health.Down, "Invalid configuration of the price recorder"
	}
	var at time.Time
	var recorded int64
	if last != nil {
		at, _ = last.Get("ts").(time.Time)
		recorded, _ = whole(last.Get("bars"))
	}
	status, detail := health.RecorderState(at, int(recorded), settings.TradingAt(now), now)
	running := last != nil && now.Sub(at)-10*time.Second <= 60*time.Second
	return providers.RecorderState(on, status, detail, running)
}

func (p *Pages) saxoProvider(ctx context.Context) (*pyjson.Object, error) {
	section, _, err := p.sectionOf(recorderSection)
	if err != nil {
		return nil, err
	}
	on := section.Get("enabled") == true
	now := p.now()
	q := p.queries()
	status, detail := health.Unknown, noDatabase
	var heartbeat, count any
	var assets []*pyjson.Object
	last, err := q.recorderStatus(ctx)
	if err == nil {
		if last != nil {
			heartbeat = last
		}
		assets, err = q.priceAssets(ctx, providers.MostAssets+1, nil, nil)
	}
	switch {
	case err == nil:
		count = min(len(assets), providers.MostAssets)
		status, detail = p.recorderState(on, last, now)
	case !postgres.Failed(err):
		return nil, err
	default:
		assets = nil
	}
	first, latest := spanOf(assets)
	return begun(providers.Saxo, status, detail, on, on || len(assets) > 0 || heartbeat != nil).
		Set("assets", count).
		Set("first_t", first).
		Set("last_t", latest).
		Set("first_day", p.dayOf(first)).
		Set("last_day", p.dayOf(latest)).
		Set("heartbeat", heartbeat).
		Set("configurable", p.EditingOn), nil
}

func (p *Pages) dukascopyProvider() (*pyjson.Object, error) {
	on := p.BacktestsOn && p.Downloads != nil
	assets, err := p.historyAssets()
	if err != nil {
		return nil, err
	}
	var fetching, kept *pyjson.Object
	if on {
		fetching = p.Downloads.Status()
		if kept, err = p.Downloads.KeepStatus(); err != nil {
			return nil, err
		}
	}
	status, detail := providers.HistoryState(on, fetching, kept)
	first, last := spanOf(assets)
	firstDay, lastDay := daysOf(assets)
	return begun(providers.Dukascopy, status, detail, on, len(assets) > 0 || pyjson.Truthy(kept.Get("enabled"))).
		Set("assets", len(assets)).
		Set("first_t", first).
		Set("last_t", last).
		Set("first_day", firstDay).
		Set("last_day", lastDay).
		Set("fetch", orNil(fetching)).
		Set("keep", orNil(kept)).
		Set("configurable", on), nil
}

// orNil keeps a nil object a nil value.
func orNil(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}

func (p *Pages) capitalProvider(ctx context.Context) (*pyjson.Object, error) {
	section, _, err := p.sectionOf(capitalSection)
	if err != nil {
		return nil, err
	}
	on := section.Get("enabled") == true
	status, detail := health.Unknown, noDatabase
	var count any
	var assets []*pyjson.Object
	state, err := p.feedState(ctx)
	if err == nil {
		assets, err = p.queries().capitalAssets(ctx, nil)
	}
	switch {
	case err == nil:
		count = len(assets)
		status, detail = health.FeedState(on, sign(state), p.now())
	case !postgres.Failed(err):
		return nil, err
	default:
		assets = nil
	}
	first, last := spanOf(assets)
	return begun(providers.Capital, status, detail, on, on || len(assets) > 0 || state != nil).
		Set("assets", count).
		Set("first_t", first).
		Set("last_t", last).
		Set("first_day", p.dayOf(first)).
		Set("last_day", p.dayOf(last)).
		Set("feed", orNil(state)).
		Set("configurable", p.EditingOn), nil
}

func (p *Pages) providers(r *http.Request, _ *nothing) (any, error) {
	saxo, err := p.saxoProvider(r.Context())
	if err != nil {
		return nil, err
	}
	dukascopy, err := p.dukascopyProvider()
	if err != nil {
		return nil, err
	}
	capital, err := p.capitalProvider(r.Context())
	if err != nil {
		return nil, err
	}
	catalog := make([]*pyjson.Object, len(providers.Catalog))
	for i, entry := range providers.Catalog {
		catalog[i] = entry.Object()
	}
	return pyjson.Obj("items", []any{saxo, dukascopy, capital}, "catalog", catalog, "timezone", p.Zone.String()), nil
}

func (p *Pages) provider(r *http.Request, in *struct {
	Provider string `path:"provider"`
}) (any, error) {
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	switch provider {
	case providers.Saxo:
		return p.saxoDetails(r.Context())
	case providers.Capital:
		return p.capitalDetails(r.Context())
	}
	return p.dukascopyDetails()
}

func (p *Pages) saxoDetails(ctx context.Context) (any, error) {
	said, err := p.saxoProvider(ctx)
	if err != nil {
		return nil, err
	}
	var gaps any
	if settings := p.recorder(); settings != nil {
		start, end := p.bounds(p.today(), p.today())
		coverage, err := p.queries().coverage(ctx, "price_recorder_coverage", start, end)
		switch {
		case err == nil:
			gaps = stretches(bars.Gaps(coverage, start.UTC(), end.UTC(), p.now(), settings.TradingAt))
		case !postgres.Failed(err):
			return nil, err
		}
	}
	section, _, err := p.sectionOf(recorderSection)
	if err != nil {
		return nil, err
	}
	settings := recorderDefaults()
	for key, value := range section.All() {
		if settings.Has(key) {
			settings.Set(key, value)
		}
	}
	return said.Set("settings", settings).Set("gaps_today", gaps).Set("restart_required", p.Restart(ctx, "price_recorder")), nil
}

// stretches are times without a price, as the pages are told them.
func stretches(found []bars.Stretch) []any {
	said := make([]any, len(found))
	for i, one := range found {
		said[i] = pyjson.Obj("start", one.Start.UTC(), "end", one.End.UTC(), "seconds", one.Seconds(), "reason", string(one.Reason))
	}
	return said
}

func (p *Pages) historyInstruments() ([]*pyjson.Object, error) {
	files, err := p.history()
	if err != nil {
		return nil, err
	}
	instruments := []*pyjson.Object{}
	for _, entry := range files.Instruments() {
		label, _ := entry.Get("label").(string)
		days := files.Days(label)
		var first, last any
		if len(days) > 0 {
			first, last = days[0].String(), days[len(days)-1].String()
		}
		instruments = append(instruments,
			entry.Set("days", len(days)).Set("first_day", first).Set("last_day", last).Set("bytes", files.Size(label)))
	}
	return instruments, nil
}

func (p *Pages) dukascopyDetails() (any, error) {
	said, err := p.dukascopyProvider()
	if err != nil {
		return nil, err
	}
	instruments, err := p.historyInstruments()
	if err != nil {
		return nil, err
	}
	var storage any
	if said.Get("enabled") == true {
		storage = p.Downloads.Storage()
	}
	return said.Set("instruments", instruments).Set("offered", p.History.Offered()).Set("storage", storage).Set("source", dukascopySource), nil
}

func (p *Pages) recorderConfig(*http.Request, *nothing) (any, error) {
	section, revision, err := p.sectionOf(recorderSection)
	if err != nil {
		return nil, err
	}
	indices, err := p.allowedIndices()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("section", section, "defaults", recorderDefaults(), "asset_types", providers.IndexAssetTypes,
		"indices", indices, "revision", revision, "editable", p.EditingOn), nil
}

type sectionSent struct {
	Body struct {
		Section  *pyjson.Object `json:"section"`
		Revision string         `json:"revision"`
	} `body:"json"`
}

// twice refuses two extra instruments under one label, or one instrument twice: each would be recorded as another index.
func twice(section *pyjson.Object) error {
	entries, is := section.Get("instruments").([]any)
	if !is {
		return nil
	}
	var labels, keys []any
	for _, one := range entries {
		entry, is := one.(*pyjson.Object)
		if !is {
			continue
		}
		label, uic, kind := entry.Get("label"), entry.Get("uic"), entry.Get("asset_type")
		key := []any{uic, kind}
		for _, seen := range labels {
			if pyjson.Equal(seen, label) {
				return refuse.Invalidf("Two instruments are labelled %s", pytext.ReprOf(label))
			}
		}
		for _, seen := range keys {
			if pyjson.Equal(seen, key) {
				return refuse.Invalidf("UIC %s as %s is listed twice", pytext.Str(uic), pytext.Str(kind))
			}
		}
		labels, keys = append(labels, label), append(keys, key)
	}
	return nil
}

func (p *Pages) saveRecorder(r *http.Request, in *sectionSent) (any, error) {
	if err := twice(in.Body.Section); err != nil {
		return nil, err
	}
	saved, err := p.Editor.SaveSection(recorderSection, in.Body.Section, in.Body.Revision, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "price recorder configuration saved", saved.Said()+" Previous version kept as "+saved.Backup+".")
	return saved.Object().Set("restart_required", true), nil
}

// ── Saxo's availability ──

func (p *Pages) availability(r *http.Request, in *days) (any, error) {
	ctx := r.Context()
	asked, err := p.period(*in)
	if err != nil {
		return nil, err
	}
	answer := pyjson.Obj("from", asked.first, "to", asked.last, "timezone", p.Zone.String(), "max_days", bars.MostAvailabilityDays,
		"items", nil)
	if asked.last.Sub(asked.first) >= bars.MostAvailabilityDays {
		return answer, nil
	}
	q := p.queries()
	runs, err := q.priceRuns(ctx, asked.start, asked.end, bars.MostRuns+1)
	if err != nil {
		return nil, err
	}
	quiet, err := q.priceSilent(ctx, asked.start, asked.end, bars.FrozenBars, bars.MostRuns+1)
	if err != nil {
		return nil, err
	}
	if len(runs) > bars.MostRuns || len(quiet) > bars.MostRuns {
		return nil, refuse.Invalidf("Too many interruptions in the bars of this period to work them out: choose a shorter one")
	}
	instruments, err := q.priceInstruments(ctx, asked.start, asked.end)
	if err != nil {
		return nil, err
	}
	turbos := map[int]string{}
	for _, instrument := range instruments {
		if instrument.Get("role") == "turbo" {
			id, _ := whole(instrument.Get("id"))
			turbos[int(id)], _ = instrument.Get("indice").(string)
		}
	}
	settings, err := history.RecorderFrom(p.Config)
	if err != nil {
		return nil, err
	}
	coverage, err := q.coverage(ctx, "price_recorder_coverage", asked.start, asked.end)
	if err != nil {
		return nil, err
	}
	found := bars.Quoting{
		Runs: runs, Turbos: turbos, Quiet: quiet, Trading: settings.TradingAt, Zone: p.Zone,
		Gaps: bars.Gaps(coverage, asked.start.UTC(), asked.end.UTC(), p.now(), settings.TradingAt),
	}.Availability()
	items := &pyjson.Object{}
	for _, one := range found {
		items.Set(strconv.Itoa(one.Instrument), availabilityOf(one))
	}
	return answer.Set("items", items), nil
}

func availabilityOf(one bars.Availability) *pyjson.Object {
	stops := make([]any, len(one.Stops))
	for i, stop := range one.Stops {
		stops[i] = stop.UTC()
	}
	var knockedOut any
	if !one.KnockedOutAt.IsZero() {
		knockedOut = one.KnockedOutAt.UTC()
	}
	return pyjson.Obj("bars", one.Bars, "updates", one.Updates, "first_bar", one.FirstBar.UTC(), "last_bar", one.LastBar.UTC(),
		"quoted_seconds", one.QuotedSeconds(), "missing_seconds", one.MissingSeconds, "holes", one.Holes,
		"hole_seconds", one.HoleSeconds, "stops", stops, "stretches", stretches(one.Stretches), "stretch_count", one.StretchCount,
		"knocked_out_at", knockedOut, "without_ask", one.WithoutAsk, "delayed_minutes", one.DelayedMinutes, "frozen", one.FrozenCount,
		"frozen_seconds", one.FrozenSeconds, "frozen_stretches", stretches(one.FrozenStretches), "issues", one.Issues())
}

// ── Dukascopy's instruments and downloads ──

// offering is the history to add an instrument to or remove one from: that is offering it for download, under the
// downloads' own switch.
func (p *Pages) offering() (*providers.History, error) {
	if !p.BacktestsOn {
		return nil, web.Refuse(http.StatusForbidden, "Backtests and their downloads are disabled in the configuration")
	}
	return p.history()
}

func (p *Pages) instruments(*http.Request, *nothing) (any, error) {
	instruments, err := p.historyInstruments()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", instruments, "offered", p.History.Offered()), nil
}

func (p *Pages) addInstrument(_ *http.Request, in *struct {
	Body struct {
		Symbol string `json:"symbol"`
		Label  string `json:"label"`
	} `body:"json"`
}) (any, error) {
	files, err := p.offering()
	if err != nil {
		return nil, err
	}
	return files.Add(in.Body.Symbol, in.Body.Label)
}

func (p *Pages) removeInstrument(_ *http.Request, in *struct {
	Label string `path:"label"`
}) (any, error) {
	files, err := p.offering()
	if err != nil {
		return nil, err
	}
	label, err := providers.Label(in.Label)
	if err != nil {
		return nil, err
	}
	if err := files.Remove(label); err != nil {
		return nil, err
	}
	// Nothing is said, under the type FastAPI gives a route that says nothing.
	return &web.Content{Status: http.StatusNoContent, Type: "application/json"}, nil
}

// defaultCoverageDays is what the history panel shows when it is not told a period.
const defaultCoverageDays = 120

func (p *Pages) coverage(_ *http.Request, in *struct {
	From  *pytime.Date `query:"from"`
	To    *pytime.Date `query:"to"`
	Label *string      `query:"label"`
}) (any, error) {
	service, err := p.downloads()
	if err != nil {
		return nil, err
	}
	last := pytime.DateOf(p.now().UTC())
	if in.To != nil {
		last = *in.To
	}
	first := last.Add(1 - defaultCoverageDays)
	if in.From != nil {
		first = *in.From
	}
	return service.Coverage(first, last, text(in.Label))
}

func text(given *string) string {
	if given == nil {
		return ""
	}
	return *given
}

func (p *Pages) fetch(_ *http.Request, in *struct {
	Body struct {
		From  pytime.Date `json:"from"`
		To    pytime.Date `json:"to"`
		Label *string     `json:"label"`
	} `body:"json"`
}) (any, error) {
	service, err := p.downloads()
	if err != nil {
		return nil, err
	}
	return service.Start(in.Body.From, in.Body.To, false, text(in.Body.Label))
}

func (p *Pages) stopFetch(*http.Request, *nothing) (any, error) {
	service, err := p.downloads()
	if err != nil {
		return nil, err
	}
	return service.Stop()
}

func (p *Pages) keep(_ *http.Request, in *struct {
	Body struct {
		Enabled bool   `json:"enabled"`
		Days    int64  `json:"days" default:"120" ge:"1"`
		Retain  *int64 `json:"retain_days" ge:"0"`
	} `body:"json"`
}) (any, error) {
	service, err := p.downloads()
	if err != nil {
		return nil, err
	}
	var retain *int
	if in.Body.Retain != nil {
		days := int(min(*in.Body.Retain, math.MaxInt32))
		retain = &days
	}
	return service.SetKeep(in.Body.Enabled, int(min(in.Body.Days, math.MaxInt32)), retain)
}
