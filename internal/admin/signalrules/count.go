package signalrules

import (
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// How many bars the TA engine runs a rule's script on. Each day at restart_time (UTC) the engine starts every rule again on
// the bars of its days of history before that moment, each of 24 hours (a weekend or a holiday counts, and brings no bar).
// It runs the script over them once, its alerts never sent, then adds each new bar until the next restart.
const (
	daySeconds = 86_400
	// shownDays are the engine days counted before the last restart: a week, its weekend included.
	shownDays = 7
	// decimalsRows are those the engine reads an instrument's decimals from when the feed has none.
	decimalsRows = 2000
)

// lastRestart is the last restart_time at or before now, in seconds since 1970, as the engine finds it.
func lastRestart(now float64, restartMinute int) int64 {
	restart := int64(now) - pynum.ModInt(int64(now), daySeconds) + int64(restartMinute)*60
	if float64(restart) > now {
		restart -= daySeconds
	}
	return restart
}

// HistoryCount is a rule's bars counted from the rows of its epic: those the engine makes from the rule's start (its days
// before the last restart), and those of each of the last engine days. The bars are made by the engine's own builders, from
// the rule's own start: what is counted is what the engine would load, which its own test holds.
type HistoryCount struct {
	start, restart int64
	now            float64

	AtRestart, Loaded int // what the engine loaded at its last restart, and what it runs on now
	dayBars           [shownDays]int
}

// CountHistory begins the count of a rule of some days of history, its engine starting every rule again at that minute of the
// day (UTC).
func CountHistory(days, restartMinute int, now float64) *HistoryCount {
	restart := lastRestart(now, restartMinute)
	return &HistoryCount{start: restart - int64(days)*daySeconds, restart: restart, now: now}
}

// First is where the rows are read from: the rule's start, or the first engine day counted.
func (c *HistoryCount) First() int64 { return min(c.start, c.restart-shownDays*daySeconds) }

// Count reads the rows from First to now, in time order, decimals being those the feed gives, nil for none.
func (c *HistoryCount) Count(chart pine.Bars, side bars.Side, decimals *int, rows bars.Rows) error {
	if rows.Len() == 0 {
		return nil
	}
	found := 0
	if decimals != nil {
		found = *decimals
	} else {
		found = bars.Decimals(bars.LeastDecimals, rows.Bid.Close[:min(rows.Len(), decimalsRows)])
	}
	rule, err := chart.Series(side, found)
	if err != nil {
		return err
	}
	// From the same moment, the same bars.
	days, same := rule, c.First() == c.start
	if !same {
		if days, err = chart.Series(side, found); err != nil {
			return err
		}
	}
	now := int64(c.now)
	if same {
		c.tally(rule.Add(nil, rows, 0), true, true)
		c.tally(rule.Add(nil, bars.Rows{}, now), true, true)
		return nil
	}
	c.tally(rule.Add(nil, rows.Slice(rows.From(c.start), rows.Len()), 0), true, false)
	c.tally(days.Add(nil, rows, 0), false, true)
	// The bar of time still open, once every ten seconds of it before now is in.
	c.tally(rule.Add(nil, bars.Rows{}, now), true, false)
	c.tally(days.Add(nil, bars.Rows{}, now), false, true)
	return nil
}

func (c *HistoryCount) tally(made []bars.Candle, rule, days bool) {
	for _, bar := range made {
		closed := float64(bar.CloseTime) / 1000
		if rule {
			c.Loaded++
			if closed <= float64(c.restart) {
				c.AtRestart++
			}
		}
		if days && closed <= float64(c.restart) {
			// The engine day (restart to restart) it closed in, if it is one of those counted.
			if back := int(pynum.FloorDiv(float64(c.restart)-closed, daySeconds)); back < shownDays {
				c.dayBars[shownDays-1-back]++
			}
		}
	}
}

// engineDays are those counted, the oldest first: the start and end of each, and its bars.
func (c *HistoryCount) engineDays() []any {
	days := make([]any, shownDays)
	for i, count := range c.dayBars {
		days[i] = pyjson.Obj("start", moment(float64(c.restart-int64(shownDays-i)*daySeconds)),
			"end", moment(float64(c.restart-int64(shownDays-1-i)*daySeconds)), "bars", count)
	}
	return days
}

func moment(seconds float64) any { return pytime.ISO(pytime.FromTimestamp(seconds, time.UTC)) }
