package prices

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	turbos "github.com/IOITI/wata/internal/turbo"
)

// issue is a made-up turbo, from the hour it was issued to the last day on which it was recorded.
type issue struct {
	uic         int64
	assetType   string
	direction   turbos.Direction
	level       float64
	first, last string
	hour        int // of its first day
	what        string
}

// indexDays are the days on which the made-up index had a price: at 08:00 in Paris, its lowest at 10:00, its highest at 16:00, at
// 22:00 and at 23:00, a straight line between them. The clocks went back on 25 October.
var indexDays = map[string][5]float64{
	"2026-10-23": {23900, 23850, 24050, 24000, 24000},
	"2026-10-26": {24000, 23800, 24200, 24100, 24100},
	"2026-11-10": {24300, 24250, 24400, 24350, 24350},
	"2026-11-23": {24600, 24300, 24700, 24500, 24500},
	"2026-12-15": {24900, 24850, 25000, 24950, 24950},
	"2026-12-18": {25000, 24700, 25200, 25100, 25000},
}

const (
	openEnd, mini = "WarrantOpenEndKnockOut", "MiniFuture"
	indexUIC      = 1909050
	anHour        = time.Hour
)

var issues = []*issue{
	{1, openEnd, turbos.Long, 24650, "2026-12-15", "2026-12-18", 8, "live, near"},
	{2, openEnd, turbos.Long, 24500, "2026-12-15", "2026-12-18", 8, "live"},
	{3, openEnd, turbos.Long, 24000, "2026-11-23", "2026-12-18", 8, "live"},
	{4, openEnd, turbos.Long, 23000, "2026-10-23", "2026-12-18", 8, "live, in the range in October"},
	{5, openEnd, turbos.Long, 22000, "2026-10-23", "2026-12-18", 8, "live, far"},
	{6, openEnd, turbos.Long, 24800, "2026-12-18", "2026-12-18", 14, "live, issued after the lowest of the day"},
	{7, openEnd, turbos.Short, 25300, "2026-12-15", "2026-12-18", 8, "live, near"},
	{8, openEnd, turbos.Short, 25500, "2026-11-23", "2026-12-18", 8, "live"},
	{9, openEnd, turbos.Short, 26000, "2026-11-10", "2026-12-18", 8, "live"},
	{10, openEnd, turbos.Short, 28000, "2026-10-26", "2026-12-18", 8, "live, far"},
	{11, mini, turbos.Long, 20000, "2026-10-23", "2026-12-18", 8, "live, the only one of its type"},
	{12, openEnd, turbos.Long, 24750, "2026-12-15", "2026-12-18", 8, "out on the last day"},
	{13, openEnd, turbos.Short, 25150, "2026-12-15", "2026-12-18", 8, "out on the last day"},
	{14, openEnd, turbos.Long, 25020, "2026-12-18", "2026-12-18", 15, "out after the last quote"},
	{15, openEnd, turbos.Long, 24350, "2026-11-10", "2026-11-23", 20, "out in November"},
	{16, openEnd, turbos.Short, 24650, "2026-11-10", "2026-11-23", 8, "out in November"},
	{17, openEnd, turbos.Long, 23820, "2026-10-23", "2026-10-26", 20, "out in October"},
	{18, openEnd, turbos.Short, 24150, "2026-10-23", "2026-10-26", 8, "out in October"},
	{19, openEnd, turbos.Short, 24380, "2026-10-26", "2026-10-26", 8, "out on a later day"},
	{20, openEnd, turbos.Short, 30000, "2026-10-23", "2026-11-10", 8, "let go"},
	{21, openEnd, turbos.Long, 15000, "2026-10-23", "2026-10-23", 8, "let go"},
}

func dateOf(t *testing.T, written string) pytime.Date {
	t.Helper()
	day, err := pytime.ParseDate(written)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

// world is what WATA recorded of the made-up index and its turbos, and a Saxo that gives their past.
type world struct {
	t *testing.T

	deaf  bool                                         // WATA did not record the index
	past  func(one *issue, set string) (string, error) // what Saxo's samples hold of a turbo: "both", "single", "zero" or "", or its refusal
	late  int                                          // by how many minutes Saxo's minutes stand after WATA's
	lacks func(minute time.Time) bool                  // whether Saxo has none
	page  int                                          // how many instruments a search gives at most

	asked   []string
	known   map[string]bars.Rows // what recordedOn and samplesOf gave already
	samples map[string][]sample
}

// priceAt is the index's price at a moment of a day.
func priceAt(t *testing.T, day string, at time.Time) float64 {
	hours, prices := [5]float64{8, 10, 16, 22, 23}, indexDays[day]
	hour := at.Sub(dateOf(t, day).At(0, 0, 0, paris)).Hours()
	for i := 1; i < len(hours); i++ {
		if hour < hours[i] {
			return prices[i-1] + (prices[i]-prices[i-1])*max(hour-hours[i-1], 0)/(hours[i]-hours[i-1])
		}
	}
	return prices[4]
}

// recordedOn are the ten seconds that WATA recorded of a turbo on a day: a quote every thirty seconds, which stands until the
// evening once it is knocked out.
func (w *world) recordedOn(one *issue, day string) (rows bars.Rows) {
	of := fmt.Sprint(one.uic, " ", day)
	if rows, is := w.known[of]; is {
		return rows
	}
	defer func() {
		if w.known == nil {
			w.known = map[string]bars.Rows{}
		}
		w.known[of] = rows
	}()
	from, until := dateOf(w.t, day).At(8, 0, 0, paris), dateOf(w.t, day).At(22, 0, 0, paris)
	if day == one.first {
		from = dateOf(w.t, day).At(one.hour, 0, 0, paris)
	}
	if _, traded := indexDays[day]; !traded || day < one.first || day > one.last {
		return rows
	}
	out, bid, updates := false, 0.0, int64(0)
	for at := from; at.Before(until); at = at.Add(10 * time.Second) {
		updates = 0
		if at.Second()%30 == 0 && !out {
			worth := (priceAt(w.t, day, at) - one.level) / 100
			if one.direction == turbos.Short {
				worth = -worth
			}
			if out = worth <= 0; !out {
				bid, updates = pynum.Round(worth, 3), 1
			}
		}
		if bid > 0 {
			ask := pynum.Round(bid+0.02, 3)
			rows.Add(at.Unix(), bars.OHLC{Open: bid, High: bid, Low: bid, Close: bid}, bars.OHLC{Open: ask, High: ask, Low: ask, Close: ask}, updates)
		}
	}
	return rows
}

func (w *world) RecordedTurbos(_ context.Context, index string, from, until time.Time) ([]postgres.PriceInstrument, error) {
	var named []postgres.PriceInstrument
	for _, one := range issues {
		if index == "us100" && dateOf(w.t, one.first).At(0, 5, 0, paris).Before(until) && !dateOf(w.t, one.last).At(23, 55, 0, paris).Before(from) {
			name := one.name()
			named = append(named, postgres.PriceInstrument{ID: 100 + one.uic, UIC: one.uic, AssetType: one.assetType, Description: &name, Direction: string(one.direction), Level: one.level})
		}
	}
	return named, nil
}

func (one *issue) name() string {
	direction := "Long"
	if one.direction == turbos.Short {
		direction = "Short"
	}
	return fmt.Sprintf("NASDAQ 100 TurboXL %s %s Saxo", direction, shortLevel(one.level))
}

func (w *world) EachPriceBar(_ context.Context, from, until time.Time, take func(*postgres.PriceBar)) error {
	for _, one := range issues {
		rows, _ := w.RecorderBars(w.t.Context(), 100+one.uic, from, until)
		for i, start := range rows.Start {
			take(&postgres.PriceBar{Instrument: 100 + one.uic, At: start, BidClose: rows.Bid.Close[i], AskClose: rows.Ask.Close[i]})
		}
	}
	return nil
}

func (w *world) RecorderBars(_ context.Context, instrument int64, from, until time.Time) (bars.Rows, error) {
	rows := w.recordedOn(issues[instrument-101], pytime.DateOf(from.In(paris)).String())
	return rows.Between(from.Unix(), until.Unix()), nil
}

func (w *world) CapitalAsset(_ context.Context, epic string) (postgres.CapitalAsset, bool, error) {
	return postgres.CapitalAsset{ID: 7}, epic == "US100" && !w.deaf, nil
}

func (w *world) CapitalBars(_ context.Context, asset int64, from, until time.Time) (rows bars.Rows, err error) {
	day := pytime.DateOf(from.In(paris)).String()
	if _, traded := indexDays[day]; !traded || asset != 7 {
		return rows, nil
	}
	for at := from.Add(8 * anHour); at.Before(from.Add(23 * anHour)); at = at.Add(10 * time.Second) {
		mid := priceAt(w.t, day, at)
		one := bars.OHLC{Open: mid, High: mid, Low: mid, Close: mid}
		if at.Minute() == 30 { // ten seconds without a quote
			one = bars.OHLC{Open: bars.Missing(), High: bars.Missing(), Low: bars.Missing(), Close: bars.Missing()}
		}
		rows.Add(at.Unix(), one, one, 1)
	}
	return rows, nil
}

func (w *world) note(what string, query *pyjson.Object) {
	w.asked = append(w.asked, what+" "+jsonOf(query))
}

// answers is an answer as it is once read from Saxo's text.
func (w *world) answers(answer *pyjson.Object) *pyjson.Object { return objectOf(w.t, jsonOf(answer)) }

// issue is the turbo of a number. The other underlyings' are asked about as the first one is.
func (w *world) issue(uic string) *issue {
	number, err := strconv.Atoi(uic)
	if err != nil {
		w.t.Fatal(err)
	}
	if number > len(issues) {
		return issues[0]
	}
	return issues[number-1]
}

// sample is a minute of Saxo's.
type sample struct {
	at    time.Time
	holds *pyjson.Object
}

// samplesOf are all the minutes that Saxo has of a turbo, in order.
func (w *world) samplesOf(one *issue, holds string) []sample {
	of := fmt.Sprint(one.uic, " ", holds)
	if samples, is := w.samples[of]; is {
		return samples
	}
	samples := []sample{}
	for _, day := range slices.Sorted(maps.Keys(indexDays)) {
		minutes, err := bars.Join(w.recordedOn(one, day), 60, 1000)
		if err != nil {
			w.t.Fatal(err)
		}
		for i, start := range minutes.Start {
			minute := time.Unix(start, 0).UTC()
			if holds == "" || minutes.Updates[i] == 0 || w.lacks != nil && w.lacks(minute) {
				continue
			}
			minute = minute.Add(time.Duration(w.late) * time.Minute)
			bid, ask := minutes.Bid.At(i), minutes.Ask.At(i)
			if holds == "zero" {
				bid, ask = bars.OHLC{}, bars.OHLC{}
			}
			said := pyjson.Obj("Time", saxoTime(minute))
			if holds == "single" {
				said.Set("Open", bid.Open).Set("High", bid.High).Set("Low", bid.Low).Set("Close", bid.Close).Set("Volume", 0.0)
			} else {
				said.Set("OpenBid", bid.Open).Set("HighBid", bid.High).Set("LowBid", bid.Low).Set("CloseBid", bid.Close)
				said.Set("OpenAsk", ask.Open).Set("HighAsk", ask.High).Set("LowAsk", ask.Low).Set("CloseAsk", ask.Close)
			}
			samples = append(samples, sample{minute, said})
		}
	}
	if w.samples == nil {
		w.samples = map[string][]sample{}
	}
	w.samples[of] = samples
	return samples
}

func saxoTime(at time.Time) string { return at.Format("2006-01-02T15:04:05.0000000Z") }

func (w *world) Charts(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	w.note("chart", query)
	one := w.issue(pytext.Str(query.Get("Uic")))
	holds, err := w.past(one, query.Text("ChartSampleFieldSet"))
	if err != nil {
		return nil, err
	}
	at, _, err := pytime.Parse(query.Text("Time"))
	if err != nil {
		return nil, err
	}
	samples, info := w.samplesOf(one, holds), pyjson.Obj("Horizon", 1)
	if len(samples) > 0 {
		info.Set("FirstSampleTime", saxoTime(samples[0].at))
	}
	count, _ := pyjson.Whole(query.Get("Count"))
	if query.Get("Mode") == "From" {
		samples = samples[slices.IndexFunc(append(samples, sample{at: at}), func(s sample) bool { return !s.at.Before(at) }):]
		samples = samples[:min(len(samples), int(count))]
	} else {
		samples = slices.DeleteFunc(slices.Clone(samples), func(s sample) bool { return s.at.After(at) })
		samples = samples[max(len(samples)-int(count), 0):]
	}
	data := make([]*pyjson.Object, len(samples))
	for i, one := range samples {
		data[i] = one.holds
	}
	return w.answers(pyjson.Obj("ChartInfo", info, "Data", data, "DataVersion", 1000+one.uic)), nil
}

// others are the turbos of the other made-up underlyings: how many of each, and the number of what they follow.
var otherTurbos = []struct {
	name             string
	underlying, each int64
}{{"Germany 40", 4910, 3}, {"NVIDIA", 211, 1}}

func (w *world) Instruments(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	w.note("search", query)
	words, follows := strings.ToLower(query.Text("Keywords")), query.Text("UnderlyingUics")
	rows := []*pyjson.Object{}
	if strings.HasPrefix(query.Text("AssetTypes"), "StockIndex") {
		for _, one := range []*pyjson.Object{
			pyjson.Obj("AssetType", "CfdOnIndex", "CurrencyCode", "EUR", "Description", "Germany 40 (DAX)", "ExchangeId", "CFD", "Identifier", int64(4910), "PrimaryListing", int64(0)),
			pyjson.Obj("AssetType", "Stock", "CurrencyCode", "EUR", "Description", "NVIDIA Corp.", "ExchangeId", "FSE", "Identifier", int64(299), "PrimaryListing", int64(211)),
			pyjson.Obj("AssetType", "Stock", "CurrencyCode", "USD", "Description", "NVIDIA Corp.", "ExchangeId", "NASDAQ", "Identifier", int64(211), "PrimaryListing", int64(211)),
		} {
			if strings.Contains(strings.ToLower(one.Text("Description")), words) {
				rows = append(rows, one)
			}
		}
		return w.answers(pyjson.Obj("Data", rows)), nil
	}
	add := func(uic int64, assetType, name string, underlying int64) {
		if strings.Contains(strings.ToLower(name), words) && (follows == "" || follows == pytext.Str(underlying)) {
			rows = append(rows, pyjson.Obj("AssetType", assetType, "CurrencyCode", "EUR", "Description", name, "ExchangeId", "CATS_SAXO", "Identifier", uic, "SummaryType", "Instrument"))
		}
	}
	for _, one := range issues {
		if gone := one.what != "live" && !strings.HasPrefix(one.what, "live,"); !gone || query.Get("IncludeNonTradable") == true && one.last > "2026-11-01" {
			add(one.uic, one.assetType, one.name(), indexUIC)
		}
	}
	for at, one := range otherTurbos {
		for i := range one.each {
			add(int64(500+10*at)+i, openEnd, fmt.Sprintf("%s TurboXL Long %d.5 Saxo", one.name, 180+i), one.underlying)
			add(int64(505+10*at)+i, openEnd, fmt.Sprintf("%s TurboXL Short %d.5 Saxo", one.name, 200+i), one.underlying)
		}
	}
	add(599, openEnd, "A warrant of another form", 1)
	skip, _ := pyjson.Whole(query.Get("$skip"))
	rows = rows[min(int(skip), len(rows)):]
	if w.page > 0 && len(rows) > w.page {
		return w.answers(pyjson.Obj("__next", "https://gateway.saxobank.com/openapi/ref/v1/instruments/?AccountKey="+account+"&$skip=1", "Data", rows[:w.page])), nil
	}
	return w.answers(pyjson.Obj("Data", rows)), nil
}

func (w *world) InstrumentsDetails(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	w.note("details", query)
	rows := []*pyjson.Object{}
	for number := range strings.SplitSeq(query.Text("Uics"), ",") {
		if one := w.issue(number); strings.HasPrefix(one.what, "live") {
			rows = append(rows, pyjson.Obj("AssetType", one.assetType, "Uic", one.uic, "CurrencyCode", "EUR", "Description", one.name(), "TradableOn", []any{"12345INET"},
				"RelatedInstruments", []any{pyjson.Obj("AssetType", "StockIndex", "Uic", int64(indexUIC))}, "TickSize", 0.001))
		}
	}
	return w.answers(pyjson.Obj("Data", rows)), nil
}

func (w *world) InfoPrices(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	w.note("quotes", query)
	switch query.Text("Uics") {
	case "4910": // no price of an index
		return w.answers(pyjson.Obj("Data", []*pyjson.Object{pyjson.Obj("AssetType", "CfdOnIndex", "Uic", int64(4910), "Quote", pyjson.Obj("PriceTypeBid", "NoAccess", "MarketState", "Closed"))})), nil
	case "211":
		return w.answers(pyjson.Obj("Data", []*pyjson.Object{pyjson.Obj("AssetType", "Stock", "Uic", int64(211), "Quote", pyjson.Obj("Bid", 190.5, "Ask", 190.6, "PriceTypeBid", "OldIndicative", "MarketState", "Closed"))})), nil
	}
	one := w.issue(query.Text("Uics"))
	return w.answers(pyjson.Obj("Data", []*pyjson.Object{pyjson.Obj("AssetType", one.assetType, "Uic", one.uic, "Quote", pyjson.Obj("Bid", 4.5, "Ask", 4.52, "MarketState", "Closed"),
		"InstrumentPriceDetails", pyjson.Obj("StrikePrice", one.level, "Ratio", 0.01))})), nil
}

// refusal is Saxo's answer to what it does not know.
func refusal(status int) error {
	return saxo.Refused(status, "Not Found", `{"ErrorCode":"NotFound","Message":"No data for this instrument"}`)
}
