package bars

import (
	"cmp"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// Reason is why there is no price for a stretch of trading time.
type Reason string

const (
	// Down: the recorder was not running.
	Down Reason = "down"
	// Silent: it was running, and no quote was arriving.
	Silent Reason = "silent"
	// Unquoted: an instrument had no quote between two of its bars of the same day, while others did.
	Unquoted Reason = "unquoted"
	// Stopped: it had none after its last bar of a day, while other turbos of its index went on.
	Stopped Reason = "stopped"
	// Frozen: its bars were written with nothing received from Saxo for it, each its last quote again, which no hole
	// shows. Saxo quotes a turbo about every 30 seconds.
	Frozen Reason = "frozen"
)

const (
	ten = Seconds * time.Second
	// frozenFor is how long without a quote received makes a frozen one: two minutes, as a backtest counts it.
	frozenFor = 2 * time.Minute
	// FrozenBars is the same in bars.
	FrozenBars = int(frozenFor / ten)
	// unquotedFor is the least that counts as a hole: a bar or two missed where the recorder comes back is no incident.
	unquotedFor = 30 * time.Second
	// stoppedFor is the least that counts as a stop: issuers do not all end the day at the same minute.
	stoppedFor = 15 * time.Minute
	// A turbo is worth its distance to its knock-out level: one whose last bid was under this share of its highest of the
	// day was knocked out, or about to be.
	knockOutResidual = 0.25
	// stretchesKept is how many stretches are given of an instrument, the longest ones.
	stretchesKept = 20
	// Whether a moment is trading time changes on the hour of the trading timezone, and every timezone is a multiple of
	// this away from UTC.
	step = 15 * time.Minute
)

// Stretch is a time for which there is no price, and why.
type Stretch struct {
	Start, End time.Time
	Reason     Reason
}

// Seconds is how long it lasts.
func (s Stretch) Seconds() int64 { return int64(s.length() / time.Second) }

func (s Stretch) length() time.Duration { return s.End.Sub(s.Start) }

// Coverage is what the recorder wrote of ten seconds it lived through.
type Coverage struct {
	At     time.Time
	FeedOK bool // quotes were arriving
}

// Gaps are the stretches of a period that were trading time and for which nothing was recorded, oldest first. coverage
// holds the recorder's rows of the period, in order.
//
// Nights and weekends are left out: nothing quotes then, and listing them would bury the real incidents. So are the last
// ten seconds before now, whose rows may not be written yet.
func Gaps(coverage []Coverage, start, end, now time.Time, trading func(time.Time) bool) []Stretch {
	limit := sooner(end, now.Add(-2*ten))
	if !limit.After(start) {
		return nil
	}
	var unrecorded []Stretch
	cursor := start
	for _, row := range coverage {
		if !row.At.Before(limit) {
			break
		}
		if row.At.After(cursor) {
			unrecorded = append(unrecorded, Stretch{cursor, row.At, Down})
		}
		if !row.FeedOK {
			unrecorded = append(unrecorded, Stretch{row.At, sooner(row.At.Add(ten), limit), Silent})
		}
		cursor = later(cursor, row.At.Add(ten))
	}
	if cursor.Before(limit) {
		unrecorded = append(unrecorded, Stretch{cursor, limit, Down})
	}
	var gaps []Stretch
	for _, gap := range merged(unrecorded) {
		gaps = append(gaps, inTradingTime(gap, trading)...)
	}
	return merged(gaps)
}

func sooner(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// merged joins the stretches that follow one another for the same reason.
func merged(stretches []Stretch) []Stretch {
	var joined []Stretch
	for _, one := range stretches {
		if n := len(joined); n > 0 && joined[n-1].End.Equal(one.Start) && joined[n-1].Reason == one.Reason {
			joined[n-1].End = one.End
			continue
		}
		joined = append(joined, one)
	}
	return joined
}

// inTradingTime are the parts of a stretch that fall in trading time.
func inTradingTime(whole Stretch, trading func(time.Time) bool) []Stretch {
	var kept []Stretch
	for cursor := whole.Start; cursor.Before(whole.End); {
		end := sooner(cursor.Truncate(step).Add(step), whole.End)
		if trading(cursor) {
			kept = append(kept, Stretch{cursor, end, whole.Reason})
		}
		cursor = end
	}
	return merged(kept)
}

// Run are bars of one instrument that follow one another without a break.
type Run struct {
	Instrument  int
	First, Last int64 // the starts of its first and of its last bar
	Bars        int
	Updates     int // changes of the quote received over it
	WithoutAsk  int // bars that have none
	// DelayedMinutes is the most that Saxo said its quotes were late.
	DelayedMinutes int
	// High is its highest bid and LastBid the one it ended on, Missing when that is no number.
	High, LastBid float64
}

// Quiet are bars of one instrument that follow one another and in which Saxo sent nothing for it: its last quote written
// again.
type Quiet struct {
	Instrument  int
	First, Last int64
	Bars        int
}

// Availability is what was recorded of an instrument, and the times Saxo left it without a quote while the recorder was
// receiving others.
type Availability struct {
	Instrument        int
	Bars, Updates     int
	FirstBar, LastBar time.Time
	// MissingSeconds is all the time it had no quote and could have had one: its holes, and what followed a stop.
	MissingSeconds  int64
	Holes           int
	HoleSeconds     int64
	Stops           []time.Time // when it stopped, for each day it did
	Stretches       []Stretch   // the longest of both kinds, in the order they happened
	StretchCount    int         // of so many in all
	KnockedOutAt    time.Time   // zero when it was not
	WithoutAsk      int
	DelayedMinutes  int
	FrozenCount     int
	FrozenSeconds   int64
	FrozenStretches []Stretch // the longest, in the order they happened
}

// QuotedSeconds is how long it had a quote.
func (a Availability) QuotedSeconds() int64 { return int64(a.Bars) * Seconds }

// Issues are what flags it on the page: "holes", "stopped" and "frozen".
func (a Availability) Issues() []string {
	issues := []string{}
	if a.Holes > 0 {
		issues = append(issues, "holes")
	}
	if len(a.Stops) > 0 {
		issues = append(issues, "stopped")
	}
	if a.FrozenCount > 0 {
		issues = append(issues, "frozen")
	}
	return issues
}

// Quoting is what the availability of the instruments of a period is worked out from.
type Quoting struct {
	Runs []Run // by instrument, and in order
	// Turbos gives the index of each instrument that is a turbo, "" when it is not known.
	Turbos map[int]string
	// Gaps are the recorder's own.
	Gaps    []Stretch
	Quiet   []Quiet
	Trading func(time.Time) bool
	// Zone is the trading timezone, which says what a day is.
	Zone *time.Location
}

// Availability gives what was recorded of each instrument, in the order the runs name them.
//
// Two things are looked for, both only in trading time and outside the recorder's own gaps:
//
//   - a hole between two bars of the same day. The night says nothing, and nor does the morning before a turbo's first
//     bar: the turbos followed are found again each day;
//   - a turbo that got no quote for the rest of a day while another of its index still did. One whose bid had fallen to a
//     fraction of its highest of the day is taken to have been knocked out, which is no fault of the data. Nothing in a
//     quote says "knocked out": the price is the only trace of it.
//
// A frozen quote is said apart: it is not missing, since there was one, an old one.
func (q Quoting) Availability() []Availability {
	instruments, runs := grouped(q.Runs, func(run Run) int { return run.Instrument })
	_, quiet := grouped(q.Quiet, func(stretch Quiet) int { return stretch.Instrument })
	last, latest := q.lastBars(instruments, runs)

	found := make([]Availability, 0, len(instruments))
	for _, instrument := range instruments {
		own := runs[instrument]
		one := Availability{
			Instrument: instrument, FirstBar: moment(own[0].First), LastBar: moment(own[len(own)-1].Last),
			DelayedMinutes: own[0].DelayedMinutes,
		}
		for _, run := range own {
			one.Bars += run.Bars
			one.Updates += run.Updates
			one.WithoutAsk += run.WithoutAsk
			one.DelayedMinutes = max(one.DelayedMinutes, run.DelayedMinutes)
		}

		stretches := q.holes(own)
		one.Holes, one.HoleSeconds = len(stretches), seconds(stretches)
		for _, end := range last[instrument] {
			after := q.unquoted(end.run.Last+Seconds, latest[indexDay{index: q.Turbos[instrument], day: end.day}]+Seconds, Stopped)
			if total(after) < stoppedFor {
				continue
			}
			stopped := moment(end.run.Last + Seconds)
			if q.knockedOut(own, end) {
				one.KnockedOutAt = stopped
				continue
			}
			// One stop, in as many stretches as the recorder's own gaps cut it into.
			one.Stops = append(one.Stops, stopped)
			stretches = append(stretches, after...)
		}
		one.MissingSeconds, one.StretchCount, one.Stretches = seconds(stretches), len(stretches), longest(stretches)

		var frozen []Stretch
		for _, stretch := range quiet[instrument] {
			frozen = append(frozen, lasting(q.unquoted(stretch.First, stretch.Last+Seconds, Frozen), frozenFor)...)
		}
		one.FrozenCount, one.FrozenSeconds, one.FrozenStretches = len(frozen), seconds(frozen), longest(frozen)
		found = append(found, one)
	}
	return found
}

// grouped puts together what is of one instrument, and says the order they were first met in.
func grouped[T any](all []T, instrument func(T) int) (order []int, of map[int][]T) {
	of = map[int][]T{}
	for _, one := range all {
		key := instrument(one)
		if _, met := of[key]; !met {
			order = append(order, key)
		}
		of[key] = append(of[key], one)
	}
	return order, of
}

// dayEnd is the last run of an instrument on a day.
type dayEnd struct {
	day pytime.Date
	run Run
}

type indexDay struct {
	index string
	day   pytime.Date
}

// lastBars are the last run of each turbo on each day, and when the last bar of any turbo of an index began on that day:
// one that got no quote any more is compared with the others.
func (q Quoting) lastBars(instruments []int, runs map[int][]Run) (map[int][]dayEnd, map[indexDay]int64) {
	last, latest := map[int][]dayEnd{}, map[indexDay]int64{}
	for _, instrument := range instruments {
		index, turbo := q.Turbos[instrument]
		if !turbo {
			continue
		}
		var days []dayEnd
		for _, run := range runs[instrument] {
			day := q.day(run.Last)
			if n := len(days); n > 0 && days[n-1].day == day {
				days[n-1].run = run
			} else {
				days = append(days, dayEnd{day, run})
			}
			key := indexDay{index: index, day: day}
			latest[key] = max(latest[key], run.Last)
		}
		last[instrument] = days
	}
	return last, latest
}

func (q Quoting) day(at int64) pytime.Date { return pytime.DateOf(time.Unix(at, 0).In(q.Zone)) }

func moment(at int64) time.Time { return time.Unix(at, 0).UTC() }

// unquoted are the parts of a time in which an instrument could have been quoted.
func (q Quoting) unquoted(start, end int64, reason Reason) []Stretch {
	var parts []Stretch
	for _, part := range inTradingTime(Stretch{moment(start), moment(end), reason}, q.Trading) {
		parts = append(parts, outside(part, q.Gaps)...)
	}
	return parts
}

// outside are the parts of a stretch that are in none of the gaps, which are in order and apart from one another.
func outside(whole Stretch, gaps []Stretch) []Stretch {
	first, _ := slices.BinarySearchFunc(gaps, whole.Start, func(gap Stretch, start time.Time) int {
		if gap.End.After(start) {
			return 1
		}
		return -1
	})
	var kept []Stretch
	cursor := whole.Start
	for _, gap := range gaps[first:] {
		if !gap.Start.Before(whole.End) {
			break
		}
		if gap.Start.After(cursor) {
			kept = append(kept, Stretch{cursor, gap.Start, whole.Reason})
		}
		cursor = later(cursor, gap.End)
	}
	if cursor.Before(whole.End) {
		kept = append(kept, Stretch{cursor, whole.End, whole.Reason})
	}
	return kept
}

// holes are the times without a quote between two bars of a day.
func (q Quoting) holes(runs []Run) []Stretch {
	var holes []Stretch
	for i := 1; i < len(runs); i++ {
		before, after := runs[i-1], runs[i]
		if q.day(before.Last) == q.day(after.First) {
			holes = append(holes, lasting(q.unquoted(before.Last+Seconds, after.First, Unquoted), unquotedFor)...)
		}
	}
	return holes
}

// knockedOut says whether the bid an instrument ended a day on was next to nothing of its highest of that day.
func (q Quoting) knockedOut(runs []Run, end dayEnd) bool {
	high := Missing()
	for _, run := range runs {
		if q.day(run.Last) == end.day && !IsMissing(run.High) && (IsMissing(high) || run.High > high) {
			high = run.High
		}
	}
	return !IsMissing(end.run.LastBid) && !IsMissing(high) && end.run.LastBid < knockOutResidual*high
}

func seconds(stretches []Stretch) int64 {
	var total int64
	for _, one := range stretches {
		total += one.Seconds()
	}
	return total
}

func total(stretches []Stretch) time.Duration {
	var total time.Duration
	for _, one := range stretches {
		total += one.length()
	}
	return total
}

func lasting(stretches []Stretch, least time.Duration) []Stretch {
	return slices.DeleteFunc(stretches, func(one Stretch) bool { return one.length() < least })
}

// longest are the longest stretches, in the order they happened.
func longest(stretches []Stretch) []Stretch {
	kept := slices.Clone(stretches)
	slices.SortStableFunc(kept, func(a, b Stretch) int { return cmp.Compare(b.Seconds(), a.Seconds()) })
	kept = kept[:min(len(kept), stretchesKept)]
	slices.SortStableFunc(kept, func(a, b Stretch) int { return a.Start.Compare(b.Start) })
	return kept
}
