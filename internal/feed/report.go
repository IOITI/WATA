package feed

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// heard is a quote of the stream as the probe counts them, its moments in seconds.
type heard struct {
	bars.Quote
	received float64
	quoted   float64 // when Capital.com says it quoted, once timed
	timed    bool
	late     float64 // from then to its receipt, in milliseconds
}

func heardAt(at time.Time, q capital.Quote) heard {
	h := heard{Quote: bars.Quote{Bid: q.Bid, Ask: q.Ask}, received: seconds(at), timed: !q.Quoted.IsZero()}
	if h.timed {
		h.quoted = float64(q.Quoted.UnixMilli()) / 1000
		h.late = float64(h.received*1000) - float64(q.Quoted.UnixMilli())
	}
	return h
}

// at is when Capital.com says it quoted, or else when it was received: what its minutes are made of.
func (h heard) at() float64 {
	if h.timed {
		return h.quoted
	}
	return h.received
}

func (h heard) minute() time.Time {
	return pytime.FromTimestamp(h.at(), time.UTC).Truncate(time.Minute)
}

func inTime(a, b heard) int { return cmp.Compare(a.at(), b.at()) }

// minute is what was heard in one: its quotes, which are the updates of its bar, and how many of them changed the price.
type minute struct {
	bars.Bar[string]
	changes int
}

// minutesOf counts the quotes minute by minute, by Capital.com's time of each.
func minutesOf(quotes []heard) []minute {
	var minutes []minute
	inOrder := slices.SortedStableFunc(slices.Values(quotes), inTime)
	for i, quote := range inOrder {
		start := quote.minute().Unix()
		if n := len(minutes); n == 0 || minutes[n-1].Start != start {
			minutes = append(minutes, minute{Bar: bars.OpenOn("", start, quote.Quote)})
		}
		of := &minutes[len(minutes)-1]
		of.Take(quote.Quote)
		if i == 0 || !quote.Equal(inOrder[i-1].Quote) {
			of.changes++
		}
	}
	return minutes
}

// candlesOf are those of Capital.com, by the moment they begin at.
func candlesOf(candles []capital.Candle) map[int64]capital.Candle {
	by := make(map[int64]capital.Candle, len(candles))
	for _, one := range candles {
		by[one.At.UnixNano()] = one
	}
	return by
}

func (m minute) in(candles map[int64]capital.Candle) (its capital.Candle, there bool) {
	its, there = candles[time.Unix(m.Start, 0).UnixNano()]
	return its, there
}

// foundFor lists the markets that a search found.
func foundFor(term string, found []capital.Market) string {
	if len(found) == 0 {
		return "Nothing found for " + pytext.Repr(term) + "."
	}
	lines := []string{fmt.Sprintf("%d market(s) for %s:", len(found), pytext.Repr(term))}
	for _, one := range found {
		// Beside the parts of its description, or in one of them.
		either := func(name, within string) string {
			value := one.Said.Get(name)
			if !pyjson.Truthy(value) {
				value = partOf(one.Said, "instrument").Get(within)
			}
			return pytext.Str(value)
		}
		lines = append(lines, fmt.Sprintf("  %-16s %s  (%s, %s)", one.Epic, either("instrumentName", "name"), either("instrumentType", "type"), statusOf(one)))
	}
	return strings.Join(append(lines, "Name one with --epic to see its quotes, or in trade.config.capital_feed.instruments."), "\n")
}

func statusOf(m capital.Market) string {
	if m.Status == nil {
		return "None"
	}
	return *m.Status
}

func partOf(said *pyjson.Object, name string) *pyjson.Object {
	part, _ := said.Get(name).(*pyjson.Object)
	return part
}

// report is what was found of an instrument: its description, its stream, and its minutes.
func report(m capital.Market, stream string, quotes []heard, took float64, candles []capital.Candle) string {
	instrument, snapshot := partOf(m.Said, "instrument"), partOf(m.Said, "snapshot")
	said := func(part *pyjson.Object, name string) string { return pytext.Str(part.Get(name)) }
	lines := []string{
		fmt.Sprintf("%s: %s (%s, %s)", cmp.Or(m.Epic, "?"), said(instrument, "name"), said(instrument, "type"), said(instrument, "currency")),
		fmt.Sprintf("  market: %s, decimals: %s, delayed by: %s min, streamed: %s",
			statusOf(m), said(snapshot, "decimalPlacesFactor"), said(snapshot, "delayTime"), said(instrument, "streamingPricesAvailable")),
	}
	hours, are := instrument.Get("openingHours").(*pyjson.Object)
	if !are && !pyjson.Truthy(instrument.Get("openingHours")) {
		hours, are = pyjson.Obj(), true // it says none: every day is closed
	}
	if are {
		lines = append(lines, openingHours(hours)...)
	}
	aSecond := 0.0
	if took != 0 {
		aSecond = float64(len(quotes)) / took
	}
	lines = append(lines, "", "Stream: "+stream, fmt.Sprintf("  %d quote(s) in %s s (%s a second)", len(quotes), pynum.Fixed(took, 0), pynum.Fixed(aSecond, 1)))
	var late []float64
	for _, one := range quotes {
		if one.timed {
			late = append(late, one.late)
		}
	}
	if slices.Sort(late); len(late) > 0 {
		lines = append(lines, fmt.Sprintf(
			"  delay, Capital.com to here: median %s ms, 95%% under %s ms, worst %s ms (includes the difference between the two clocks)",
			pynum.Fixed(shareOf(late, 0.5), 0), pynum.Fixed(shareOf(late, 0.95), 0), pynum.Fixed(shareOf(late, 1), 0)))
	}
	if minutes, theirs := minutesOf(quotes), candlesOf(candles); len(minutes) > 0 {
		lines = append(lines, "", "minute (UTC)  quotes  changes  Capital.com volume   bid O/H/L/C here  |  Capital.com")
		for _, one := range minutes {
			lines = append(lines, one.beside(theirs))
		}
		lines = append(lines, "", "(the first and last minutes are only partly seen)", volumeVerdict(minutes, theirs))
	}
	return strings.Join(lines, "\n")
}

// openingHours lists the hours as Capital.com says them, day by day.
func openingHours(said *pyjson.Object) []string {
	lines := []string{"  opening hours (" + pytext.Str(said.Get("zone")) + "):"}
	for _, day := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
		spans, _ := said.Get(day).([]any)
		texts := make([]string, len(spans))
		for i, span := range spans {
			texts[i] = pytext.Str(span)
		}
		lines = append(lines, "    "+day+": "+cmp.Or(strings.Join(texts, ", "), "closed"))
	}
	if read, err := capital.ReadHours(said); read == nil || err != nil {
		lines = append(lines, "    (not in the form the feed reads: it will rely on the market state alone)")
	}
	return lines
}

// beside is a minute's line: what was heard of it, and what Capital.com says of it.
func (m minute) beside(candles map[int64]capital.Candle) string {
	volume, theirs := "-", "-"
	if its, there := m.in(candles); there {
		if theirs = prices(its.Bid); !bars.IsMissing(its.Volume) {
			volume = pynum.General(its.Volume, 6)
		}
	}
	return fmt.Sprintf("%s         %6d  %7d  %18s   %s  |  %s", time.Unix(m.Start, 0).UTC().Format("15:04"), m.Updates, m.changes, volume, prices(m.Bid), theirs)
}

func prices(of bars.OHLC) string {
	texts := make([]string, 0, 4)
	for _, price := range []float64{of.Open, of.High, of.Low, of.Close} {
		if bars.IsMissing(price) {
			texts = append(texts, "-")
			continue
		}
		texts = append(texts, pynum.Fixed(price, 2))
	}
	return strings.Join(texts, "/")
}

// volumeVerdict says what Capital.com's volume counts, by the whole minutes that both sides saw.
func volumeVerdict(minutes []minute, candles map[int64]capital.Candle) string {
	whole := minutes[:0]
	if len(minutes) > 2 {
		whole = minutes[1 : len(minutes)-1]
	}
	compared, asQuotes, asChanges := 0, 0, 0
	var ratios []float64
	for _, one := range whole {
		its, there := one.in(candles)
		if !there || bars.IsMissing(its.Volume) {
			continue
		}
		compared++
		if its.Volume == float64(one.Updates) {
			asQuotes++
		}
		if its.Volume == float64(one.changes) {
			asChanges++
		}
		ratios = append(ratios, its.Volume/float64(one.Updates))
	}
	if compared == 0 {
		return "No whole minute to compare with Capital.com's volume (run it longer, while the market is open)."
	}
	verdict := fmt.Sprintf("Capital.com's volume equals the quotes received in %d of %d whole minute(s), the changes of price in %d.", asQuotes, compared, asChanges)
	if asQuotes == 0 && asChanges == 0 {
		verdict += fmt.Sprintf("\nNeither: volume / quotes received is %s to %s.", pynum.Fixed(slices.Min(ratios), 2), pynum.Fixed(slices.Max(ratios), 2))
	}
	return verdict
}
