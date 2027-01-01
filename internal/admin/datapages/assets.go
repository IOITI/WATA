package datapages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/prices"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

const (
	// seriesPage is how many ten-second bars are read at a time from the database, to build range bars or statistics.
	seriesPage = 20_000
	// builtRangeBars are the range bars built at most for an answer that keeps only the newest of them, or those after a
	// moment.
	builtRangeBars = 10 * bars.MostBars
	// signalLimit is how many signals go on a chart.
	signalLimit = 500
)

var barColumns = []string{"t", "bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates"}

// ── the list and one asset ──

var seenWindows = []string{"all", "30d", "7d", "today"}

func lastSeen(asset *pyjson.Object) float64 {
	at, _ := whole(asset.Get("last_t"))
	return float64(at)
}

func (p *Pages) refresh() (*history.Recorder, time.Duration) {
	if settings := p.recorder(); settings != nil {
		return settings, settings.RefreshEvery
	}
	return nil, 300 * time.Second
}

func with(asset *pyjson.Object, status string) *pyjson.Object { return asset.Set("status", status) }

func (p *Pages) assets(r *http.Request, in *struct {
	Seen string `query:"seen" default:"all"`
}) (any, error) {
	ctx := r.Context()
	window, known := providers.SeenWindows[in.Seen]
	if !known {
		return nil, refuse.Invalidf("Seen must be one of %s", strings.Join(seenWindows, ", "))
	}
	var since *time.Time
	if window >= 0 {
		start, _ := p.bounds(p.today().Add(-window), p.today())
		since = &start
	}
	_, refresh := p.refresh()
	now := p.now()
	q := p.queries()
	var saxoError any
	var recorded, streamed []*pyjson.Object
	var state *pyjson.Object
	read, err := q.priceAssets(ctx, providers.MostAssets+1, since, nil)
	if err == nil {
		recorded = read
		if read, err = q.capitalAssets(ctx, nil); err == nil {
			streamed = read
			state, err = p.feedState(ctx)
		}
	}
	if err != nil {
		if !postgres.Failed(err) {
			return nil, err
		}
		saxoError = "The database is unavailable: the assets recorded from Saxo and Capital.com cannot be listed"
	}
	recent := func(asset *pyjson.Object) bool { return since == nil || lastSeen(asset) >= float64(since.Unix()) }
	items := []any{}
	// Capital.com's instruments are indexes followed live: listed first, as the recorder's index is.
	feed := sign(state)
	for _, row := range streamed {
		if asset := providers.CapitalAsset(row); recent(asset) {
			items = append(items, with(asset, providers.CapitalStatus(asset, feed, now)))
		}
	}
	for _, row := range recorded[:min(len(recorded), providers.MostAssets)] {
		items = append(items, with(providers.SaxoAsset(row), providers.SaxoStatus(row, now, refresh)))
	}
	downloaded, err := p.historyAssets()
	if err != nil {
		return nil, err
	}
	for _, asset := range downloaded {
		if recent(asset) {
			items = append(items, asset)
		}
	}
	return pyjson.Obj("timezone", p.Zone.String(), "seen", in.Seen, "items", items,
		"truncated", len(recorded) > providers.MostAssets, "max", providers.MostAssets, "saxo_error", saxoError), nil
}

type assetAddress struct {
	Provider string `path:"provider"`
	Key      string `path:"key"`
}

func maxDays(chart, ranged, statistics, availability, gaps int) *pyjson.Object {
	return pyjson.Obj("chart", chart, "range", ranged, "statistics", statistics, "availability", availability, "gaps", gaps)
}

func (p *Pages) asset(r *http.Request, in *struct {
	assetAddress
	days
}) (any, error) {
	ctx := r.Context()
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	var asset, recording, longest *pyjson.Object
	var first, last, index any
	switch provider {
	case providers.Saxo:
		id, err := providers.SaxoID(in.Key)
		if err != nil {
			return nil, err
		}
		q := p.queries()
		found, err := q.priceAssets(ctx, 1, nil, &id)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			return nil, refuse.NotFoundf("No recorded instrument %s with a bar left", pytext.Repr(in.Key))
		}
		row := found[0]
		settings, refresh := p.refresh()
		asset = providers.SaxoAsset(row)
		with(asset, providers.SaxoStatus(row, p.now(), refresh))
		first, last = p.dayOf(asset.Get("first_t")), p.dayOf(asset.Get("last_t"))
		if indice := asset.Get("indice"); asset.Get("role") == "turbo" && pyjson.Truthy(indice) {
			day, _ := last.(string)
			from, err := pytime.ParseDate(day)
			if err != nil {
				return nil, err
			}
			if in.From != nil {
				from = *in.From
			}
			to := from
			if in.To != nil {
				to = *in.To
			}
			if to.Before(from) {
				to = from
			}
			start, end := p.bounds(from, to)
			recorded, err := q.priceIndexOf(ctx, indice, start, end)
			if err != nil {
				return nil, err
			}
			if recorded != nil {
				index = providers.SaxoAsset(recorded)
			}
		}
		var months, volume, every any
		if settings != nil {
			months, volume, every = settings.MonthsKept, settings.RecordsVolume, int(settings.RefreshEvery/time.Second)
		}
		recording = pyjson.Obj("first_seen_at", row.Get("first_seen_at"), "last_seen_at", row.Get("last_seen_at"),
			"retention_months", months, "record_volume", volume, "refresh_interval_seconds", every)
		longest = maxDays(bars.MostDays, bars.MostRangeDays, providers.StatisticsMostDays, bars.MostAvailabilityDays, bars.MostGapDays)
	case providers.Capital:
		return p.capitalAssetDetails(ctx, in.Key)
	default:
		if asset, err = p.historyAsset(in.Key); err != nil {
			return nil, err
		}
		files := p.History
		// Its days are those of its files, not those of its first and last bars.
		first, last = asset.Get("first_day"), asset.Get("last_day")
		label, _ := asset.Get("key").(string)
		kept := files.Days(label)
		var from, to any
		if len(kept) > 0 {
			from, to = kept[0].String(), kept[len(kept)-1].String()
		}
		_, fetchable := files.SymbolOf(label)
		recording = pyjson.Obj("symbol", asset.Get("symbol"), "label", label, "fetchable", fetchable, "days", len(kept),
			"first_file", from, "last_file", to, "bytes", files.Size(label), "location", providers.Dukascopy+"/bars/"+label,
			"source", dukascopySource, "price_scale", dukascopyScale)
		longest = maxDays(historyMostDays, min(bars.MostRangeDays, historyMostDays), providers.StatisticsMostDays, 0, 0)
	}
	return pyjson.Obj("asset", asset, "timezone", p.Zone.String(), "first_day", first, "last_day", last, "index", index,
		"recording", recording, "max_days", longest), nil
}

// ── bars of time ──

// missing keeps what is not there as null.
func missing(value *float64) any {
	if value == nil {
		return nil
	}
	return cell(*value)
}

func cell(value float64) any {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return value
}

// joinedRows are the bars of the files, as the pages are given them.
func joinedRows(rows bars.Rows) []any {
	said := make([]any, rows.Len())
	for i := range said {
		bid, ask := rows.Bid.At(i), rows.Ask.At(i)
		said[i] = []any{rows.Start[i], cell(bid.Open), cell(bid.High), cell(bid.Low), cell(bid.Close),
			cell(ask.Open), cell(ask.High), cell(ask.Low), cell(ask.Close), rows.Updates[i]}
	}
	return said
}

func tableRows(rows []barRow) []any {
	said := make([]any, len(rows))
	for i, r := range rows {
		said[i] = []any{r.T, missing(r.BidOpen), missing(r.BidHigh), missing(r.BidLow), missing(r.BidClose),
			missing(r.AskOpen), missing(r.AskHigh), missing(r.AskLow), missing(r.AskClose), r.Updates}
	}
	return said
}

func (p *Pages) bars(r *http.Request, in *struct {
	assetAddress
	days
	Interval int64  `query:"interval" default:"10"`
	After    *int64 `query:"after" ge:"0"`
}) (any, error) {
	if !bars.Served(in.Interval) {
		return nil, web.Refuse(http.StatusUnprocessableEntity, fmt.Sprintf("The interval is a whole number of seconds from %d to %d",
			bars.Seconds, bars.LongestInterval))
	}
	if in.Provider == providers.Dukascopy {
		if _, err := p.history(); err != nil {
			return nil, err
		}
	}
	return p.barsAfter(r.Context(), in.Provider, in.Key, in.From, in.To, in.After, in.Interval, bars.MostBars)
}

// BarsOf are the bars of an asset over whole days, of an interval that is served, as the pages are given them.
func (p *Pages) BarsOf(ctx context.Context, provider, key string, from, to *pytime.Date, interval int64) (*pyjson.Object, error) {
	return p.BarsWithin(ctx, provider, key, from, to, interval, bars.MostBars)
}

// RecordedAssets are the instruments the price recorder kept, the last quoted first, so many at most, as their rows.
func (p *Pages) RecordedAssets(ctx context.Context, most int) ([]*pyjson.Object, error) {
	return p.queries().priceAssets(ctx, most, nil, nil)
}

// CapitalAssets are the instruments of the Capital.com feed, as their rows.
func (p *Pages) CapitalAssets(ctx context.Context) ([]*pyjson.Object, error) {
	return p.queries().capitalAssets(ctx, nil)
}

// BarsWithin is BarsOf with a limit of its own: more bars than most are refused.
func (p *Pages) BarsWithin(ctx context.Context, provider, key string, from, to *pytime.Date, interval int64, most int) (*pyjson.Object, error) {
	return p.barsAfter(ctx, provider, key, from, to, nil, interval, most)
}

// barsAfter is BarsWithin from a moment of the period on, where one is given: from the whole bar that holds it, so that
// what follows a position reads what came since it was bought, not its whole day at each look.
func (p *Pages) barsAfter(ctx context.Context, provider, key string, from, to *pytime.Date, after *int64, interval int64, most int) (*pyjson.Object, error) {
	provider, err := providers.Checked(provider)
	if err != nil {
		return nil, err
	}
	asked, err := p.period(days{from, to})
	if err != nil {
		return nil, err
	}
	if err := asked.historyWithin(provider); err != nil {
		return nil, err
	}
	instrument, err := p.instrumentAsset(ctx, provider, key)
	if err != nil {
		return nil, err
	}
	start := asked.start
	if after != nil {
		if moment := time.Unix(*after/interval*interval, 0).UTC(); moment.After(start) {
			start = moment
		}
	}
	// One more than the limit: enough to know that there is more, without reading it.
	var rows []any
	var through any
	if provider == providers.Dukascopy {
		if p.History == nil {
			return nil, refuse.NotPossiblef("The Dukascopy history is not available")
		}
		label, _ := instrument.Get("key").(string)
		read, err := p.History.Rows(label, start, asked.end)
		if err != nil {
			return nil, err
		}
		joined, err := bars.Join(read, interval, most+1)
		if err != nil {
			return nil, err
		}
		rows = joinedRows(joined)
	} else {
		read, err := p.queries().chartBars(ctx, provider, instrument.Get("id"), start, asked.end, interval, most+1)
		if err != nil {
			return nil, err
		}
		if provider == providers.Capital && len(read) > 0 {
			through = read[len(read)-1].Through
		}
		rows = tableRows(read)
	}
	if len(rows) > most {
		return nil, refuse.Invalidf("More than %d bars in this period at %d seconds: choose a longer interval or a shorter period",
			most, interval)
	}
	// The rows are written last, as the Python writes them.
	return pyjson.Obj("instrument", instrument, "from", asked.first, "to", asked.last, "timezone", p.Zone.String(),
		"interval", interval, "columns", barColumns, "through", through, "bars", rows), nil
}

// ── range bars ──

// series are the ten-second bars of one side, in columns.
type series struct {
	times   []int64
	prices  bars.Prices
	updates []int64
}

func (s *series) add(moment int64, open, high, low, last float64, updates int64) {
	s.times = append(s.times, moment)
	s.prices.Open, s.prices.High = append(s.prices.Open, open), append(s.prices.High, high)
	s.prices.Low, s.prices.Close = append(s.prices.Low, low), append(s.prices.Close, last)
	s.updates = append(s.updates, updates)
}

const tooManyRows = "Too many recorded bars in this period to read them all: choose a shorter one"

func (p *Pages) tableSeries(ctx context.Context, provider string, id any, start, end time.Time, side bars.Side) (*series, error) {
	found := &series{}
	for from := start; ; {
		rows, err := p.queries().series(ctx, provider, id, from, end, side, seriesPage)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			var updates int64
			if r.Updates != nil {
				updates = *r.Updates
			}
			found.add(r.T, number(r.Open), number(r.High), number(r.Low), number(r.Close), updates)
		}
		if len(found.times) > bars.MostRangeRows {
			return nil, refuse.Invalidf(tooManyRows)
		}
		if len(rows) < seriesPage {
			return found, nil
		}
		from = time.Unix(found.times[len(found.times)-1]+1, 0).UTC()
	}
}

func (p *Pages) fileSeries(label string, start, end time.Time, side bars.Side) (*series, error) {
	rows, err := p.History.Rows(label, start, end)
	if err != nil {
		return nil, err
	}
	found := &series{}
	prices := rows.Of(side)
	for i, moment := range rows.Start {
		if one := prices.At(i); !bars.IsMissing(one.Open) {
			found.add(moment, one.Open, one.High, one.Low, one.Close, rows.Updates[i])
		}
	}
	if len(found.times) > bars.MostRangeRows {
		return nil, refuse.Invalidf(tooManyRows)
	}
	return found, nil
}

func (p *Pages) rangeBars(r *http.Request, in *struct {
	assetAddress
	days
	Side   string   `query:"side" default:"bid"`
	Size   *float64 `query:"size" gt:"0"`
	Ticks  *int64   `query:"ticks" ge:"1"`
	Under  *int64   `query:"under" ge:"1"`
	After  *int64   `query:"after" ge:"0"`
	Newest bool     `query:"newest" default:"false"`
}) (any, error) {
	ctx := r.Context()
	if in.Side != "bid" && in.Side != "ask" {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The side must be one of bid, ask")
	}
	side := bars.BidSide
	if in.Side == "ask" {
		side = bars.AskSide
	}
	if in.Size != nil && in.Ticks != nil {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "Give the range as a size or as ticks, not both")
	}
	if in.Size != nil && math.IsInf(*in.Size, 0) { // a failure of Python's
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The range's size must be a number of points")
	}
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	asked, err := p.period(in.days)
	if err != nil {
		return nil, err
	}
	if err := asked.atMost(bars.MostRangeDays, fmt.Sprintf("Range bars are built for periods of %d days at most", bars.MostRangeDays)); err != nil {
		return nil, err
	}
	if err := asked.historyWithin(provider); err != nil {
		return nil, err
	}
	instrument, err := p.instrumentAsset(ctx, provider, in.Key)
	if err != nil {
		return nil, err
	}
	var under *pyjson.Object
	var found, index *series
	switch provider {
	case providers.Saxo:
		if in.Under != nil {
			if under, err = p.saxoInstrument(ctx, strconv.FormatInt(*in.Under, 10)); err != nil {
				return nil, err
			}
		}
		if found, err = p.tableSeries(ctx, provider, instrument.Get("id"), asked.start, asked.end, side); err != nil {
			return nil, err
		}
		if under != nil {
			// The index has no spread to speak of: its bid is the level.
			if index, err = p.tableSeries(ctx, provider, under.Get("id"), asked.start, asked.end, bars.BidSide); err != nil {
				return nil, err
			}
		}
	case providers.Capital:
		if found, err = p.tableSeries(ctx, provider, instrument.Get("id"), asked.start, asked.end, side); err != nil {
			return nil, err
		}
	default:
		label, _ := instrument.Get("key").(string)
		if found, err = p.fileSeries(label, asked.start, asked.end, side); err != nil {
			return nil, err
		}
	}
	return p.rangeAnswer(rangeAsked{
		instrument: instrument, under: under, series: found, index: index, provider: provider, side: in.Side,
		first: asked.first, last: asked.last, size: in.Size, ticks: in.Ticks, after: in.After, newest: in.Newest,
	})
}

type rangeAsked struct {
	instrument, under *pyjson.Object
	series, index     *series
	provider, side    string
	first, last       pytime.Date
	size              *float64
	ticks, after      *int64
	newest            bool
}

// rangeAnswer is the answer of the range bars from the series read.
func (p *Pages) rangeAnswer(asked rangeAsked) (*pyjson.Object, error) {
	s := asked.series
	decimals := bars.Decimals(bars.LeastDecimals, s.prices.Open, s.prices.High, s.prices.Low, s.prices.Close)
	tick := bars.Tick(decimals)
	scale := pynum.Pow(10, float64(decimals))
	size := asked.size
	if asked.ticks != nil {
		step := decimals
		if asked.provider == providers.Capital {
			if own, is := whole(asked.instrument.Get("decimals")); is {
				step = int(min(own, int64(decimals)))
			}
		}
		points := float64(*asked.ticks) * pynum.Pow(10, float64(-step))
		size = &points
	}
	var ticks int64
	if size == nil {
		low, high := 0.0, 0.0
		if len(s.times) > 0 {
			low, high = slices.Min(s.prices.Low), slices.Max(s.prices.High)
		}
		ticks = bars.AutoRange(pynum.RoundInt(low*scale), pynum.RoundInt(high*scale))
	} else {
		steps := *size * scale
		if math.IsInf(steps, 0) {
			return nil, errors.New("cannot convert float infinity to integer")
		}
		ticks = math.MaxInt64
		if steps < float64(math.MaxInt64) {
			ticks = pynum.RoundInt(steps)
		}
		if ticks < 1 {
			return nil, refuse.Invalidf("The range is smaller than one step of these prices (%s)", strconv.FormatFloat(tick, 'f', decimals, 64))
		}
	}

	builtFrom, cut := asked.first, false
	var built []bars.ChartBar
	var err error
	if asked.newest {
		built, builtFrom, cut, err = p.newestBars(s, asked.first, asked.last, ticks, decimals)
	} else {
		// With "after", the whole period is built, whatever part of it is given: up to more than a chart shows.
		limit := bars.MostBars
		if asked.after != nil {
			limit = builtRangeBars
		}
		built, err = builtBars(s, 0, ticks, decimals, limit)
	}
	if err != nil {
		return nil, err
	}
	// Counted over all the bars built: ten seconds go to the first bar running at their start, which can be one left out.
	volumes := bars.Volumes(built, s.times, s.updates)
	first := 0
	if cut {
		first = len(built) - bars.MostBars
	}
	if asked.after != nil {
		at, _ := slices.BinarySearchFunc(built, *asked.after, func(bar bars.ChartBar, moment int64) int { return cmp.Compare(bar.Time, moment) })
		first = max(first, at)
	}
	built, volumes = built[first:], volumes[first:]

	var levels []float64
	if asked.index != nil {
		// A bar ends at the end of its last ten seconds: the index of those ten seconds is the one before it.
		moments := make([]int64, len(built))
		for i, bar := range built {
			moments[i] = bar.Ended - 1
		}
		levels = bars.SampleAt(asked.index.times, asked.index.prices.Close, moments)
	}
	rows := make([]any, len(built))
	for i, bar := range built {
		price := bar.Prices(decimals)
		var level any
		if levels != nil {
			level = cell(levels[i])
		}
		rows[i] = []any{bar.Time, price.Open, price.High, price.Low, price.Close, bar.Began, bar.Ended, bar.Complete,
			bar.AfterPause, level, volumes[i]}
	}
	return pyjson.Obj("instrument", asked.instrument, "under", pyjson.ObjectOrNull(asked.under), "from", builtFrom, "to", asked.last,
		"timezone", p.Zone.String(), "side", asked.side, "tick", tick, "decimals", decimals, "ticks", ticks,
		"size", pynum.Round(float64(ticks)*tick, decimals), "auto", size == nil, "cut", cut, "columns", bars.RangeColumns,
		"bars", rows), nil
}

// builtBars are the range bars of a series from its row begin, refused past limit of them.
func builtBars(s *series, begin int, ticks int64, decimals, limit int) ([]bars.ChartBar, error) {
	built, err := rangesFrom(s, begin, ticks, decimals, limit)
	if errors.Is(err, bars.ErrTooManyBars) {
		return nil, refuse.Invalidf("More than %d range bars in this period: choose a larger range or a shorter period", limit)
	}
	return built, err
}

func rangesFrom(s *series, begin int, ticks int64, decimals, limit int) ([]bars.ChartBar, error) {
	rows := bars.Rows{Start: s.times, Bid: s.prices, Ask: s.prices, Updates: s.updates}.Slice(begin, len(s.times))
	return bars.Ranges(rows.Start, rows.Bid, ticks, decimals, limit)
}

// newestBars are the bars of the earliest day of the period from which they are what a chart is given at most: the first
// day, else the next, and so on, the rows read once (where they start changes the bars). The last day alone making more,
// all of its bars, to be cut to the newest.
func (p *Pages) newestBars(s *series, first, last pytime.Date, ticks int64, decimals int) ([]bars.ChartBar, pytime.Date, bool, error) {
	for day := first; ; day = day.Add(1) {
		start, _ := p.bounds(day, day)
		begin, _ := slices.BinarySearch(s.times, start.Unix())
		if !day.Before(last) {
			built, err := builtBars(s, begin, ticks, decimals, builtRangeBars)
			return built, day, len(built) > bars.MostBars, err
		}
		built, err := rangesFrom(s, begin, ticks, decimals, bars.MostBars)
		if !errors.Is(err, bars.ErrTooManyBars) {
			return built, day, false, err
		}
	}
}

// ── what goes beside the prices ──

func (p *Pages) context(r *http.Request, in *struct {
	assetAddress
	days
}) (any, error) {
	ctx := r.Context()
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	asked, err := p.period(in.days)
	if err != nil {
		return nil, err
	}
	instrument, err := p.instrumentAsset(ctx, provider, in.Key)
	if err != nil {
		return nil, err
	}
	trades, err := p.trades(ctx, provider, instrument, asked)
	if err != nil {
		return nil, err
	}
	journal, err := p.Book.Journal(ctx, book.Days{From: &asked.first, To: &asked.last}, signalLimit)
	if err != nil {
		if provider != providers.Dukascopy || !postgres.Failed(err) {
			return nil, err
		}
		journal = nil
	}
	signals := signalsOf(journal, instrument.Get("indice"))

	var gaps, volume any
	switch provider {
	case providers.Saxo:
		if asked.last.Sub(asked.first) < bars.MostGapDays {
			settings, err := history.RecorderFrom(p.Config)
			if err != nil {
				return nil, err
			}
			coverage, err := p.queries().coverage(ctx, "price_recorder_coverage", asked.start, asked.end)
			if err != nil {
				return nil, err
			}
			gaps = stretches(bars.Gaps(coverage, asked.start.UTC(), asked.end.UTC(), p.now(), settings.TradingAt))
		}
		counted, err := p.queries().priceVolumeDays(ctx, instrument.Get("id"), asked.start, asked.end)
		if err != nil {
			return nil, err
		}
		volume = total(counted)
	case providers.Capital:
		if asked.last.Sub(asked.first) < bars.MostGapDays {
			trading, err := p.capitalTrading(ctx, []any{instrument.Get("epic")})
			if err != nil {
				return nil, err
			}
			coverage, err := p.queries().coverage(ctx, "capital_coverage", asked.start, asked.end)
			if err != nil {
				return nil, err
			}
			gaps = stretches(bars.Gaps(coverage, asked.start.UTC(), asked.end.UTC(), p.now(), trading))
		}
		counted, err := p.queries().capitalVolumeDays(ctx, instrument.Get("id"), asked.start, asked.end)
		if err != nil {
			return nil, err
		}
		volume = total(counted)
	}
	return pyjson.Obj("instrument", instrument, "trades", trades, "signals", signals, "gaps", gaps, "volume", volume), nil
}

// total is what was counted over some days, nil when nothing was.
func total(counted []dayVolume) any {
	if len(counted) == 0 {
		return nil
	}
	values := make([]float64, len(counted))
	for i, one := range counted {
		values[i] = one.volume
	}
	return pynum.Sum(values)
}

func (p *Pages) trades(ctx context.Context, provider string, instrument *pyjson.Object, asked period) ([]*pyjson.Object, error) {
	if provider == providers.Capital {
		// The positions of its indice: those its signals opened, or all of them while WATA trades it alone.
		indices, err := p.allowedIndices()
		if err != nil {
			return nil, err
		}
		indice := instrument.Get("indice")
		every := len(indices) == 1 && indice == any(indices[0])
		return p.Book.OpenedBy(ctx, indice, asked.start, asked.end, every)
	}
	var trades []*pyjson.Object
	var err error
	if instrument.Get("role") == "underlying" {
		trades, err = p.Book.OnTurbosOf(ctx, instrument.Get("indice"), asked.start, asked.end)
	} else {
		trades, err = p.Book.OnTurbo(ctx, instrument.Get("uic"), asked.start, asked.end)
	}
	// The turbos of the index the recorder followed; without the database, a history's chart is drawn without them.
	if err != nil && provider == providers.Dukascopy && postgres.Failed(err) {
		return []*pyjson.Object{}, nil
	}
	return trades, err
}

// ofEveryChart is a signal that names no indice (the scheduler's end-of-day close): it concerns every chart.
func ofEveryChart(indice any) bool { return indice == nil || indice == "" || indice == "n/a" }

// signalsOf are those of a chart's indice, oldest first, like the bars they are drawn on.
func signalsOf(journal []*pyjson.Object, indice any) []*pyjson.Object {
	signals := []*pyjson.Object{}
	for _, entry := range journal {
		if own := entry.Get("indice"); pyjson.Equal(own, indice) || ofEveryChart(own) {
			signals = append(signals, entry)
		}
	}
	slices.SortStableFunc(signals, func(a, b *pyjson.Object) int {
		first, _ := a.Get("decided_at").(time.Time)
		second, _ := b.Get("decided_at").(time.Time)
		return first.Compare(second)
	})
	return signals
}

// ── statistics ──

func (p *Pages) statistics(r *http.Request, in *struct {
	assetAddress
	days
}) (any, error) {
	ctx := r.Context()
	provider, err := providers.Checked(in.Provider)
	if err != nil {
		return nil, err
	}
	asked, err := p.period(in.days)
	if err != nil {
		return nil, err
	}
	if err := asked.atMost(providers.StatisticsMostDays,
		fmt.Sprintf("Statistics are worked out for periods of %d days at most", providers.StatisticsMostDays)); err != nil {
		return nil, err
	}
	instrument, err := p.instrumentAsset(ctx, provider, in.Key)
	if err != nil {
		return nil, err
	}
	// The recorder's index is quoted with one price: it has no spread to speak of.
	spread := provider != providers.Saxo || instrument.Get("role") != "underlying"
	// Capital.com's markets have hours of their own; Saxo's and Dukascopy's are read in WATA's trading hours.
	var trading func(time.Time) bool
	if provider == providers.Capital {
		if trading, err = p.capitalTrading(ctx, []any{instrument.Get("epic")}); err != nil {
			return nil, err
		}
	} else if settings := p.recorder(); settings != nil {
		trading = settings.TradingAt
	} else {
		trading = weekdayIn(p.Zone)
	}
	daily := prices.NewDaily(p.Zone, trading, spread)
	bySlot := prices.NewBySlot(p.Zone)
	feed := func(rows bars.Rows) {
		daily.Add(rows)
		if spread {
			bySlot.Add(rows)
		}
	}
	volumes := map[string]float64{}
	if provider == providers.Dukascopy {
		label, _ := instrument.Get("key").(string)
		rows, err := p.History.Rows(label, asked.start, asked.end)
		if err != nil {
			return nil, err
		}
		feed(rows)
	} else {
		id := instrument.Get("id")
		for from, read := asked.start, 0; ; {
			rows, err := p.queries().chartBars(ctx, provider, id, from, asked.end, bars.Seconds, seriesPage)
			if err != nil {
				return nil, err
			}
			if read += len(rows); read > bars.MostRangeRows {
				return nil, refuse.Invalidf(tooManyRows)
			}
			feed(columnsOf(rows))
			if len(rows) < seriesPage {
				break
			}
			from = time.Unix(rows[len(rows)-1].T+1, 0).UTC()
		}
		of := p.queries().priceVolumeDays
		if provider == providers.Capital {
			of = p.queries().capitalVolumeDays
		}
		counted, err := of(ctx, id, asked.start, asked.end)
		if err != nil {
			return nil, err
		}
		for _, one := range counted {
			volumes[one.day] = one.volume
		}
	}
	found := daily.Result()
	for _, day := range found {
		name, _ := day.Get("day").(string)
		var volume any
		if counted, is := volumes[name]; is {
			volume = counted
		}
		day.Set("volume", volume)
	}
	through := []*pyjson.Object{}
	if spread {
		through = bySlot.Result()
	}
	return pyjson.Obj("instrument", instrument, "from", asked.first, "to", asked.last, "timezone", p.Zone.String(),
		"spread", spread, "days", found, "spread_by_time", through), nil
}

// weekdayIn is the trading time of a recorder without settings: every weekday, all day.
func weekdayIn(zone *time.Location) func(time.Time) bool {
	return func(moment time.Time) bool {
		day := moment.In(zone).Weekday()
		return day != time.Saturday && day != time.Sunday
	}
}

func columnsOf(rows []barRow) bars.Rows {
	var found bars.Rows
	for _, r := range rows {
		found.Add(r.T, bars.OHLC{Open: number(r.BidOpen), High: number(r.BidHigh), Low: number(r.BidLow), Close: number(r.BidClose)},
			bars.OHLC{Open: number(r.AskOpen), High: number(r.AskHigh), Low: number(r.AskLow), Close: number(r.AskClose)}, r.Updates)
	}
	return found
}

// ── Capital.com's own volume ──

func (p *Pages) volume(r *http.Request, in *struct {
	assetAddress
	days
	Interval int64 `query:"interval" default:"60"`
}) (any, error) {
	ctx := r.Context()
	if provider, err := providers.Checked(in.Provider); err != nil {
		return nil, err
	} else if provider != providers.Capital {
		return nil, refuse.NotFoundf("Only Capital.com gives a volume of its own for its minutes")
	}
	if !slices.Contains(bars.Intervals, in.Interval) || in.Interval < 60 {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "Capital.com counts its volume by minute: choose bars of a minute or longer")
	}
	asked, err := p.period(in.days)
	if err != nil {
		return nil, err
	}
	instrument, err := p.capitalInstrument(ctx, in.Key)
	if err != nil {
		return nil, err
	}
	rows, err := p.queries().capitalVolume(ctx, instrument.Get("id"), asked.start, asked.end, in.Interval, bars.MostBars+1)
	if err != nil {
		return nil, err
	}
	if len(rows) > bars.MostBars {
		return nil, refuse.Invalidf("More than %d bars in this period at %d seconds", bars.MostBars, in.Interval)
	}
	return pyjson.Obj("instrument", instrument, "from", asked.first, "to", asked.last, "timezone", p.Zone.String(),
		"interval", in.Interval, "columns", []string{"t", "volume"}, "volume", rows), nil
}
