package livecheck

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// leastMeasures are the live entries a value is measured on before the calibrated run takes it.
const leastMeasures = 10

// The settings a calibrated run changes, in the order they are said.
var calibratedSettings = []string{"signal_delay_seconds", "execution", "capital"}

// measure is what some live trades measured of one thing.
type measure struct {
	count       int
	median, p90 any
}

func measured(trades []*Trade, of func(*Measured) *float64) measure {
	var kept []float64
	for _, trade := range trades {
		if trade.Real != nil {
			if x := of(trade.Real); x != nil {
				kept = append(kept, *x)
			}
		}
	}
	slices.SortStableFunc(kept, cmp.Compare[float64])
	if len(kept) == 0 {
		return measure{}
	}
	at := min(len(kept)-1, int(math.Ceil(0.9*float64(len(kept))))-1)
	return measure{len(kept), pynum.Round(pynum.MedianSorted(kept), 3), pynum.Round(kept[at], 3)}
}

func (m measure) object() *pyjson.Object {
	return pyjson.Obj("count", m.count, "median", m.median, "p90", m.p90)
}

// Calibration is what the calibrated run changes of its template, measured on the rule's live trades and WATA's orders,
// and why what it keeps is kept.
type Calibration struct {
	Values   *pyjson.Object // the settings measured
	Template *pyjson.Object // what the template has of the settings a calibrated run changes
	Measured *pyjson.Object
	Said     []string
}

// Object is the calibration as it is kept and answered.
func (c *Calibration) Object() *pyjson.Object {
	return pyjson.Obj("values", c.Values, "template", c.Template, "measured", c.Measured, "said", c.Said)
}

// Changes are the values that differ from the template's: the settings the run changes.
func (c *Calibration) Changes() *pyjson.Object {
	changes := &pyjson.Object{}
	for name, value := range c.Values.All() {
		if !pyjson.Equal(c.Template.Get(name), value) {
			changes.Set(name, value)
		}
	}
	return changes
}

// Calibrate measures the signal's delay (from the bar's close to the purchase leaving, from 10 entries on) on the live
// trades, takes fills drawn from WATA's own orders when enough were measured (missing names what was not), and the
// account WATA holds (balance, nil when not known). template are the settings of the run it is made from.
func Calibrate(live []*Trade, missing []string, balance *float64, template *pyjson.Object) *Calibration {
	delays := measured(live, func(m *Measured) *float64 { return m.OrderSeconds })
	values := &pyjson.Object{}
	said := []string{}
	kept := func(name, otherwise string) string {
		if template.Has(name) {
			return pytext.Str(template.Get(name))
		}
		return otherwise
	}
	if delays.count >= leastMeasures {
		median := delays.median.(float64)
		if !(median > 0) {
			median = 0
		}
		values.Set("signal_delay_seconds", pynum.Round(median, 1))
	} else {
		said = append(said, "The signal's delay keeps the backtest's "+kept("signal_delay_seconds", "None")+" s: "+
			strconv.Itoa(delays.count)+" of "+strconv.Itoa(leastMeasures)+" live entries measured")
	}
	if len(missing) > 0 {
		said = append(said, "The fills stay "+kept("execution", "fixed")+": too few of WATA's orders were measured ("+
			strings.Join(missing, ", ")+")")
	} else {
		values.Set("execution", "measured")
	}
	if balance != nil && *balance > 0 {
		values.Set("capital", pynum.Round(*balance, 2))
	} else {
		said = append(said, "The account stays the backtest's "+kept("capital", "None")+" €: WATA's is not known")
	}
	of := &pyjson.Object{}
	for _, name := range calibratedSettings {
		of.Set(name, template.Get(name))
	}
	return &Calibration{Values: values, Template: of, Said: said, Measured: pyjson.Obj(
		"signal_delay_seconds", delays.object(),
		"entry_slippage_percent", measured(live, func(m *Measured) *float64 { return m.EntrySlippage }).object(),
		"exit_slippage_percent", measured(live, func(m *Measured) *float64 { return m.ExitSlippage }).object(),
		"trades", len(live),
	)}
}
