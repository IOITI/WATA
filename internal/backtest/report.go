package backtest

import (
	"cmp"
	"errors"
	"io/fs"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/backtest/reconciliation"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/backtest/robustness"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// report writes what the days gave, the summary last.
func (r *run) report() error {
	summary := r.sweepReport
	if len(r.axes) == 0 {
		summary = r.runReport
	}
	found, err := summary(r.madeWith())
	if err != nil {
		return err
	}
	return r.folder.write("summary.json", found)
}

func (r *run) records() []*simulated.Day { return r.cells[0].account.Days }

func tested(days []*simulated.Day) []*simulated.Day {
	return slices.DeleteFunc(slices.Clone(days), func(day *simulated.Day) bool { return day.Status != simulated.Tested })
}

// daysSaid counts the days of a run by what they were, in the order each was first met.
func (r *run) daysSaid() *pyjson.Object {
	by := &pyjson.Object{}
	for _, day := range r.records() {
		seen, _ := by.Get(string(day.Status)).(int)
		by.Set(string(day.Status), seen+1)
	}
	return pyjson.Obj("asked", len(r.days), "tested", len(tested(r.records())), "by_status", by)
}

// written are the objects a file keeps of what a run found.
func written[T interface{ Object() *pyjson.Object }](all []T) []*pyjson.Object {
	found := make([]*pyjson.Object, len(all))
	for i, one := range all {
		found[i] = one.Object()
	}
	return found
}

func orNone(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}

// madeWith is what a run was made with, which says later whether it would be made the same.
func (r *run) madeWith() *pyjson.Object {
	news := pyjson.Obj("digest", market.News().Digest, "until", nil)
	if r.newsUntil != nil {
		news.Set("until", r.newsUntil.String())
	}
	days := pyjson.Obj("digest", market.Days().Digest, "until", market.Days().Until.String())
	turbos := pyjson.Obj("kind", "recorded")
	if r.model != nil {
		turbos = r.model.MadeWith()
	}
	var code any
	if r.asked.Code != "" {
		code = r.asked.Code
	}
	return pyjson.Obj(
		"format", format, "version", r.asked.Version, "code", code, "engine", orNone(r.engine),
		// Not part of the code: the news a day was known by, and the US market's holidays and early closes.
		"calendar", news, "market_calendar", days, "execution", r.executionSaid(), "turbos", turbos, "day_kinds", r.kindsSaid(),
	)
}

// executionSaid is how the orders were filled: by the settings' values, or drawn from WATA's own orders of a period.
func (r *run) executionSaid() *pyjson.Object {
	if r.settings.Execution != "measured" || r.execution == nil {
		return pyjson.Obj("kind", r.settings.Execution)
	}
	counted := func(kinds []string) *pyjson.Object {
		counts := &pyjson.Object{}
		for _, kind := range kinds {
			counts.Set(kind, len(r.samples[kind]))
		}
		return counts
	}
	said := pyjson.Obj(
		"kind", r.settings.Execution, "from", r.execution.Get("from"), "to", r.execution.Get("to"), "orders", len(r.samples[simulated.OrderTimes]),
		"fills", counted([]string{simulated.BuyLeft, simulated.SellLeft}),
	)
	// What each drawn price is added to: the quote the run fills the order at, or the one standing as it left, as the runs
	// made before.
	if simulated.PricedAtFill(&r.settings, r.samples) {
		return said.Set("priced_at", "fill").Set("beyond_fill", counted(simulated.AtFillMeasures))
	}
	return said.Set("priced_at", "departure")
}

// kindsSaid is where the days' shape, size and gap come from, and how many of the tested ones had a type.
func (r *run) kindsSaid() any {
	if r.kinds == nil {
		return nil
	}
	said, typed := &pyjson.Object{}, 0
	for _, key := range []string{"asset", "window", "thresholds", "made_at"} {
		said.Set(key, r.kinds.Get(key))
	}
	days := tested(r.records())
	for _, day := range days {
		if r.shapes[day.Day].Labels()["shape"] != "" {
			typed++
		}
	}
	return said.Set("typed", typed).Set("days", len(days))
}

func percents(days []*simulated.Day) []float64 {
	found := make([]float64, len(days))
	for i, day := range days {
		found[i] = day.Percent
	}
	return found
}

// of are the trades opened on some days.
func of(trades []*simulated.Trade, days []*simulated.Day) []*simulated.Trade {
	among := map[string]bool{}
	for _, day := range days {
		among[day.Day] = true
	}
	return slices.DeleteFunc(slices.Clone(trades), func(trade *simulated.Trade) bool { return !among[trade.Day] })
}

func (r *run) runReport(madeWith *pyjson.Object) (*pyjson.Object, error) {
	account, days := r.cells[0].account, tested(r.records())
	signals := slices.Concat(account.Signals, r.noSignals)
	came := func(signal *simulated.Signal) string {
		if signal.ArrivedAt != "" {
			return signal.ArrivedAt
		}
		closed, _ := signal.Detail.Get("bar_closed_at").(string)
		return closed
	}
	slices.SortStableFunc(signals, func(a, b *simulated.Signal) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(came(a), came(b)), cmp.Compare(a.ID, b.ID))
	})
	trades := slices.SortedStableFunc(slices.Values(account.Trades), func(a, b *simulated.Trade) int {
		return cmp.Or(cmp.Compare(a.Entry.FilledAt, b.Entry.FilledAt), cmp.Compare(a.ID, b.ID))
	})
	for _, trade := range trades {
		opened, err := time.Parse(pytime.Zulu, trade.Entry.FilledAt)
		if err != nil {
			return nil, err
		}
		day, err := pytime.ParseDate(trade.Day)
		if err != nil {
			return nil, err
		}
		trade.AfterOpen = regimes.MinutesAfterOpen(float64(opened.Unix()), day)
		trade.SessionPart = regimes.SessionPart(trade.AfterOpen)
	}
	its := figures.Of(of(account.Trades, days), days, true)
	money, curve := figures.Money(of(account.Trades, days), account.Days, r.settings.Capital, signals), figures.Curve(days)

	fates, kinds := map[int]string{}, map[string]map[string]string{}
	for _, signal := range signals {
		fates[signal.ID] = signal.Fate
	}
	for day, shape := range r.shapes {
		kinds[day] = shape.Labels()
	}
	moves := r.edge.Report(fates, kinds)
	for _, file := range []struct {
		name string
		what any
	}{{"signals.json", written(signals)}, {"trades.json", written(trades)}, {"days.json", written(account.Days)}, {"edge.json", moves.Object()}} {
		if err := r.folder.write(file.name, file.what); err != nil {
			return nil, err
		}
	}
	beside, err := r.besideWATA(trades, signals)
	if err != nil {
		return nil, err
	}
	check, err := r.besideRecorded(trades)
	if err != nil {
		return nil, err
	}
	against, err := r.againstChance(its, days)
	if err != nil {
		return nil, err
	}
	var reconciled any
	if beside != nil {
		reconciled = beside.Headline()
	}
	entered := 0
	for _, day := range days {
		if day.Entries > 0 {
			entered++
		}
	}
	return pyjson.Obj(
		"made_with", madeWith, "days", r.daysSaid().Set("with_an_entry", entered), "signals", figures.Signals(signals), "figures", its, "money", money, "curve", curve,
		"rests_on", figures.RestsOn(trades, signals, days), "against_random", orNone(against), "edge", moves.Headline(), "reconciliation", reconciled, "model_check", orNone(check),
		"stress", pyjson.Obj("monte_carlo", robustness.MonteCarlo(percents(days)), "without_best_days", robustness.WithoutBest(percents(days))),
		"warnings", r.said(),
	), nil
}

func (r *run) said() []string {
	if r.warnings == nil {
		return []string{}
	}
	return r.warnings
}

// besideWATA sets a replay of the signals that WATA received beside what WATA did with them; nil when its positions were
// not handed over.
func (r *run) besideWATA(trades []*simulated.Trade, signals []*simulated.Signal) (*reconciliation.Report, error) {
	if r.scripts() {
		return nil, nil
	}
	positions, err := jsonfile.List(r.folder.path("positions.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	journal, err := jsonfile.List(r.folder.path("journal.json"))
	if err != nil {
		return nil, err
	}
	report := reconciliation.Of(trades, signals, journal, positions)
	return report, r.folder.write("reconciliation.json", report.Object())
}

// besideRecorded sets the trades of made-up turbos beside those that the run they check made on the recorded ones.
func (r *run) besideRecorded(trades []*simulated.Trade) (*pyjson.Object, error) {
	if !pyjson.Truthy(r.request.Get("model_check_of")) {
		return nil, nil
	}
	kept, err := jsonfile.List(r.folder.path(reconciliation.RecordedTradesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	check := reconciliation.ModelCheck(kept, trades)
	return check, r.folder.write(reconciliation.ModelCheckFile, check)
}

// againstChance sets the total beside those of the days traded at random.
func (r *run) againstChance(its *pyjson.Object, days []*simulated.Day) (*pyjson.Object, error) {
	if r.chance == nil {
		return nil, nil
	}
	among := map[string]bool{}
	for _, day := range days {
		among[day.Day] = true
	}
	totals := r.chance.totals(among)
	rounded := make([]float64, len(totals))
	for i, total := range totals {
		rounded[i] = pynum.Round(total, 2)
	}
	made := pyjson.Obj(
		"repetitions", len(totals), "seed", r.seed, "entries", r.chance.entries, "hours", []int{r.chance.hours.first, r.chance.hours.last}, "totals", rounded,
		"trades", r.chance.trades(), "histogram", figures.Histogram(totals),
	)
	if r.settings.SizeToDayLoss {
		// Totals on the account do not say what a trade made: one after a loss weighs less in them.
		made.Set("mean_trade", r.chance.means())
	}
	err := r.folder.write("baseline.json", made)
	total, _ := pyjson.Number(its.Get("total_percent"))
	return figures.AgainstRandom(total, totals, r.seed, r.chance.entries), err
}

func (r *run) sweepReport(madeWith *pyjson.Object) (*pyjson.Object, error) {
	asked, share := r.sweep(), sweep.HeldOut
	if given, _ := pyjson.Real(asked.Get("held_out")); given != 0 {
		share = given
	}
	var dates []string
	for _, day := range tested(r.records()) {
		dates = append(dates, day.Day)
	}
	from, held := sweep.HeldOutFrom(dates, share)
	cells, curves, noisy := make([]*pyjson.Object, len(r.cells)), make([]robustness.Curve, len(r.cells)), make([]figures.Noisy, len(r.cells))
	for i, one := range r.cells {
		cells[i] = pyjson.Obj("values", one.values)
		days := tested(one.account.Days)
		for _, part := range []struct {
			name string
			has  func(day string) bool
		}{
			{"tuning", func(day string) bool { return !held || day < from }}, {"held_out", func(day string) bool { return held && day >= from }},
			{"whole", func(string) bool { return true }},
		} {
			chosen := slices.DeleteFunc(slices.Clone(days), func(day *simulated.Day) bool { return !part.has(day.Day) })
			if len(chosen) == 0 {
				cells[i].Set(part.name, nil)
				continue
			}
			its := figures.Of(of(one.account.Trades, chosen), chosen, false)
			cells[i].Set(part.name, its)
			if total, is := pyjson.Number(its.Get("total_percent")); is && part.name == "whole" {
				noisy[i].Total = &total
			}
		}
		noisy[i].Level = one.values[0]
		curve := make([]any, len(days))
		curves[i] = robustness.Curve{}
		for j, day := range days {
			curve[j] = []any{day.Day, day.Percent, day.Trades}
			curves[i][day.Day] = day.Percent
		}
		cells[i].Set("money", figures.Money(one.account.Trades, one.account.Days, r.settings.Capital, one.account.Signals)).
			Set("signals", figures.Signals(one.account.Signals)).Set("curve", curve)
	}
	axes := written(r.axes)
	whole := pyjson.Obj("axes", axes, "held_out", share, "held_out_from", nil, "cells", cells)
	if held {
		whole.Set("held_out_from", from)
	}
	if err := r.folder.write("sweep.json", whole); err != nil {
		return nil, err
	}
	if err := r.folder.write("days.json", written(r.records())); err != nil {
		return nil, err
	}
	summary := pyjson.Obj("made_with", madeWith, "days", r.daysSaid(), "cells", len(cells))
	noise := pyjson.Truthy(r.request.Get("noise_of"))
	// A stress chooses nothing: there is no choice whose fitting could be measured.
	if !noise && !pyjson.Truthy(r.request.Get("stress_of")) {
		r.fitting(summary, asked, curves, from, held)
	}
	if noise {
		summary.Set("noise", figures.NoiseSpread(noisy))
	}
	return summary.Set("warnings", r.said()), nil
}

// fitting is what a sweep says beyond its best combination: the walk-forward asked for, the probability that choosing the
// best was fitting, and the deflated Sharpe ratio of the one best on the days a value may be chosen on, every combination
// and the family's earlier trials counted.
func (r *run) fitting(summary, asked *pyjson.Object, curves []robustness.Curve, from string, held bool) {
	if windows, _ := asked.Get("walk_forward").(*pyjson.Object); windows.Len() > 0 {
		train, _ := pyjson.Whole(windows.Get("train_days"))
		test, _ := pyjson.Whole(windows.Get("test_days"))
		values := make([][]any, len(r.cells))
		for i, one := range r.cells {
			values[i] = one.values
		}
		summary.Set("walk_forward", robustness.WalkForward(curves, int(train), int(test), values))
	}
	summary.Set("pbo", orNone(robustness.Overfitting(curves)))
	best, most, any := 0, 0.0, false
	tuning, ratios := make([][]float64, len(r.cells)), []float64(nil)
	for i, one := range r.cells {
		for _, day := range tested(one.account.Days) {
			if !held || day.Day < from {
				tuning[i] = append(tuning[i], day.Percent)
			}
		}
		any = any || len(tuning[i]) > 0
		if total := rules.Compounded(tuning[i]); i == 0 || total > most {
			best, most = i, total
		}
		if ratio, found := robustness.DailySharpe(tuning[i]); found {
			ratios = append(ratios, ratio)
		}
	}
	if !any {
		return
	}
	before, _ := pyjson.Whole(asked.Get("trials_before"))
	if deflated := robustness.DeflatedSharpe(tuning[best], len(r.cells)+int(before), ratios); deflated != nil {
		summary.Set("deflated_sharpe", deflated.Object())
	} else {
		summary.Set("deflated_sharpe", nil)
	}
}
