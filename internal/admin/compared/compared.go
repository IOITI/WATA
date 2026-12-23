// Package compared sets a signal rule's signals beside others of the same day, paired by action and time: what WATA's
// engine raised against what the trader received from anywhere else, or one track of the live check against another.
// It reads nothing: its callers hand both sides over.
//
// TradingView's signal_timestamp is the open of the bar that raised the alert ({{time}} in its messages), WATA's
// bar_time the same of its own bar: the two are paired when their actions agree and their times are within the
// tolerance. Each signal is paired once, with the nearest one that agrees; what stays alone is said to be WATA's only,
// or TradingView's only.
package compared

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

var timeframe = regexp.MustCompile(`^([1-9][0-9]{0,5})([Ss]?)$`)

// The shortest and the longest bar of time WATA makes, in seconds.
const leastBar, mostBar = 10, 86_400

// DefaultTolerance is the seconds two signals may be apart and still be paired, for a rule's bars: two bars of its
// length; five minutes for range bars, whose bars are not of the same time.
func DefaultTolerance(bars *pyjson.Object) int {
	if kind, _ := bars.Get("type").(string); kind != "time" {
		return 300
	}
	name, _ := bars.Get("timeframe").(string)
	if found := timeframe.FindStringSubmatch(name); found != nil {
		seconds, _ := strconv.Atoi(found[1])
		if found[2] == "" {
			seconds *= 60
		}
		if seconds >= leastBar && seconds <= mostBar {
			return 2 * seconds
		}
	}
	return 2 * 60
}

// Signal is what pairing reads of one: the moment of its bar and its action, "" without one.
type Signal struct {
	At     time.Time
	Action string
}

// Match is a row: the places of the two signals in their lists, -1 for the side that has none, and the seconds the
// other's moment is after ours, when both are there.
type Match struct {
	Ours, Theirs int
	Delta        int
}

// same is an action as it is paired: a close that names its side is the same as a close of the position.
func same(action string) string {
	if action == "close-long" || action == "close-short" {
		return "close-position"
	}
	return action
}

// Pair pairs ours with theirs within tolerance seconds, and gives a row for each, in time order. Ours without an
// action are left out.
func Pair(ours, theirs []Signal, tolerance int) []Match {
	inOrder := func(signals []Signal) []int {
		places := make([]int, len(signals))
		for i := range places {
			places[i] = i
		}
		slices.SortStableFunc(places, func(a, b int) int { return signals[a].At.Compare(signals[b].At) })
		return places
	}
	others := inOrder(theirs)
	taken := make([]bool, len(theirs))
	rows := []Match{}
	for _, mine := range inOrder(ours) {
		if ours[mine].Action == "" {
			continue
		}
		at := pytime.Timestamp(ours[mine].At)
		best, delta := -1, 0.0
		for _, other := range others {
			if taken[other] || same(theirs[other].Action) != same(ours[mine].Action) {
				continue
			}
			apart := pytime.Timestamp(theirs[other].At) - at
			if math.Abs(apart) <= float64(tolerance) && (best < 0 || math.Abs(apart) < math.Abs(delta)) {
				best, delta = other, apart
			}
		}
		if best >= 0 {
			taken[best] = true
		}
		rows = append(rows, Match{Ours: mine, Theirs: best, Delta: int(pynum.RoundInt(delta))})
	}
	for _, other := range others {
		if !taken[other] {
			rows = append(rows, Match{Ours: -1, Theirs: other})
		}
	}
	moment := func(m Match) time.Time {
		if m.Ours >= 0 {
			return ours[m.Ours].At
		}
		return theirs[m.Theirs].At
	}
	slices.SortStableFunc(rows, func(a, b Match) int { return moment(a).Compare(moment(b)) })
	return rows
}

// Comparison is a day's two sides set side by side.
type Comparison struct {
	Tolerance                         int
	Rows                              []Row
	Paired, OnlyWATA, OnlyTradingView int
}

// Row is a pair, or a signal that stayed alone (the other side nil). At is the moment as its signal holds it.
type Row struct {
	At                time.Time
	Action            any
	WATA, TradingView *pyjson.Object
	Delta             *int // seconds, when both are there
}

// Compare sets WATA's signals (each with action and bar_time) beside TradingView's (action and signal_timestamp), as
// their rows are read from the database: one without its moment, a time.Time, is left out.
func Compare(wata, tradingview []*pyjson.Object, tolerance int) Comparison {
	read := func(rows []*pyjson.Object, column string) (kept []*pyjson.Object, signals []Signal) {
		for _, row := range rows {
			if at, is := row.Get(column).(time.Time); is {
				action, _ := row.Get("action").(string)
				kept, signals = append(kept, row), append(signals, Signal{at, action})
			}
		}
		return kept, signals
	}
	ours, mine := read(wata, "bar_time")
	theirs, other := read(tradingview, "signal_timestamp")
	found := Comparison{Tolerance: tolerance, Rows: []Row{}}
	for _, match := range Pair(mine, other, tolerance) {
		row := Row{}
		if match.Theirs >= 0 {
			row.TradingView = theirs[match.Theirs]
			row.At, row.Action = other[match.Theirs].At, row.TradingView.Get("action")
		}
		if match.Ours >= 0 {
			row.WATA = ours[match.Ours]
			row.At, row.Action = mine[match.Ours].At, row.WATA.Get("action")
		}
		switch {
		case row.WATA != nil && row.TradingView != nil:
			delta := match.Delta
			row.Delta = &delta
			found.Paired++
		case row.WATA != nil:
			found.OnlyWATA++
		default:
			found.OnlyTradingView++
		}
		found.Rows = append(found.Rows, row)
	}
	return found
}

// Object is the comparison as it is answered.
func (c Comparison) Object() *pyjson.Object {
	rows := make([]*pyjson.Object, len(c.Rows))
	side := func(signal *pyjson.Object) any {
		if signal == nil {
			return nil
		}
		return signal
	}
	for i, row := range c.Rows {
		rows[i] = pyjson.Obj("at", row.At, "action", row.Action, "wata", side(row.WATA), "tradingview", side(row.TradingView),
			"delta_seconds", pyjson.OrNull(row.Delta))
	}
	return pyjson.Obj("tolerance_seconds", c.Tolerance, "rows", rows, "paired", c.Paired, "only_wata", c.OnlyWATA,
		"only_tradingview", c.OnlyTradingView)
}
