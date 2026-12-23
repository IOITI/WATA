package reconciliation

import (
	"math"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// The files of a check of the made-up turbos, in its folder.
const (
	// RecordedTradesFile holds the trades of the run it checks, copied there as it starts.
	RecordedTradesFile = "recorded_trades.json"
	ModelCheckFile     = "model_check.json"
)

// ModelCheck sets the trades of a run on made-up turbos beside those the same signals gave on the recorded ones, as its
// folder keeps them: how far apart their results are, and the totals they make.
func ModelCheck(recorded []any, modelled []*simulated.Trade) *pyjson.Object {
	bySignal := map[int64]*simulated.Trade{}
	for _, trade := range modelled {
		if trade.SignalID != 0 {
			bySignal[int64(trade.SignalID)] = trade
		}
	}
	var real, model, differences, apart, realPrices, modelPrices []float64
	sameExit := 0
	for _, trade := range objects(recorded) {
		signal, _ := pyjson.Whole(trade.Get("signal_id"))
		other, both := bySignal[signal]
		if !both {
			continue
		}
		entry, _ := trade.Get("entry").(*pyjson.Object)
		exit, _ := trade.Get("exit").(*pyjson.Object)
		result, _ := pyjson.Number(trade.Get("performance_percent"))
		price, _ := pyjson.Number(entry.Get("price"))
		real, model = append(real, result), append(model, other.Result)
		differences, apart = append(differences, other.Result-result), append(apart, math.Abs(other.Result-result))
		realPrices, modelPrices = append(realPrices, price), append(modelPrices, other.Entry.Price)
		sameExit += count(exit.Get("reason") == other.Exit.Reason)
	}
	said := pyjson.Obj(
		"recorded_trades", len(recorded), "modelled_trades", len(modelled), "paired", len(real), "mean_difference_percent", nil,
		"median_absolute_difference_percent", pyjson.OrNull(median(apart, 3)),
		"correlation", pyjson.OrNull(correlation(real, model, mean)), "same_exit_percent", pyjson.OrNull(share(sameExit, len(real))),
		"median_entry_price", pyjson.Obj(
			"recorded", pyjson.OrNull(median(realPrices, 3)), "modelled", pyjson.OrNull(median(modelPrices, 3)),
		),
		"recorded_total_percent", nil, "modelled_total_percent", nil,
	)
	if len(real) > 0 {
		said.Set("mean_difference_percent", pynum.Round(mean(differences), 3))
		// One after the other, not compounded as a run's own total is.
		said.Set("recorded_total_percent", pynum.Round(pynum.Sum(real), 2))
		said.Set("modelled_total_percent", pynum.Round(pynum.Sum(model), 2))
	}
	return said
}

func mean(values []float64) float64 { return pynum.Sum(values) / float64(len(values)) }
