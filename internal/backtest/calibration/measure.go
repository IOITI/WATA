package calibration

import (
	"math"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	// Nothing is suggested from fewer measures of a kind.
	leastMeasures = 10
	// tick is what a turbo's price moves by.
	tick = 0.01
)

// spread is how many measures there are, the one in the middle and the ninetieth percentile, nil without any.
type spread struct {
	count       int
	median, p90 *float64
}

func spreadOf(values []float64, digits int) spread {
	count := len(values)
	if count == 0 {
		return spread{}
	}
	sorted := slices.Sorted(slices.Values(values))
	p90 := sorted[min(count-1, int(math.Ceil(0.9*float64(count)))-1)]
	return spread{count, new(pynum.Round(pynum.MedianSorted(sorted), digits)), new(pynum.Round(p90, digits))}
}

func (s spread) object() *pyjson.Object {
	return pyjson.Obj("count", s.count, "median", pyjson.OrNull(s.median), "p90", pyjson.OrNull(s.p90))
}

// suggest names the measure in the middle as a run's setting, once there are enough of them. None costs less than nothing.
func (s spread) suggest(settings *pyjson.Object, name string, digits int) {
	if s.count >= leastMeasures {
		settings.Set(name, pynum.Round(max(0, *s.median), digits))
	}
}

// pricesOf is the spread of what orders paid, in euros a turbo, with the one in the middle in ticks too.
func pricesOf(paid []float64) *pyjson.Object {
	var ticks any
	if len(paid) > 0 {
		ticks = pynum.Round(pynum.Median(paid)/tick, 2)
	}
	return spreadOf(paid, 4).object().Set("median_ticks", ticks)
}

// Measure is what WATA's orders took and cost, and the values a backtest would be given from them. The refusals are counted
// by the hours of a zone.
func (r *Rows) Measure(zone *time.Location) *pyjson.Object {
	var fromBar, fromReceipt measures
	for _, one := range r.decided() {
		fromBar.add(took(one.signal.at, one.at))
		fromReceipt.add(took(one.signal.received, one.at))
	}
	delay := spreadOf(fromBar, 2)
	times, leftOut := r.orderTimes()
	acceptance := spreadOf(times, 3)

	samples := r.Samples()
	buys, sales := samples[simulated.BuyLeft], samples[simulated.SellLeft]
	// Beyond the quote a run prices each order at: its next one for a purchase and a sale by a signal, together what the
	// run's slippage adds to both; the bid that decided it for the monitor's exit.
	buysNext, salesNext := samples[simulated.BuyNext], samples[simulated.SellNext]
	priced := slices.Concat(buysNext, salesNext)
	exits := spreadOf(samples[exitPercent], 3)

	suggested := &pyjson.Object{}
	delay.suggest(suggested, "signal_delay_seconds", 1)
	acceptance.suggest(suggested, "order_seconds", 1)
	// A run prices an order at the turbo's next quote: it has left to add what the orders paid beyond that one. The measure
	// against the quote standing when they left (0.02 € in November 2026) would count the turbo's move since its last quote
	// a second time.
	spreadOf(priced, 4).suggest(suggested, "slippage", 3)
	exits.suggest(suggested, "exit_slippage_percent", 2)

	return pyjson.Obj(
		"signals", len(r.signals), "orders", len(r.orders), "requests", len(r.requests),
		// From the signal's own moment, a script's bar close or TradingView's alert, and from the web server's receipt.
		"signal_delay_seconds", pyjson.Obj("from_signal", delay.object(), "from_receipt", spreadOf(fromReceipt, 2).object()),
		"order_seconds", acceptance.object().Set("left_out", leftOut).Set("left_out_over", longestOrder),
		// Euros a turbo worse than the quote recorded when the order left.
		"slippage", pyjson.Obj("buy", pricesOf(buys), "sell", pricesOf(sales), "all", pricesOf(slices.Concat(buys, sales))),
		// Euros a turbo worse than the quote a run prices the order at; the monitor's exits in percent of their bid too.
		"slippage_at_fill", pyjson.Obj(
			"buy", pricesOf(buysNext), "sell", pricesOf(salesNext), "exit", pricesOf(samples[simulated.ExitQuote]), "orders", pricesOf(priced),
			"exit_percent", exits.object(),
		),
		"refusals", r.refusals(zone),
		"suggested", suggested,
		"least", leastMeasures,
	)
}

// refusals are the orders Saxo refused, by the hour they were asked at and by what Saxo said.
func (r *Rows) refusals(zone *time.Location) *pyjson.Object {
	var asked, refused [24]int
	var codes []string // each once, as they came
	of, total := map[string]int{}, 0
	for _, one := range r.requests {
		if one.at.IsZero() {
			continue
		}
		hour := one.at.In(zone).Hour()
		asked[hour]++
		if !one.refused {
			continue
		}
		refused[hour]++
		total++
		if of[one.code]++; of[one.code] == 1 {
			codes = append(codes, one.code)
		}
	}
	var share any
	if len(r.requests) > 0 {
		share = pynum.Round(float64(total)/float64(len(r.requests))*100, 1)
	}
	hours := []*pyjson.Object{}
	for hour := range asked {
		if asked[hour] > 0 {
			hours = append(hours, pyjson.Obj("hour", hour, "requests", asked[hour], "refused", refused[hour]))
		}
	}
	slices.SortStableFunc(codes, func(a, b string) int { return of[b] - of[a] })
	byCode := &pyjson.Object{}
	for _, code := range codes {
		byCode.Set(code, of[code])
	}
	return pyjson.Obj("share_percent", share, "by_hour", hours, "codes", byCode)
}
