package tools

// What a backtest Claude asks for must stay within, checked before anything is queued: an open experiment of the journal,
// Claude's share of the line, the day's budget of runs, the days a request simulates (its trading days, which weekends and
// the closed dates are not), the disk left free, and the lock box.

import (
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

func (r *Research) openExperiment(id string) (*experiments.Experiment, error) {
	found, err := r.Journal.Get(id)
	if err != nil {
		return nil, err
	}
	if found.Verdict != "" {
		return nil, refuse.NotPossiblef("Experiment %s is concluded (%s): open a new one with exp_new", id, found.Verdict)
	}
	return found, nil
}

func periodOfBody(body *pyjson.Object) (first, last pytime.Date, err error) {
	var from, to error
	said := func(key string) (pytime.Date, error) {
		text, is := body.Get(key).(string)
		if !is {
			return pytime.Date{}, refuse.NotPossiblef("no date")
		}
		return pytime.ParseDate(text)
	}
	first, from = said("from")
	last, to = said("to")
	if from != nil || to != nil {
		return first, last, refuse.NotPossiblef(`The request names its period: "from" and "to", YYYY-MM-DD`)
	}
	return first, last, nil
}

// tradingDays are the days of a period a run may trade: its weekdays, less the closed dates of the live configuration
// (DD/MM/YYYY, as the trader reads them).
func (r *Research) tradingDays(first, last pytime.Date) (int64, error) {
	live, err := r.Backtests.Live(nil)
	if err != nil {
		return 0, err
	}
	days := int64(0)
	for day := first; !day.After(last); day = day.Add(1) {
		if !day.Weekend() && !slices.Contains(live.ClosedDates, day.Format("02/01/2006")) {
			days++
		}
	}
	return max(1, days), nil
}

// times is a product of a count of days or cells (never under zero) by another number, held within an int64.
func times(a, b int64) int64 {
	switch {
	case a != 0 && b > math.MaxInt64/a:
		return math.MaxInt64
	case a != 0 && b < math.MinInt64/a:
		return math.MinInt64
	}
	return a * b
}

// costOf is the days a request simulates: each day once per combination of its sweep, or once plus its random repetitions.
func costOf(body *pyjson.Object, days int64) int64 {
	if sweep := body.Get("sweep"); pyjson.Truthy(sweep) {
		cells := int64(1)
		if asked, is := sweep.(*pyjson.Object); is {
			for _, one := range asked.List("axes") {
				values := 1
				if axis, is := one.(*pyjson.Object); is {
					values = len(axis.List("values"))
				}
				cells = times(cells, int64(max(1, values)))
			}
		}
		return times(days, cells)
	}
	repetitions := int64(100)
	if baseline, is := body.Get("baseline").(*pyjson.Object); is && baseline.Has("repetitions") {
		if n, is := pyjson.Whole(baseline.Get("repetitions")); is && pyjson.IsInt(baseline.Get("repetitions")) {
			repetitions = n
		}
	}
	// Less than none costs its days, where Python counts under nothing; the backtests' own check refuses it.
	return times(days, min(max(repetitions, 0), math.MaxInt64-1)+1)
}

// runsToday are Claude's runs asked for today (UTC): a run's id begins with the day it was asked.
func (r *Research) runsToday() int {
	today := r.Now().UTC().Format("20060102")
	done := 0
	for _, id := range r.Backtests.IDs(backtests.Filter{Maker: claude}) {
		if strings.HasPrefix(id, today) {
			done++
		}
	}
	return done
}

func (r *Research) checkRoom(cost int64) error { return r.checkRoomOf(1, cost) }

// checkRoomOf refuses so many runs asked at once unless there is room for them all, each of this cost.
func (r *Research) checkRoomOf(runs int, cost int64) error {
	limits := r.Limits
	if r.Backtests == nil {
		return errNoBacktests
	}
	if waiting := r.Backtests.WaitingOf(claude); waiting >= limits.WaitingRuns {
		return refuse.NotPossiblef("%d of Claude's runs wait already (at most %d): backtest_wait for them, or backtest_remove one",
			waiting, limits.WaitingRuns)
	}
	done := r.runsToday()
	if done >= limits.RunsPerDay {
		return refuse.NotPossiblef("Claude asked for %d runs today (UTC), the day's budget (admin.mcp.runs_per_day)", done)
	}
	if done+runs > limits.RunsPerDay {
		return refuse.NotPossiblef("Claude asked for %d runs today (UTC) of the day's %d (admin.mcp.runs_per_day), and this asks for %d more: ask for fewer",
			done, limits.RunsPerDay, runs)
	}
	if cost > int64(limits.DaySimulations) {
		return refuse.NotPossiblef("This request simulates %s days (its trading days × combinations, or × 1 + random repetitions), "+
			"over the %s a request may: a shorter period, fewer values, or fewer repetitions", endpoint.Grouped(int(cost)), endpoint.Grouped(limits.DaySimulations))
	}
	if free, known := r.FreeDisk(); known && free < float64(limits.FreeDisk) {
		return refuse.NotPossiblef("The server's disk has %s GB free, under the %d GB kept free", oneDecimal(free), limits.FreeDisk)
	}
	return nil
}

// lockBoxOf is what a run says of the lock box: nothing outside it; on it, only as a candidate's final check.
func (r *Research) lockBoxOf(first, last pytime.Date, final bool) (*pyjson.Object, error) {
	if !r.Journal.InLockBox(first, last) {
		return nil, nil
	}
	box := r.Journal.LockBox()
	var ending any
	to := ""
	if box.To != nil {
		ending, to = box.To.String(), " to "+box.To.String()
	}
	if !final {
		return nil, refuse.NotPossiblef("The period holds days of the lock box (from %s%s): end it before, or pass lockbox_final "+
			"for a candidate's final check, which the journal notes", box.From.String(), to)
	}
	return pyjson.Obj("final", true, "from", box.From.String(), "to", ending), nil
}

func (r *Research) checkSource(body *pyjson.Object) error {
	source, _ := body.Get("source").(*pyjson.Object)
	if source == nil || (source.Get("kind") != "pine" && source.Get("kind") != "journal") {
		return refuse.NotPossiblef("Claude's runs replay a Pine script (source.kind pine) or the signals WATA received (journal)")
	}
	if body.Get("paper") != nil {
		return refuse.NotPossiblef("Paper runs are the admin's own")
	}
	from := source.Get("from_rule")
	if !pyjson.Truthy(from) {
		return nil
	}
	id := ""
	if rule, is := from.(*pyjson.Object); is {
		id = rule.Text("id")
	}
	rule, err := r.Rules.Rule(id)
	if err != nil {
		return err
	}
	if rule.MadeBy != claude {
		return refuse.NotPossiblef("A run is made from one of Claude's own rules only")
	}
	return nil
}
