// Package prices works out what the pages show of recorded ten-second bars: what each day says, when the spread is wide,
// which instruments were left without a quote and the range bars of a chart. The bars themselves are internal/bars'.
package prices

import (
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The spread is looked at by slots of this many minutes of the day.
const spreadSlot = 30

const quarter = 900

// localTime says where a moment falls in the trading timezone: its day, its minute of the day, and whether it is trading
// time. Worked out once per quarter of an hour, the steps any timezone offset is made of, not once per bar.
type localTime struct {
	zone    *time.Location
	trading func(time.Time) bool
	known   map[int64]quarterOf
}

type quarterOf struct {
	day     pytime.Date
	minute  int
	trading bool
}

func (l *localTime) at(t int64) quarterOf {
	start := t - (t%quarter+quarter)%quarter
	known, is := l.known[start]
	if !is {
		moment := time.Unix(start, 0).UTC()
		local := moment.In(l.zone)
		known = quarterOf{day: pytime.DateOf(local), minute: local.Hour()*60 + local.Minute(), trading: l.trading != nil && l.trading(moment)}
		if l.known == nil {
			l.known = map[int64]quarterOf{}
		}
		l.known[start] = known
	}
	known.minute += int((t - start) / 60)
	return known
}

// tradingSeconds is how long a day was trading time, a quarter of an hour at a time (23 or 25 hours on the days the clocks
// change).
func (l *localTime) tradingSeconds(day pytime.Date) int64 {
	var seconds int64
	end := day.Add(1).Localize(0, 0, 0, l.zone)
	for moment := day.Localize(0, 0, 0, l.zone); moment.Before(end); moment = moment.Add(quarter * time.Second) {
		if l.trading(moment.UTC()) {
			seconds += quarter
		}
	}
	return seconds
}

type dayFigures struct {
	first, last             int64
	open, high, low, close  float64
	count, trading, updates int64
	spreadSum, widest       float64
	spreads, withoutAsk     int64
}

// Daily says of each day of a period, of the trading timezone, what its ten-second bars show. It is fed a page of rows at
// a time: the bars of a month are never all held at once.
type Daily struct {
	time localTime
	// An instrument quoted with one price (the recorder's index) has no spread to speak of.
	spread bool
	days   map[pytime.Date]*dayFigures
}

// NewDaily are the figures of no day yet.
func NewDaily(zone *time.Location, trading func(time.Time) bool, spread bool) *Daily {
	return &Daily{time: localTime{zone: zone, trading: trading}, spread: spread, days: map[pytime.Date]*dayFigures{}}
}

// Add takes a page of rows.
func (d *Daily) Add(rows bars.Rows) {
	for i, t := range rows.Start {
		at := d.time.at(t)
		f := d.days[at.day]
		if f == nil {
			f = &dayFigures{first: t, open: rows.Bid.Open[i], high: rows.Bid.High[i], low: rows.Bid.Low[i]}
			d.days[at.day] = f
		}
		f.last, f.close = t, rows.Bid.Close[i]
		if rows.Bid.High[i] > f.high {
			f.high = rows.Bid.High[i]
		}
		if rows.Bid.Low[i] < f.low {
			f.low = rows.Bid.Low[i]
		}
		f.count++
		f.updates += rows.Updates[i]
		if at.trading {
			f.trading++
		}
		switch ask := rows.Ask.Close[i]; {
		case bars.IsMissing(ask):
			f.withoutAsk++
		case d.spread:
			spread := ask - rows.Bid.Close[i]
			f.spreadSum += spread
			if f.spreads == 0 || spread > f.widest {
				f.widest = spread
			}
			f.spreads++
		}
	}
}

// Result is a line a day, oldest first.
func (d *Daily) Result() []*pyjson.Object {
	days := make([]pytime.Date, 0, len(d.days))
	for day := range d.days {
		days = append(days, day)
	}
	slices.SortFunc(days, pytime.Date.Compare)
	found := make([]*pyjson.Object, 0, len(days))
	for _, day := range days {
		f, seconds := d.days[day], d.time.tradingSeconds(day)
		var average, widest, covered any
		if f.spreads > 0 {
			average, widest = f.spreadSum/float64(f.spreads), f.widest
		}
		// The share of the day's trading time that has a bar: a bar is ten seconds.
		if seconds > 0 {
			covered = min(1.0, float64(f.trading*bars.Seconds)/float64(seconds))
		}
		found = append(found, pyjson.Obj(
			"day", day.String(), "first", utcText(f.first), "last", utcText(f.last), "bars", f.count, "updates", f.updates,
			"open", f.open, "high", f.high, "low", f.low, "close", f.close,
			"change", f.close-f.open, "change_percent", percent(f.close-f.open, f.open),
			"range", f.high-f.low, "range_percent", percent(f.high-f.low, f.open),
			"spread_average", average, "spread_widest", widest, "without_ask", f.withoutAsk,
			"trading_seconds", seconds, "covered", covered,
		))
	}
	return found
}

func utcText(t int64) string { return time.Unix(t, 0).UTC().Format(pytime.Zulu) }

func percent(part, whole float64) any {
	if whole == 0 {
		return nil
	}
	return float64(100*part) / whole
}

type slotFigures struct {
	count, spreads, withoutAsk int64
	sum, widest                float64
}

// BySlot is the spread of the bars that have an ask, by slots of half an hour of the day of the trading timezone: when an
// instrument is dear to trade. Fed a page of rows at a time, as Daily.
type BySlot struct {
	time  localTime
	slots [24 * 60 / spreadSlot]slotFigures
}

// NewBySlot has seen no bar yet.
func NewBySlot(zone *time.Location) *BySlot { return &BySlot{time: localTime{zone: zone}} }

// Add takes a page of rows.
func (s *BySlot) Add(rows bars.Rows) {
	for i, t := range rows.Start {
		slot := s.time.at(t).minute / spreadSlot
		f := &s.slots[slot]
		f.count++
		ask := rows.Ask.Close[i]
		if bars.IsMissing(ask) {
			f.withoutAsk++
			continue
		}
		spread := ask - rows.Bid.Close[i]
		f.sum += spread
		if f.spreads == 0 || spread > f.widest {
			f.widest = spread
		}
		f.spreads++
	}
}

// Result is a line a slot that had a bar, in the order of the day.
func (s *BySlot) Result() []*pyjson.Object {
	found := []*pyjson.Object{}
	for slot, f := range s.slots {
		if f.count == 0 {
			continue
		}
		var average, widest any
		if f.spreads > 0 {
			average, widest = f.sum/float64(f.spreads), f.widest
		}
		found = append(found, pyjson.Obj(
			"slot", fmt.Sprintf("%02d:%02d", slot*spreadSlot/60, slot*spreadSlot%60), "bars", f.count,
			"spread_average", average, "spread_widest", widest, "without_ask", f.withoutAsk,
		))
	}
	return found
}
