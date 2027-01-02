package prices

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	turbos "github.com/IOITI/wata/internal/turbo"
)

const (
	// firstAsked is after how many turbos without a bid and an ask the others are not asked about.
	firstAsked = 4
	// mostSamples is how many minutes Saxo gives at most in an answer.
	mostSamples = 1200
	// firstSamples is how many are asked for from the first one on: enough to see that they come.
	firstSamples = 60
	// eachWay is how many turbos of a direction are compared on a day.
	eachWay = 3
	// mostShift is how many minutes the two clocks are looked for apart.
	mostShift = 2
)

// bidAndAsk is the field set that gives the two prices of a turbo.
const bidAndAsk = "BidAsk"

// chart is what Saxo gives of an instrument's past prices.
type chart struct {
	refused string // in its words, when it gives none

	rows    bars.Rows // its minutes, whatever prices they have
	both    int       // those with a bid and an ask at their close
	single  int       // those with one price alone
	under   int       // those whose ask is under their bid
	fields  []string  // the names of what a minute has
	since   time.Time // the first minute Saxo says it has: no time when it does not say
	delayed any       // by how many minutes, as Saxo says it
	version any       // of the data, which changes when Saxo corrects it
}

func chartIn(answer *pyjson.Object, refused string) *chart {
	info, samples := answer.In("ChartInfo"), answer.Objects("Data")
	c := &chart{refused: refused, delayed: info.Get("DelayedByMinutes"), version: answer.Get("DataVersion")}
	c.since, _ = momentOf(info.Get("FirstSampleTime"))
	for _, one := range samples[:min(len(samples), mostSamples)] {
		at, is := momentOf(one.Get("Time"))
		if !is {
			continue
		}
		price := func(name string) float64 {
			if number, is := pyjson.Number(one.Get(name)); is && number > 0 && !math.IsInf(number, 1) {
				return number
			}
			return bars.Missing() // a price of zero too: it would say that there is one
		}
		side := func(of string) bars.OHLC {
			return bars.OHLC{Open: price("Open" + of), High: price("High" + of), Low: price("Low" + of), Close: price("Close" + of)}
		}
		bid, ask := side("Bid"), side("Ask")
		c.rows.Add(at.Truncate(time.Minute).Unix(), bid, ask, 0)
		switch {
		case !bars.IsMissing(bid.Close) && !bars.IsMissing(ask.Close):
			c.both++
			if ask.Close < bid.Close {
				c.under++
			}
		case !bars.IsMissing(price("Close")):
			c.single++
		}
		for name := range one.Keys() {
			c.fields = append(c.fields, name)
		}
		c.fields = eachOnce(c.fields)
	}
	return c
}

// momentOf reads a time as Saxo writes it, in UTC: 2026-12-30T20:59:00.0000000Z.
func momentOf(value any) (time.Time, bool) {
	text, _ := value.(string)
	at, _, err := pytime.Parse(text)
	return at, err == nil
}

// begin and end are its first and its last minute: no time when it has none.
func (c *chart) begin() time.Time {
	if c.rows.Len() == 0 {
		return time.Time{}
	}
	return time.Unix(slices.Min(c.rows.Start), 0)
}

func (c *chart) end() time.Time {
	if c.rows.Len() == 0 {
		return time.Time{}
	}
	return time.Unix(slices.Max(c.rows.Start), 0)
}

// minutes asks for so many minutes of an instrument: those up to a moment (UpTo), or from it on (From).
func (h *historian) minutes(ctx context.Context, uic int64, assetType, mode string, at time.Time, count int, fields string) (*chart, error) {
	answer, refused, err := h.ask(ctx, h.saxo.Charts, pyjson.Obj(
		"Uic", uic, "AssetType", assetType, "Horizon", 1, "Mode", mode, "Time", at.UTC().Format("2006-01-02T15:04:05Z"), "Count", count,
		"FieldGroups", "ChartInfo,Data,DisplayAndFormat", "ChartSampleFieldSet", fields,
	))
	if err != nil {
		return nil, err
	}
	return chartIn(answer, refused), nil
}

// charts asks for the last minutes of each turbo, then for its first ones. When the first few have no bid and ask, it asks
// about one of each other type and no more: there would be nothing to test a strategy on.
func (h *historian) charts(ctx context.Context, told *findings) (err error) {
	types := map[string]bool{}
	for i, one := range told.turbos {
		if i >= firstAsked && types[one.AssetType] && !told.priced() {
			continue
		}
		types[one.AssetType] = true
		if one.newest, err = h.minutes(ctx, one.UIC, one.AssetType, "UpTo", h.now, mostSamples, bidAndAsk); err != nil {
			return err
		}
		if i == 0 { // what the other field sets add is asked once
			for _, set := range []string{"Default", "LastTraded"} {
				other, err := h.minutes(ctx, one.UIC, one.AssetType, "UpTo", h.now, firstSamples, set)
				if err != nil {
					return err
				}
				told.sets = append(told.sets, fieldSet{set, other})
			}
		}
		from := one.newest.since
		switch {
		case one.newest.refused != "":
			continue
		case !from.IsZero():
		case one.newest.rows.Len() > 0:
			from = h.now.AddDate(-2, 0, 0)
		default: // it had prices then
			from = one.first.At(8, 0, 0, paris)
		}
		if one.oldest, err = h.minutes(ctx, one.UIC, one.AssetType, "From", from, firstSamples, bidAndAsk); err != nil {
			return err
		}
	}
	return h.describe(ctx, told)
}

// describe asks whether Saxo still says how each turbo is traded.
func (h *historian) describe(ctx context.Context, told *findings) error {
	numbers := make([]string, len(told.turbos))
	for i, one := range told.turbos {
		numbers[i] = strconv.FormatInt(one.UIC, 10)
	}
	answer, refused, err := h.ask(ctx, h.saxo.InstrumentsDetails, pyjson.Obj("Uics", strings.Join(numbers, ","), "$top", len(numbers)))
	if err != nil {
		return err
	}
	told.detailsRefused, told.details = refused, answer.Objects("Data")
	for _, one := range told.turbos {
		one.described = told.detailsOf(one) != nil
	}
	return nil
}

// beside is a day of a turbo as Saxo gives it and as WATA recorded it, minute by minute.
type beside struct {
	*followed

	day                pytime.Date
	refused            string
	theirs, ours, both int // minutes: Saxo's, WATA's, and those that both have
	quiet              int // those WATA alone has, in which no new quote came
	// How far apart they stand, in percent: where the bid ends each minute, where the ask begins it, the bid's highest and its
	// lowest. In cents for the first again.
	bids, asks, highs, lows, cents *spread
	theirCost, ourCost             *spread // from the bid to the ask, in percent of the ask
	shift                          *shift  // nil when too few minutes say so
}

// shift is how many minutes later than WATA's Saxo's are the nearest to them, and how far apart the bids are on average then,
// and at the same minute, in percent.
type shift struct {
	minutes      int
	then, atOnce float64
}

// compare puts some turbos of each day beside what WATA recorded of them: of those whose fate leaves them a past at Saxo.
func (h *historian) compare(ctx context.Context, days []pytime.Date, told *findings) error {
	among := slices.DeleteFunc(slices.Clone(told.all), func(one *followed) bool {
		return !slices.ContainsFunc(told.turbos, func(s *subject) bool { return s.fate == one.fate && s.priced() })
	})
	for _, day := range days {
		from, until := day.At(8, 0, 0, paris), day.At(22, 0, 0, paris)
		chosen, err := h.inRange(ctx, among, from, until)
		if err != nil {
			return err
		}
		if len(chosen) == 0 {
			told.empty = append(told.empty, day)
		}
		for _, one := range chosen {
			rows, err := h.wata.RecorderBars(ctx, one.ID, from, until)
			if err != nil {
				return err
			}
			minutes := int(until.Sub(from).Minutes())
			ours, err := bars.Join(rows, 60, minutes)
			if err != nil {
				return err
			}
			theirs, err := h.minutes(ctx, one.UIC, one.AssetType, "From", from, minutes, bidAndAsk)
			if err != nil {
				return err
			}
			told.beside = append(told.beside, besideOf(one, day, theirs, ours, until))
		}
	}
	return nil
}

// inRange are the turbos compared on a day: a few each way, whose bid was the longest at a price the trader buys at.
func (h *historian) inRange(ctx context.Context, among []*followed, from, until time.Time) ([]*followed, error) {
	long := map[int64]int{}
	if err := h.wata.EachPriceBar(ctx, from, until, func(bar *postgres.PriceBar) {
		if h.least <= bar.BidClose && bar.BidClose <= h.most {
			long[bar.Instrument]++
		}
	}); err != nil {
		return nil, err
	}
	var chosen []*followed
	for _, direction := range turbos.Directions {
		mine := slices.DeleteFunc(slices.Clone(among), func(one *followed) bool { return one.Direction != string(direction) || long[one.ID] == 0 })
		slices.SortStableFunc(mine, func(a, b *followed) int { return cmp.Compare(long[b.ID], long[a.ID]) })
		chosen = append(chosen, mine[:min(len(mine), eachWay)]...)
	}
	return chosen, nil
}

func besideOf(one *followed, day pytime.Date, theirs *chart, ours bars.Rows, until time.Time) *beside {
	b := &beside{followed: one, day: day, refused: theirs.refused, ours: ours.Len()}
	at := map[int64]int{}
	for i, start := range theirs.rows.Start {
		if start < until.Unix() {
			at[start] = i
		}
	}
	b.theirs = len(at)
	var bids, asks, highs, lows, cents, theirCost, ourCost []float64
	percent := func(into *[]float64, one, of float64) {
		if !bars.IsMissing(one) && !bars.IsMissing(of) && of > 0 {
			*into = append(*into, math.Abs(one-of)/of*100)
		}
	}
	for i, start := range ours.Start {
		place, is := at[start]
		if !is {
			if ours.Updates[i] == 0 {
				b.quiet++
			}
			continue
		}
		b.both++
		bid, ask := theirs.rows.Bid.At(place), theirs.rows.Ask.At(place)
		ourBid, ourAsk := ours.Bid.At(i), ours.Ask.At(i)
		percent(&bids, bid.Close, ourBid.Close)
		percent(&asks, ask.Open, ourAsk.Open)
		percent(&highs, bid.High, ourBid.High)
		percent(&lows, bid.Low, ourBid.Low)
		if !bars.IsMissing(bid.Close) && !bars.IsMissing(ourBid.Close) {
			cents = append(cents, math.Abs(bid.Close-ourBid.Close)*100)
		}
		percent(&theirCost, bid.Close, ask.Close)
		percent(&ourCost, ourBid.Close, ourAsk.Close)
	}
	b.bids, b.asks, b.highs, b.lows = spreadOf(bids, 3), spreadOf(asks, 3), spreadOf(highs, 3), spreadOf(lows, 3)
	b.cents, b.theirCost, b.ourCost = spreadOf(cents, 2), spreadOf(theirCost, 3), spreadOf(ourCost, 3)
	// distance is how far apart the bids are when Saxo's are read some minutes later.
	distance := func(later int) (mean float64, enough bool) {
		var apart []float64
		for i, start := range ours.Start {
			if place, is := at[start+int64(later)*60]; is {
				percent(&apart, theirs.rows.Bid.Close[place], ours.Bid.Close[i])
			}
		}
		if len(apart) < leastOverlap {
			return 0, false
		}
		return pynum.Sum(apart) / float64(len(apart)), true
	}
	atOnce, enough := distance(0)
	if !enough {
		return b
	}
	b.shift = &shift{0, atOnce, atOnce}
	for later := -mostShift; later <= mostShift; later++ {
		if mean, enough := distance(later); enough && mean < b.shift.then {
			b.shift.minutes, b.shift.then = later, mean
		}
	}
	return b
}
