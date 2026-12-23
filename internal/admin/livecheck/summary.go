package livecheck

import (
	"math"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// The sums of a track are Python's: a whole 0 where there was nothing to add.

func add(a, b pynum.Number) pynum.Number {
	if a.IsWhole() && b.IsWhole() {
		return pynum.Whole(int64(a.Float() + b.Float()))
	}
	return pynum.Real(a.Float() + b.Float())
}

func less(a, b pynum.Number) pynum.Number {
	if a.IsWhole() && b.IsWhole() {
		return pynum.Whole(int64(a.Float() - b.Float()))
	}
	return pynum.Real(a.Float() - b.Float())
}

func round3(n pynum.Number) pynum.Number {
	if n.IsWhole() {
		return n
	}
	return pynum.Real(pynum.Round(n.Float(), 3))
}

// gapClosed is the share of the gap between the backtest and live that the calibrated run closes; false without a gap.
func gapClosed(backtest, calibrated, live float64) (float64, bool) {
	gap := live - backtest
	if math.Abs(gap) < 0.01 {
		return 0, false
	}
	return pynum.Round(100*(1-math.Abs(live-calibrated)/math.Abs(gap)), 1), true
}

// added is a step of the bridge over the days that have it.
type added struct {
	from, to   string
	days       int
	start, end Summed
	buckets    map[string]*Bucket
}

func addUp(total *added, part *Segment) *added {
	if part == nil {
		return total
	}
	if total == nil {
		total = &added{from: part.From, to: part.To, days: 1, start: part.Start.Summed, end: part.End.Summed,
			buckets: map[string]*Bucket{}}
		for _, b := range part.Buckets {
			total.buckets[b.ID] = &Bucket{ID: b.ID, Label: b.Label, Points: b.Points, Trades: b.Trades}
		}
		return total
	}
	total.days++
	for _, side := range []struct {
		into *Summed
		from Summed
	}{{&total.start, part.Start.Summed}, {&total.end, part.End.Summed}} {
		side.into.Trades += side.from.Trades
		side.into.Sum = round3(add(side.into.Sum, side.from.Sum))
	}
	for _, b := range part.Buckets {
		found := total.buckets[b.ID]
		if found == nil {
			found = &Bucket{ID: b.ID, Label: b.Label}
			total.buckets[b.ID] = found
		}
		found.Points = pynum.Round(found.Points+b.Points, 3)
		found.Trades += b.Trades
	}
	return total
}

func (a *added) object(order []bucket) any {
	if a == nil {
		return nil
	}
	found := []*pyjson.Object{}
	for _, kind := range order {
		if b := a.buckets[kind.id]; b != nil {
			found = append(found, pyjson.Obj("id", b.ID, "label", b.Label, "points", b.Points, "trades", b.Trades))
		}
	}
	return pyjson.Obj("from", a.from, "to", a.to, "days", a.days,
		"start", pyjson.Obj("trades", a.start.Trades, "sum", a.start.Sum),
		"end", pyjson.Obj("trades", a.end.Trades, "sum", a.end.Sum), "buckets", found)
}

// Summary is the days together: each track's trades and results over the days it is there, the bridge's segments
// summed over the days both their tracks are there, how far the replay raised the engine's signals, and how much of
// the gap between the backtest and live the calibrated run closes.
func Summary(days []*Day) *pyjson.Object {
	tracks := &pyjson.Object{}
	for _, name := range allTracks {
		count, traded, level := 0, 0, 1.0
		sum := pynum.Whole(0)
		var sums []float64
		for _, day := range days {
			f, has := day.Figures[name]
			if !has {
				continue
			}
			count++
			level = float64(level * max(0.0, 1+f.Compounded/100))
			traded += f.Trades
			if !f.Sum.IsWhole() {
				sums = append(sums, f.Sum.Float())
			}
		}
		if count == 0 {
			continue
		}
		if len(sums) > 0 {
			sum = pynum.Real(pynum.Round(pynum.Sum(sums), 3))
		}
		var mean any
		if traded > 0 {
			mean = pynum.Round(sum.Float()/float64(traded), 3)
		}
		tracks.Set(name, pyjson.Obj("days", count, "trades", traded, "sum", sum, "mean", mean,
			"compounded", pynum.Round((level-1)*100, 3)))
	}
	var paper, live *added
	var closed struct {
		days   int
		trades [3]int
		sums   [3]float64
	}
	var agreed Agreement
	agreedDays := 0
	for _, day := range days {
		paper = addUp(paper, day.Bridge.ToPaper)
		live = addUp(live, day.Bridge.ToLive)
		if part := day.Bridge.Calibrated; part != nil {
			closed.days++
			for i, one := range []Total{part.Backtest, part.Calibrated, part.Live} {
				closed.trades[i] += one.Trades
				closed.sums[i] = pynum.Round(closed.sums[i]+one.Sum.Float(), 3)
			}
		}
		if a := day.Agreement; a != nil {
			agreedDays++
			agreed.SameBar += a.SameBar
			agreed.OtherBar += a.OtherBar
			agreed.NotReplayed += a.NotReplayed
			agreed.NotRaised += a.NotRaised
		}
	}
	var agreement, calibrated any
	if agreedDays > 0 {
		raised := agreed.SameBar + agreed.OtherBar + agreed.NotReplayed
		var percent any
		if raised > 0 {
			percent = pynum.Round(float64(100*agreed.SameBar)/float64(raised), 1)
		}
		agreement = pyjson.Obj("days", agreedDays, "same_bar", agreed.SameBar, "other_bar", agreed.OtherBar,
			"not_replayed", agreed.NotReplayed, "not_raised", agreed.NotRaised, "raised", raised, "same_bar_percent", percent)
	}
	if closed.days > 0 {
		o := pyjson.Obj("days", closed.days)
		for i, name := range []string{Backtest, Calibrated, Live} {
			o.Set(name, pyjson.Obj("trades", closed.trades[i], "sum", closed.sums[i]))
		}
		var percent any
		if x, has := gapClosed(closed.sums[0], closed.sums[1], closed.sums[2]); has {
			percent = x
		}
		calibrated = o.Set("closed_percent", percent)
	}
	return pyjson.Obj("tracks", tracks, "to_paper", paper.object(toPaper), "to_live", live.object(toLive),
		"calibrated", calibrated, "agreement", agreement)
}
