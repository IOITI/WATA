package bars

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// The questions hold their rows as lines of words, each figure as Python writes it and "-" for None: two rows are the
// same when their lines are.

// price is one as Python writes it, or none.
func price(word string) float64 {
	if word == "-" {
		return Missing()
	}
	x, err := strconv.ParseFloat(word, 64)
	if err != nil {
		panic(err)
	}
	return x
}

func whole(word string) int64 {
	n, err := strconv.ParseInt(word, 10, 64)
	if err != nil {
		panic(err)
	}
	return n
}

// lines are the words of each row of a table.
func lines(table string) [][]string {
	var rows [][]string
	for row := range strings.SplitSeq(table, ";") {
		if row != "" {
			rows = append(rows, strings.Fields(row))
		}
	}
	return rows
}

func ohlc(words []string) OHLC {
	return OHLC{price(words[0]), price(words[1]), price(words[2]), price(words[3])}
}

func rowsOf(table string) Rows {
	var rows Rows
	for _, words := range lines(table) {
		rows.Add(whole(words[0]), ohlc(words[1:5]), ohlc(words[5:9]), whole(words[9]))
	}
	return rows
}

// words writes figures as the questions do.
func words(values ...any) string {
	said := make([]string, len(values))
	for i, value := range values {
		switch v := value.(type) {
		case float64:
			said[i] = pynum.Repr(v)
			if IsMissing(v) {
				said[i] = "-"
			}
		case bool:
			said[i] = map[bool]string{false: "False", true: "True"}[v]
		default:
			said[i] = fmt.Sprint(v)
		}
	}
	return strings.Join(said, " ")
}

func (p OHLC) words() string { return words(p.Open, p.High, p.Low, p.Close) }

func table[T any](all []T, one func(T) string) string {
	said := make([]string, len(all))
	for i := range all {
		said[i] = one(all[i])
	}
	return strings.Join(said, ";")
}

func rowsSaid(rows Rows) string {
	said := make([]string, rows.Len())
	for i := range said {
		said[i] = words(rows.Start[i], rows.Bid.At(i).words(), rows.Ask.At(i).words(), rows.Updates[i])
	}
	return strings.Join(said, ";")
}

func candleSaid(c Candle) string { return words(c.OpenTime, c.OHLC.words(), c.Volume, c.CloseTime) }

func at(seconds reference.Float) time.Time {
	whole, fraction := math.Modf(float64(seconds))
	return time.Unix(int64(whole), int64(math.Round(fraction*1e9))).UTC()
}

func TestTheTenSecondBarsArePythons(t *testing.T) {
	type buckets struct {
		Count int      `json:"count"`
		Kept  []string `json:"kept"`
	}
	type event struct {
		Do      string          `json:"do"`
		Key     string          `json:"key"`
		At      reference.Float `json:"at"`
		Quote   string          `json:"quote"`
		Closed  *buckets        `json:"closed"`
		Quoted  string          `json:"quoted"`
		Skipped int             `json:"skipped"`
	}
	type question struct {
		Events []event         `json:"events"`
		Until  reference.Float `json:"until"`
		Last   *buckets        `json:"last"`
	}
	said := func(closed []Bucket[string]) *buckets {
		found := &buckets{Count: len(closed)}
		if len(closed) > 6 {
			closed = append(closed[:4:4], closed[len(closed)-2:]...)
		}
		for _, bucket := range closed {
			ok := map[bool]int{true: 1}[bucket.FeedOK]
			found.Kept = append(found.Kept, words(bucket.Start, ok, bucket.Instruments)+"|"+table(bucket.Bars, func(b Bar[string]) string {
				return words(b.Key, b.Start, b.Bid.words(), b.Ask.words(), b.Updates, b.DelayedMinutes)
			}))
		}
		return found
	}
	same := func(asked string, closed []Bucket[string], want *buckets) error {
		if got := said(closed); got.Count != want.Count || !slices.Equal(got.Kept, want.Kept) {
			return reference.Different(asked, *got, *want)
		}
		return nil
	}
	reference.Each(t, "builder", func(c question) error {
		var b Builder[string]
		for i, e := range c.Events {
			switch e.Do {
			case "quote":
				said := strings.Fields(e.Quote)
				b.Quoted(e.Key, Quote{price(said[0]), price(said[1]), int(whole(said[2]))}, at(e.At))
			case "unquoted":
				b.Unquoted(e.Key, at(e.At))
			case "forget":
				b.Forget(e.Key)
			case "retain":
				b.Retain(func(key string) bool { return strings.Contains(e.Key, key) })
			case "close":
				asked := fmt.Sprintf("event %d of %+v", i, c.Events)
				if err := same(asked, b.CloseUntil(at(e.At)), e.Closed); err != nil {
					return err
				}
				quoted := ""
				for _, key := range []string{"A", "B", "C", "D", "E"} {
					if b.HasQuote(key) {
						quoted += key
					}
				}
				if quoted != e.Quoted || b.Skipped() != e.Skipped {
					return reference.Different(asked, []any{quoted, b.Skipped()}, []any{e.Quoted, e.Skipped})
				}
			default:
				return errors.New("no such event: " + e.Do)
			}
		}
		return same(fmt.Sprintf("the end of %+v", c.Events), b.CloseUntil(at(c.Until)), c.Last)
	})
}

func TestTheQuotesReadAreThoseOfPython(t *testing.T) {
	type question struct {
		Row  string  `json:"row"`
		Want *string `json:"want"`
	}
	reference.Each(t, "quotes", func(c question) error {
		row, err := pyjson.UnmarshalString(c.Row)
		if err != nil {
			return err
		}
		quote, priced := ReadQuote(row.(*pyjson.Object))
		if priced != (c.Want != nil) {
			return reference.Different(c.Row, priced, c.Want != nil)
		}
		if got := words(quote.Bid, quote.Ask, quote.DelayedMinutes); priced && got != *c.Want {
			return reference.Different(c.Row, got, *c.Want)
		}
		return nil
	})
}

func TestTheCandlesOfAScriptArePythons(t *testing.T) {
	type page struct {
		Rows  string `json:"rows"`
		Until *int64 `json:"until"`
		Want  string `json:"want"`
	}
	type question struct {
		Seconds  int64  `json:"seconds"`
		Ticks    int64  `json:"ticks"`
		Decimals int    `json:"decimals"`
		Side     Side   `json:"side"`
		Pages    []page `json:"pages"`
	}
	reference.Each(t, "candles", func(c question) error {
		series, err := seriesOf(c.Seconds, c.Ticks, c.Decimals, c.Side)
		if err != nil {
			return err
		}
		for i, page := range c.Pages {
			var until int64
			if page.Until != nil {
				until = *page.Until
			}
			if got := table(series.Add(nil, rowsOf(page.Rows), until), candleSaid); got != page.Want {
				return reference.Different(fmt.Sprintf("page %d of %+v", i, c), got, page.Want)
			}
		}
		return nil
	})
}

func seriesOf(seconds, ticks int64, decimals int, side Side) (Series, error) {
	if seconds > 0 {
		return NewTimeBars(seconds, side)
	}
	return NewRangeBars(ticks, decimals, side)
}

func TestWhatPythonRefusesToMakeIsRefusedInItsWords(t *testing.T) {
	type outcome struct {
		Want  *string `json:"want"`
		Error string  `json:"error"`
	}
	type question struct {
		Side    Side    `json:"side"`
		Ticks   int64   `json:"ticks"`
		Time    outcome `json:"time"`
		Range   outcome `json:"range"`
		Builder outcome `json:"builder"`
	}
	said := func(err error) string {
		if err == nil {
			return ""
		}
		return "ValueError: " + err.Error()
	}
	reference.Each(t, "refused", func(c question) error {
		_, inTime := NewTimeBars(60, c.Side)
		_, inRange := NewRangeBars(c.Ticks, 2, c.Side)
		_, builder := NewRangeBuilder(c.Ticks)
		got, want := []string{said(inTime), said(inRange), said(builder)}, []string{c.Time.Error, c.Range.Error, c.Builder.Error}
		if !slices.Equal(got, want) {
			return reference.Different(fmt.Sprintf("%d ticks of %q", c.Ticks, c.Side), got, want)
		}
		return nil
	})
}

// longWalk makes the rows both languages count for themselves (long_walk in conformance/reference/bars.py).
func longWalk(count int, seed int64) Rows {
	var rows Rows
	price, state := int64(230_000), seed
	nobody := flat(Missing())
	for i := range int64(count) {
		state = (state*1_103_515_245 + 12_345) % 2_147_483_648
		opened := price
		price += (state>>8)%9 - 4
		rows.Add(1_791_792_000+10*i, OHLC{
			float64(opened) / 10, float64(max(opened, price)+state%3) / 10, float64(min(opened, price)-state%2) / 10, float64(price) / 10,
		}, nobody, state%5)
	}
	return rows
}

func TestAMonthOfBarsIsPythons(t *testing.T) {
	type made struct {
		Count  int    `json:"count"`
		Last   string `json:"last"`
		Digest string `json:"digest"`
	}
	type question struct {
		Rows  int   `json:"rows"`
		Seed  int64 `json:"seed"`
		Ticks int64 `json:"ticks"`
		Page  int   `json:"page"`
		Range made  `json:"range"`
		Time  made  `json:"time"`
	}
	reference.Each(t, "long", func(c question) error {
		rows := longWalk(c.Rows, c.Seed)
		for _, one := range []struct {
			seconds, ticks int64
			want           made
		}{{0, c.Ticks, c.Range}, {45, 0, c.Time}} {
			series, err := seriesOf(one.seconds, one.ticks, 1, BidSide)
			if err != nil {
				return err
			}
			var candles []Candle
			for from := 0; from < rows.Len(); from += c.Page {
				candles = series.Add(candles, rows.Slice(from, min(from+c.Page, rows.Len())), 0)
			}
			digest := sha256.Sum256([]byte(table(candles, candleSaid)))
			got := made{Count: len(candles), Digest: hex.EncodeToString(digest[:])}
			if len(candles) > 0 {
				got.Last = candleSaid(candles[len(candles)-1])
			}
			if got != one.want {
				return reference.Different(fmt.Sprintf("%+v", c), got, one.want)
			}
		}
		return nil
	})
}

func rangeSaid(b RangeBar) string {
	return words(b.Open, b.High, b.Low, b.Close, b.Began, b.Ended, b.Complete, b.AfterPause)
}

func TestTheRangeBarsArePythons(t *testing.T) {
	type question struct {
		Ticks   int64    `json:"ticks"`
		Bars    string   `json:"bars"`
		Ended   []string `json:"ended"`
		Growing *string  `json:"growing"`
	}
	reference.Each(t, "ranges", func(c question) error {
		b, err := NewRangeBuilder(c.Ticks)
		if err != nil {
			return err
		}
		for i, bar := range lines(c.Bars) {
			ended := b.Add(nil, whole(bar[0]), whole(bar[1]), whole(bar[2]), whole(bar[3]), whole(bar[4]))
			if got := table(ended, rangeSaid); got != c.Ended[i] {
				return reference.Different(fmt.Sprintf("bar %d of %+v", i, c), got, c.Ended[i])
			}
		}
		bar, grows := b.Growing()
		if grows != (c.Growing != nil) || grows && rangeSaid(bar) != *c.Growing {
			return reference.Different(fmt.Sprintf("the bar growing at the end of %+v", c), rangeSaid(bar), c.Growing)
		}
		return nil
	})
}

func TestTheBarsJoinedArePythons(t *testing.T) {
	type question struct {
		Rows     string `json:"rows"`
		Interval int64  `json:"interval"`
		Limit    int    `json:"limit"`
		Want     string `json:"want"`
		Error    string `json:"error"`
	}
	reference.Each(t, "joined", func(c question) error {
		joined, err := Join(rowsOf(c.Rows), c.Interval, c.Limit)
		if err != nil && "ValueError: "+err.Error() != c.Error || err == nil && c.Error != "" {
			return reference.Different(fmt.Sprintf("%+v", c), err, c.Error)
		}
		if got := rowsSaid(joined); got != c.Want {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

func TestTheIntervalsAreThoseOfPython(t *testing.T) {
	type question struct {
		Intervals    []int64  `json:"intervals"`
		Columns      []string `json:"columns"`
		RangeColumns []string `json:"range_columns"`
		Limits       []int    `json:"limits"`
		Served       []int64  `json:"served"`
	}
	reference.Each(t, "served", func(c question) error {
		if !slices.Equal(Intervals, c.Intervals) || !slices.Equal(Columns, c.Columns) || !slices.Equal(RangeColumns, c.RangeColumns) {
			return reference.Different("the intervals and the columns", []any{Intervals, Columns, RangeColumns}, c)
		}
		limits := []int{
			MostBars, MostDays, MostGapDays, MostRangeDays, MostRangeRows, MostAvailabilityDays, MostRuns, FrozenBars, LongestInterval,
			LeastDecimals, MostDecimals,
		}
		if !slices.Equal(limits, c.Limits) {
			return reference.Different("the limits", limits, c.Limits)
		}
		var served []int64
		for _, span := range [][2]int64{{-20, 40}, {86_390, 86_410}} {
			for n := span[0]; n < span[1]; n++ {
				if Served(n) {
					served = append(served, n)
				}
			}
		}
		if !slices.Equal(served, c.Served) {
			return reference.Different("the intervals served", served, c.Served)
		}
		return nil
	})
}

func TestTheDecimalsOfPricesArePythons(t *testing.T) {
	type question struct {
		Series  []string         `json:"series"`
		Minimum int              `json:"minimum"`
		Want    int              `json:"want"`
		Tick    reference.Float  `json:"tick"`
		Points  reference.Floats `json:"points"`
	}
	reference.Each(t, "decimals", func(c question) error {
		var series [][]float64
		for _, one := range c.Series {
			var prices []float64
			for word := range strings.FieldsSeq(one) {
				prices = append(prices, price(word))
			}
			series = append(series, prices)
		}
		got := Decimals(c.Minimum, series...)
		if got != c.Want {
			return reference.Different(fmt.Sprintf("the decimals of %+v", c), got, c.Want)
		}
		if tick := Tick(got); !c.Tick.Is(tick) {
			return reference.Different(fmt.Sprintf("the tick of %d decimals", got), tick, float64(c.Tick))
		}
		for i, ticks := range []int64{1, 7, 60, 6000, 12345} {
			if points := Points(ticks, got); !c.Points[i].Is(points) {
				return reference.Different(fmt.Sprintf("%d ticks of %d decimals", ticks, got), points, float64(c.Points[i]))
			}
		}
		return nil
	})
}

func TestTheAutomaticRangeIsPythons(t *testing.T) {
	type question struct {
		Low  int64 `json:"low"`
		High int64 `json:"high"`
		Want int64 `json:"want"`
	}
	reference.Each(t, "automatic", func(c question) error {
		if got := AutoRange(c.Low, c.High); got != c.Want {
			return reference.Different(fmt.Sprintf("a price from %d to %d", c.Low, c.High), got, c.Want)
		}
		return nil
	})
}

func TestTheRangeBarsOfAChartArePythons(t *testing.T) {
	type question struct {
		Bars     string  `json:"bars"`
		Ticks    int64   `json:"ticks"`
		Decimals int     `json:"decimals"`
		Limit    int     `json:"limit"`
		Updates  []int64 `json:"updates"`
		Values   *string `json:"values"`
		Index    *string `json:"index"`
		Want     string  `json:"want"`
		Error    string  `json:"error"`
	}
	reference.Each(t, "charts", func(c question) error {
		var starts []int64
		var prices Prices
		for _, bar := range lines(c.Bars) {
			starts = append(starts, whole(bar[0]))
			prices.add(ohlc(bar[1:5]))
		}
		found, err := Ranges(starts, prices, c.Ticks, c.Decimals, c.Limit)
		refusal := ""
		switch {
		case errors.Is(err, ErrTooManyBars):
			refusal = "TooManyBars: "
		case err != nil:
			refusal = "ValueError: " + err.Error()
		}
		if refusal != c.Error {
			return reference.Different(fmt.Sprintf("%+v", c), refusal, c.Error)
		}
		var volumes []int64
		var index []float64
		if c.Updates != nil {
			volumes = Volumes(found, slices.Concat([]int64{1_791_792_000 - 100}, starts, []int64{1_791_792_000 + 10_000_000}),
				slices.Concat([]int64{9}, c.Updates, []int64{9}))
			var values []float64
			for word := range strings.FieldsSeq(*c.Values) {
				values = append(values, price(word))
			}
			from := min(2, len(starts)) // the index was first recorded later than the turbo
			ends := make([]int64, len(found))
			for i, bar := range found {
				ends[i] = bar.Ended - 1
			}
			index = SampleAt(starts[from:], values[from:], ends)
		}
		place := -1
		got := table(found, func(b ChartBar) string {
			place++
			volume, under := "-", Missing()
			if volumes != nil {
				volume, under = fmt.Sprint(volumes[place]), index[place]
			}
			return words(b.Time, b.Prices(c.Decimals).words(), b.Began, b.Ended, b.Complete, b.AfterPause, under, volume)
		})
		if got != c.Want {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

func TestTheValueAtAMomentIsPythons(t *testing.T) {
	type question struct {
		Times   []int64 `json:"times"`
		Values  string  `json:"values"`
		Moments []int64 `json:"moments"`
		Want    string  `json:"want"`
	}
	reference.Each(t, "samples", func(c question) error {
		var values []float64
		for word := range strings.FieldsSeq(c.Values) {
			values = append(values, price(word))
		}
		got := strings.ReplaceAll(table(SampleAt(c.Times, values, c.Moments), func(x float64) string { return words(x) }), ";", " ")
		if got != c.Want {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

// hours are a timezone and the hours of its weekdays that are trading time.
type hours []any

func (h hours) trading() func(time.Time) bool {
	zone, first, last := pytime.MustZone(h[0].(string)), int(h[1].(float64)), int(h[2].(float64))
	return func(moment time.Time) bool {
		local := moment.In(zone)
		return !pytime.DateOf(local).Weekend() && first <= local.Hour() && local.Hour() < last
	}
}

func secondsSaid(moment time.Time) string { return pynum.Repr(pytime.Timestamp(moment)) }

func stretchSaid(s Stretch) string {
	return words(secondsSaid(s.Start), secondsSaid(s.End), s.Seconds(), s.Reason)
}

func TestTheGapsOfTheRecorderArePythons(t *testing.T) {
	type question struct {
		Coverage string          `json:"coverage"`
		Start    reference.Float `json:"start"`
		End      reference.Float `json:"end"`
		Now      reference.Float `json:"now"`
		Hours    hours           `json:"hours"`
		Want     string          `json:"want"`
	}
	reference.Each(t, "gaps", func(c question) error {
		start := pytime.FromTimestamp(float64(c.Start), time.UTC)
		var coverage []Coverage
		for _, span := range lines(c.Coverage) {
			for at := whole(span[0]); at <= whole(span[1]); at += Seconds {
				coverage = append(coverage, Coverage{start.Add(time.Duration(at) * time.Second), span[2] == "1"})
			}
		}
		end, now := pytime.FromTimestamp(float64(c.End), time.UTC), pytime.FromTimestamp(float64(c.Now), time.UTC)
		if got := table(Gaps(coverage, start, end, now, c.Hours.trading()), stretchSaid); got != c.Want {
			return reference.Different(fmt.Sprintf("%+v", c), got, c.Want)
		}
		return nil
	})
}

func TestTheAvailabilityOfInstrumentsIsPythons(t *testing.T) {
	type found struct {
		Instrument int              `json:"instrument"`
		Figures    string           `json:"figures"`
		First      reference.Float  `json:"first"`
		Last       reference.Float  `json:"last"`
		KnockedOut *reference.Float `json:"knocked_out"`
		Stops      string           `json:"stops"`
		Stretches  string           `json:"stretches"`
		Frozen     string           `json:"frozen"`
		Issues     []string         `json:"issues"`
	}
	type question struct {
		Runs   string  `json:"runs"`
		Turbos [][]any `json:"turbos"`
		Gaps   string  `json:"gaps"`
		Silent string  `json:"silent"`
		Hours  hours   `json:"hours"`
		Zone   string  `json:"zone"`
		Want   []found `json:"want"`
	}
	reference.Each(t, "availability", func(c question) error {
		q := Quoting{Turbos: map[int]string{}, Trading: c.Hours.trading(), Zone: pytime.MustZone(c.Zone)}
		for _, run := range lines(c.Runs) {
			n := func(i int) int { return int(whole(run[i])) }
			q.Runs = append(q.Runs, Run{n(0), whole(run[1]), whole(run[2]), n(3), n(4), n(5), n(6), price(run[7]), price(run[8])})
		}
		for _, one := range lines(c.Silent) {
			q.Quiet = append(q.Quiet, Quiet{int(whole(one[0])), whole(one[1]), whole(one[2]), int(whole(one[3]))})
		}
		for _, turbo := range c.Turbos {
			q.Turbos[int(turbo[0].(float64))] = turbo[1].(string)
		}
		for _, gap := range lines(c.Gaps) {
			q.Gaps = append(q.Gaps, Stretch{at(reference.Float(price(gap[0]))), at(reference.Float(price(gap[1]))), Reason(gap[3])})
		}
		got := q.Availability()
		if len(got) != len(c.Want) {
			return reference.Different(fmt.Sprintf("the instruments of %+v", c), len(got), len(c.Want))
		}
		for i, one := range got {
			want := c.Want[i]
			said := []string{
				words(one.Instrument),
				words(one.Bars, one.Updates, one.QuotedSeconds(), one.MissingSeconds, one.Holes, one.HoleSeconds, one.StretchCount, one.WithoutAsk,
					one.DelayedMinutes, one.FrozenCount, one.FrozenSeconds),
				secondsSaid(one.FirstBar), secondsSaid(one.LastBar), "",
				strings.ReplaceAll(table(one.Stops, secondsSaid), ";", " "), table(one.Stretches, stretchSaid), table(one.FrozenStretches, stretchSaid),
				strings.Join(one.Issues(), " "),
			}
			asked := []string{
				words(want.Instrument), want.Figures, pynum.Repr(float64(want.First)), pynum.Repr(float64(want.Last)), "",
				want.Stops, want.Stretches, want.Frozen, strings.Join(want.Issues, " "),
			}
			if !one.KnockedOutAt.IsZero() {
				said[4] = secondsSaid(one.KnockedOutAt)
			}
			if want.KnockedOut != nil {
				asked[4] = pynum.Repr(float64(*want.KnockedOut))
			}
			if !slices.Equal(said, asked) {
				return reference.Different(fmt.Sprintf("instrument %d of %+v", one.Instrument, c), said, asked)
			}
		}
		return nil
	})
}
