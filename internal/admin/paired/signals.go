package paired

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Side is a run as it is paired with another of the same signals: what became of each, and its trades.
type Side struct{ Signals, Trades []*pyjson.Object }

// Bought is an entry signal that bought in one of the runs at least: its trade in each, nil where it bought nothing.
type Bought struct {
	Signal     *pyjson.Object // as the run it bought in has it, the one's when it bought in both
	One, Other *pyjson.Object
}

// Signals are two runs of the same signals, trade by trade, until each day parts ways: at the first signal that bought in
// one of them alone because of what came before it. From there on the two are no longer in the same place (one holds a
// position, reached its day's target, has other money), so nothing is paired.
type Signals struct {
	Both []Bought
	// Left are the signals that bought in one run and which the rule that tells the two apart left out in the other. The
	// day goes on being compared.
	Left []Bought
	// After are the trades of either run from where its day parted.
	After []Bought
	// Parted has the moment of it, by day.
	Parted map[string]string
}

// signalKey names a signal whichever run it is in: the id it was received under, else its bar and the alert's title.
func signalKey(signal *pyjson.Object) string {
	if id := signal.Text("signal_uuid"); id != "" {
		return id
	}
	if bar, title := signal.Text("bar_time"), signal.In("alert").Text("title"); bar != "" && title != "" {
		return bar + "|" + title
	}
	return signal.Text("arrived_at") + "|" + signal.Text("action")
}

func (s Side) tradeOf(signal *pyjson.Object) *pyjson.Object {
	if signal.Get("trade_id") == nil {
		return nil
	}
	i := slices.IndexFunc(s.Trades, func(trade *pyjson.Object) bool { return trade.Get("id") == signal.Get("trade_id") })
	if i < 0 {
		return nil
	}
	return s.Trades[i]
}

// BySignal pairs the trades of two runs of the same signals. leftOut says of a signal that bought nothing that it is the
// rule itself which left it out.
func BySignal(one, other Side, leftOut func(signal *pyjson.Object) bool) *Signals {
	type entry struct {
		signals [2]*pyjson.Object
		key     string
	}
	var entries []*entry
	named := map[string]*entry{}
	for side, run := range []Side{one, other} {
		for _, signal := range run.Signals {
			if !simulated.Enters(signal.Text("action")) || signal.Get("fate") == simulated.NotASignal {
				continue
			}
			key := signalKey(signal)
			of := named[key]
			if of == nil || of.signals[side] != nil { // two of one name are two
				of = &entry{key: key}
				named[key] = of
				entries = append(entries, of)
			}
			of.signals[side] = signal
		}
	}
	said := func(e *entry) *pyjson.Object {
		if e.signals[0] != nil {
			return e.signals[0]
		}
		return e.signals[1]
	}
	slices.SortStableFunc(entries, func(a, b *entry) int {
		return cmp.Compare(said(a).Text("arrived_at"), said(b).Text("arrived_at"))
	})
	found := &Signals{Parted: map[string]string{}}
	for _, e := range entries {
		bought := Bought{Signal: said(e), One: one.tradeOf(e.signals[0]), Other: other.tradeOf(e.signals[1])}
		if bought.One == nil && bought.Other == nil {
			continue
		}
		day := pytext.Str(bought.Signal.Get("day"))
		missed := e.signals[0]
		if bought.One != nil {
			missed = e.signals[1]
		}
		switch {
		case found.Parted[day] != "":
			found.After = append(found.After, bought)
		case bought.One != nil && bought.Other != nil:
			found.Both = append(found.Both, bought)
		case missed != nil && leftOut(missed):
			found.Left = append(found.Left, bought)
		default:
			found.Parted[day] = bought.Signal.Text("arrived_at")
			found.After = append(found.After, bought)
		}
	}
	return found
}

// Difference is what the one run's trade of a signal made more than the other's: in points of the turbo, and in euros, each
// on its own account.
func (b *Bought) Difference() (points, euros float64) {
	real := func(trade *pyjson.Object, key string) float64 {
		x, _ := pyjson.Real(trade.Get(key))
		return x
	}
	return real(b.One, "performance_percent") - real(b.Other, "performance_percent"), real(b.One, "profit_loss") - real(b.Other, "profit_loss")
}
