// Package propfirm makes of a backtest run what LuxAlgo's prop-firm simulator takes, to check it against funded-account
// challenges: the run's own trades as R-multiples, each result over the stop-loss it risked, in the order they closed,
// so that the simulator's bootstrap keeps their streaks (a loss limit dies to a streak, not to an average).
//
// Only those figures, the trades a day and the risk asked leave for LuxAlgo: never an id, the account's value or a
// name. A knock-out, or a sale past the stop, is below -1 R, and said so. It reads and sends nothing: its caller does.
package propfirm

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	// Fewer trades than leastTrades LuxAlgo does not take; it recommends advisedTrades or more.
	leastTrades, advisedTrades = 10, 100
	// bar is what the answer is read against: a pass per attempt of one in two (LuxAlgo's own default).
	bar                 = 0.5
	leastRisk, mostRisk = 0.1, 5.0
	leastAccount        = 1_000
	mostAccount         = 1_000_000
	// DefaultRisk is the risk per trade, in percent of the balance, when none is asked.
	DefaultRisk = 0.5
	// File is where a run's folder keeps its last check.
	File = "propfirms.json"
)

var productTypes = []string{"futures", "cfd"}

// Figures are what a run says of itself for the simulator.
type Figures struct {
	Stoploss                any // the run's stoploss_percent, as its settings hold it
	Days                    int
	PerDay, WinRate         float64
	AverageWin, AverageLoss *float64 // in R
	Series                  []float64
	Notes                   []string
}

// Object is the figures as they are answered, the series last but the notes.
func (f *Figures) Object() *pyjson.Object {
	return pyjson.Obj("stoploss_percent", f.Stoploss, "trades", len(f.Series), "days", f.Days, "trades_per_day", f.PerDay,
		"win_rate", f.WinRate, "average_win_r", pyjson.OrNull(f.AverageWin), "average_loss_r", pyjson.OrNull(f.AverageLoss),
		"r_series", f.Series, "notes", f.Notes)
}

func text(o *pyjson.Object, key string) string {
	found, _ := o.Get(key).(string)
	return found
}

// series is each closed trade's result over the stop-loss it risked, in the order the trades closed.
func series(trades []*pyjson.Object, stoploss any) ([]float64, error) {
	stop, is := pyjson.Number(stoploss)
	if !is || stop == 0 {
		return nil, refuse.Invalidf("This run has no stop-loss: there is no risk to count its trades in R")
	}
	risk := math.Abs(stop)
	var closed []*pyjson.Object
	for _, trade := range trades {
		if _, is := pyjson.Real(trade.Get("performance_percent")); is {
			closed = append(closed, trade)
		}
	}
	filled := func(trade *pyjson.Object) string {
		exit, _ := trade.Get("exit").(*pyjson.Object)
		return text(exit, "filled_at")
	}
	slices.SortStableFunc(closed, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(filled(a), filled(b)), cmp.Compare(text(a, "day"), text(b, "day")))
	})
	found := make([]float64, len(closed))
	for i, trade := range closed {
		result, _ := pyjson.Real(trade.Get("performance_percent"))
		found[i] = pynum.Round(result/risk, 4)
	}
	if len(found) < leastTrades {
		return nil, refuse.Invalidf("LuxAlgo's simulator takes %d trades at least: this run made %d", leastTrades, len(found))
	}
	return found, nil
}

// Of is what a run says of itself for the simulator, from its trades, its days and the settings it was made with: its
// R-series, its trades a day, and how far to trust them. A run that cannot be checked is refused in words.
func Of(trades, days []*pyjson.Object, settings *pyjson.Object) (*Figures, error) {
	found, err := series(trades, settings.Get("stoploss_percent"))
	if err != nil {
		return nil, err
	}
	f := &Figures{Stoploss: settings.Get("stoploss_percent"), Series: found, Notes: []string{}}
	for _, day := range days {
		if text(day, "status") == "tested" {
			f.Days++
		}
	}
	f.PerDay = pynum.Round(float64(len(found))/float64(max(1, f.Days)), 3)
	var wins, losses []float64
	beyond := 0
	for _, value := range found {
		if value > 0 {
			wins = append(wins, value)
		} else if value <= 0 {
			losses = append(losses, value)
		}
		if value < -1 {
			beyond++
		}
	}
	f.WinRate = pynum.Round(float64(len(wins))/float64(len(found)), 4)
	average := func(values []float64) *float64 {
		if len(values) == 0 {
			return nil
		}
		mean := pynum.Round(pynum.Sum(values)/float64(len(values)), 4)
		return &mean
	}
	f.AverageWin, f.AverageLoss = average(wins), average(losses)
	if len(found) < advisedTrades {
		f.Notes = append(f.Notes, strconv.Itoa(len(found))+" trades: LuxAlgo advises a hundred or more for its bootstrap")
	}
	if beyond > 0 {
		f.Notes = append(f.Notes, counted.Of(beyond, "trade")+
			" lost more than the stop (a knock-out, or a sale past it): below -1 R")
	}
	return f, nil
}

// Request is the arguments of LuxAlgo's propfirms_validate_strategy: the figures, the risk asked and the challenges'
// scope. An account size is nil when none is asked.
func (f *Figures) Request(riskPercent float64, productType string, accountMin, accountMax *float64) (*pyjson.Object, error) {
	if !slices.Contains(productTypes, productType) {
		return nil, refuse.Invalidf("A product type is one of %s", strings.Join(productTypes, ", "))
	}
	if !(leastRisk <= riskPercent && riskPercent <= mostRisk) {
		return nil, refuse.Invalidf("The risk per trade is from %s %% to %s %% of the balance",
			pynum.Repr(leastRisk), pynum.Repr(mostRisk))
	}
	for _, size := range []*float64{accountMin, accountMax} {
		if size != nil && !(leastAccount <= *size && *size <= mostAccount) {
			return nil, refuse.Invalidf("An account size is from %s to %s",
				pynum.GroupedInt(leastAccount), pynum.GroupedInt(mostAccount))
		}
	}
	arguments := pyjson.Obj("rSeries", f.Series, "tradesPerDay", f.PerDay, "riskMode", "percent-of-balance",
		"riskValue", riskPercent, "productType", productType, "minPassPerAttempt", bar)
	if accountMin != nil {
		arguments.Set("accountSizeMin", *accountMin)
	}
	if accountMax != nil {
		arguments.Set("accountSizeMax", *accountMax)
	}
	return arguments, nil
}

// Kept is what a run's folder keeps of a check, and what is answered: what was asked and the figures without their
// series, and LuxAlgo's answer.
func (f *Figures) Kept(at time.Time, arguments *pyjson.Object, answer any) *pyjson.Object {
	asked, figures := arguments.Clone(), f.Object()
	asked.Delete("rSeries")
	figures.Delete("r_series")
	return pyjson.Obj("asked_at", at.UTC().Format("2006-01-02T15:04:05Z"), "bar", bar, "asked", asked, "figures", figures,
		"answer", answer)
}
