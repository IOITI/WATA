package livecheck

import (
	"cmp"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/compared"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// A start of the engine this long after a bar's close makes it the reason the bar's alert was never sent.
const engineStartWithin = 12 * 3600

// The bridge's buckets, in the order they are said.
type bucket struct{ id, label string }

var (
	toPaper = []bucket{
		{"not_raised_live", "Not raised by the engine"},
		{"raised_only_live", "Raised by the engine only"},
		{"fate_differs", "Traded on one side only"},
		{"other_bar", "Same signal, another bar"},
		{"same_signal", "Same signal, other fills"},
	}
	toLive = []bucket{
		{"not_traded_live", "Not traded live"},
		{"traded_live_only", "Traded live only"},
		{"other_turbo", "Another turbo"},
		{"entry_price", "Entry price"},
		{"exit_moment", "Exit moment"},
		{"exit_fill", "Exit fill"},
		{"exit", "Exit, moment and fill"},
		{"unpriced", "Same turbo, prices not known"},
	}
)

// Near is the engine's signal paired with a replay's at another bar, and how many seconds later its bar opened.
type Near struct {
	Key     string
	Seconds int
}

// row is one signal, whichever tracks have it.
type row struct {
	key     string
	near    *Near
	signals map[string]*Signal
	trades  map[string]*Trade
}

// first is the first signal the row has of those tracks.
func (r *row) first(names []string) *Signal {
	for _, name := range names {
		if s := r.signals[name]; s != nil {
			return s
		}
	}
	return nil
}

// signal is what the row is said by: its first track's.
func (r *row) signal() *Signal { return r.first(allTracks) }

func signalAt(s *Signal) (time.Time, bool) {
	if s.At == nil {
		return time.Time{}, false
	}
	found, is := Moment(*s.At)
	return pytime.FromTimestamp(found, time.UTC), is
}

func byTime(a, b *row) int {
	return cmp.Or(cmp.Compare(secondOf(a.key), secondOf(b.key)), cmp.Compare(a.key, b.key))
}

// pair gives one row per signal, in time order: exactly by key, then a signal only the replay has with one only the
// engine has, of the same action, within the tolerance. Two signals of the same bar come in the order of their titles
// (Python's order there changes from one run of it to the next).
func pair(tracks map[string]*Track, tolerance int) []*row {
	byKey := map[string]*row{}
	var rows []*row
	for _, name := range allTracks {
		if tracks[name] == nil {
			continue
		}
		for key := range tracks[name].Signals {
			if byKey[key] == nil {
				byKey[key] = &row{key: key, signals: map[string]*Signal{}, trades: map[string]*Trade{}}
				rows = append(rows, byKey[key])
			}
		}
	}
	slices.SortFunc(rows, byTime)
	for _, r := range rows {
		for name, track := range tracks {
			r.signals[name], r.trades[name] = track.Signals[r.key], track.Trades[r.key]
		}
	}
	var alone, unmatched []*row // the replay's alone, the engine's alone
	var ours, theirs []compared.Signal
	for _, r := range rows {
		mine, other := r.first(replayed), r.first(raised)
		switch {
		case mine != nil && other == nil:
			if at, is := signalAt(mine); is {
				alone, ours = append(alone, r), append(ours, compared.Signal{At: at, Action: mine.Action})
			}
		case other != nil && mine == nil:
			if at, is := signalAt(other); is {
				unmatched, theirs = append(unmatched, r), append(theirs, compared.Signal{At: at, Action: other.Action})
			}
		}
	}
	if len(alone) == 0 || len(unmatched) == 0 || tolerance <= 0 {
		return rows
	}
	taken := map[*row]bool{}
	for _, match := range compared.Pair(ours, theirs, tolerance) {
		if match.Ours < 0 || match.Theirs < 0 {
			continue
		}
		mine, other := alone[match.Ours], unmatched[match.Theirs]
		for _, name := range raised {
			mine.signals[name], mine.trades[name] = other.signals[name], other.trades[name]
		}
		mine.near = &Near{Key: other.key, Seconds: match.Delta}
		taken[other] = true
	}
	return slices.DeleteFunc(rows, func(r *row) bool { return taken[r] })
}

// Bucket is the trades of one kind of difference between two tracks, and the points it cost or gave.
type Bucket struct {
	ID, Label string
	Points    float64
	Trades    int
	Keys      []string // nil once the days are added up
}

// Summed is a track's trades of a day, or of several, and the sum of their results: the whole number 0 without any.
type Summed struct {
	Trades int
	Sum    pynum.Number
}

// Total is a track's trades of a day: their sum and their results one after the other.
type Total struct {
	Summed
	Compounded float64
}

// Segment is a step of the bridge, from one track to the next.
type Segment struct {
	From, To   string
	Start, End Total
	Buckets    []Bucket
}

// ThreeWays is the calibrated run beside the backtest and live.
type ThreeWays struct{ Backtest, Calibrated, Live Total }

// Bridge is where a day's result went; each part is nil without the tracks it compares.
type Bridge struct {
	ToPaper, ToLive *Segment
	Calibrated      *ThreeWays
}

func (t Total) object() *pyjson.Object {
	return pyjson.Obj("trades", t.Trades, "sum", t.Sum, "compounded", t.Compounded)
}

func (s *Segment) object(keys bool) any {
	if s == nil {
		return nil
	}
	buckets := make([]*pyjson.Object, len(s.Buckets))
	for i, b := range s.Buckets {
		buckets[i] = pyjson.Obj("id", b.ID, "label", b.Label, "points", b.Points, "trades", b.Trades)
		if keys {
			buckets[i].Set("keys", b.Keys)
		}
	}
	return pyjson.Obj("from", s.From, "to", s.To, "start", s.Start.object(), "end", s.End.object(), "buckets", buckets)
}

// Object is the bridge of a day. Without keys, the buckets leave out which trades they hold, which the day's own page
// has.
func (b Bridge) Object(keys bool) *pyjson.Object {
	var calibrated any
	if c := b.Calibrated; c != nil {
		calibrated = pyjson.Obj(Backtest, c.Backtest.object(), Calibrated, c.Calibrated.object(), Live, c.Live.object())
	}
	return pyjson.Obj("to_paper", b.ToPaper.object(keys), "to_live", b.ToLive.object(keys), "calibrated", calibrated)
}

// buckets gathers the points of each kind of difference.
type buckets map[string]*Bucket

func (b buckets) add(id string, points float64, key string) {
	found := b[id]
	if found == nil {
		found = &Bucket{}
		b[id] = found
	}
	found.Points += points
	found.Trades++
	found.Keys = append(found.Keys, key)
}

func result(t *Trade) *float64 {
	if t == nil {
		return nil
	}
	return t.Result
}

// sameTurbo adds how a live trade's result differs from paper's on the same turbo, the parts adding up to the whole:
// the entry price (paper's exit kept), the moment of the exit (the price the live sale was decided on against paper's
// exit) and the exit's fill (what Saxo gave against that price). Without the decided price, the exit is one.
func (b buckets) sameTurbo(paper, live *Trade, key string) {
	whole := *live.Result - *paper.Result
	bought, sold, paid := paper.EntryPrice, paper.ExitPrice, live.EntryPrice
	if bought == nil || *bought == 0 || paid == nil || *paid == 0 || sold == nil {
		b.add("unpriced", whole, key)
		return
	}
	atEntry := float64(float64(100**sold) * (float64(1 / *paid) - float64(1 / *bought)))
	b.add("entry_price", atEntry, key)
	var decided *float64
	if live.Real != nil {
		decided = live.Real.DecidedPrice
	}
	if decided == nil {
		b.add("exit", whole-atEntry, key)
		return
	}
	atMoment := float64(float64(100*(*decided-*sold)) / *paid)
	b.add("exit_moment", atMoment, key)
	b.add("exit_fill", float64(whole-atEntry)-atMoment, key)
}

func total(results []float64) Total {
	sum := pynum.Whole(0)
	if len(results) > 0 {
		sum = pynum.Real(pynum.Round(pynum.Sum(results), 3))
	}
	return Total{Summed{len(results), sum}, compounded(results)}
}

func summed(entries []*row, name string) Total {
	var results []float64
	for _, r := range entries {
		if x := result(r.trades[name]); x != nil {
			results = append(results, *x)
		}
	}
	return total(results)
}

func segment(entries []*row, from, to string, found buckets, order []bucket) *Segment {
	s := &Segment{From: from, To: to, Start: summed(entries, from), End: summed(entries, to), Buckets: []Bucket{}}
	for _, kind := range order {
		if b := found[kind.id]; b != nil {
			s.Buckets = append(s.Buckets, Bucket{kind.id, kind.label, pynum.Round(b.Points, 3), b.Trades, b.Keys})
		}
	}
	return s
}

// bridge says where the day's result went, from the backtest to paper and from paper to live, each trade's difference
// in one bucket; and sets the calibrated run beside the backtest and live.
func bridge(rows []*row, present map[string]*Track) Bridge {
	var entries []*row
	for _, r := range rows {
		if entry(r.signal().Action) {
			entries = append(entries, r)
		}
	}
	out := Bridge{}
	if present[Backtest] != nil && present[Paper] != nil {
		found := buckets{}
		for _, r := range entries {
			backtest, paper := result(r.trades[Backtest]), result(r.trades[Paper])
			switch {
			case backtest != nil && paper != nil:
				kind := "same_signal"
				if r.near != nil {
					kind = "other_bar"
				}
				found.add(kind, *paper-*backtest, r.key)
			case backtest != nil:
				kind := "not_raised_live"
				if r.first(raised) != nil {
					kind = "fate_differs"
				}
				found.add(kind, -*backtest, r.key)
			case paper != nil:
				kind := "raised_only_live"
				if r.first(replayed) != nil {
					kind = "fate_differs"
				}
				found.add(kind, *paper, r.key)
			}
		}
		out.ToPaper = segment(entries, Backtest, Paper, found, toPaper)
	}
	if present[Paper] != nil && present[Live] != nil {
		found := buckets{}
		for _, r := range entries {
			paper, live := r.trades[Paper], r.trades[Live]
			switch {
			case result(paper) != nil && result(live) != nil:
				if paper.UIC != nil && pyjson.Equal(paper.UIC, live.UIC) {
					found.sameTurbo(paper, live, r.key)
				} else {
					found.add("other_turbo", *live.Result-*paper.Result, r.key)
				}
			case result(paper) != nil:
				found.add("not_traded_live", -*paper.Result, r.key)
			case result(live) != nil:
				found.add("traded_live_only", *live.Result, r.key)
			}
		}
		out.ToLive = segment(entries, Paper, Live, found, toLive)
	}
	if present[Calibrated] != nil && present[Live] != nil && present[Backtest] != nil {
		out.Calibrated = &ThreeWays{summed(entries, Backtest), summed(entries, Calibrated), summed(entries, Live)}
	}
	return out
}

// whyNotRaised is why the engine raised nothing at a bar the replay alerted on: it started again after the bar (its
// alerts of bars in a load's history are never sent), else not known.
func whyNotRaised(closedAt *string, starts []float64, keptSince *float64) string {
	var closed float64
	is := false
	if closedAt != nil {
		closed, is = Moment(*closedAt)
	}
	if !is {
		return "Not known"
	}
	var later []float64
	for _, start := range starts {
		if 0 < start-closed && start-closed <= engineStartWithin {
			later = append(later, start)
		}
	}
	if len(later) > 0 {
		started := pytime.FromTimestamp(slices.Min(later), time.UTC)
		return "The engine was not running: it started at " + started.Format("15:04") +
			" UTC, and never sends a bar's alert it loaded as history"
	}
	if keptSince == nil || closed < *keptSince {
		return "Not known: the engine's ticks of that day are no longer kept"
	}
	return "Not known: the engine ran then"
}

// DaySignal is a signal of the day, with what each track there that day made of it.
type DaySignal struct {
	Key           string
	At, ClosedAt  *string
	Action, Title string
	Near          *Near
	Tracks        map[string]*Signal
	// WhyNotRaised is said of a signal the script raises on the recorded bars that the engine never raised live.
	WhyNotRaised string
}

// DayTrade is a trade of the day, in each track there that day that made it.
type DayTrade struct {
	Key           string
	At            *string
	Action, Title string
	Near          *Near
	Tracks        map[string]*Trade
	SameTurbo     *bool // of the paper and the live trade, when both are there
}

// Figures are one track's of a day.
type Figures struct {
	Total
	EntrySignals, Unkeyed int
}

// Agreement is how far the replay raised the engine's entry signals: at the same bar, at another bar within the
// tolerance, or not at all; and the replay's entries the engine never raised.
type Agreement struct{ SameBar, OtherBar, NotReplayed, NotRaised int }

// Day is one day: each signal and each trade of the tracks there that day, and the bridge between them.
type Day struct {
	Day       pytime.Date
	Present   []string
	Tolerance int
	Figures   map[string]Figures // of each track present
	Signals   []DaySignal
	Trades    []DayTrade
	Bridge    Bridge
	Agreement *Agreement // nil unless a replay and the engine are both there
}

// Engine is what is known of the engine's runs: the moments it started, and since when its ticks are kept (nil when
// they are not).
type Engine struct {
	Starts    []float64
	KeptSince *float64
}

// Compare is one day's tracks set side by side, by name: those that are there that day.
func Compare(day pytime.Date, tracks map[string]*Track, tolerance int, engine Engine) *Day {
	rows := pair(tracks, tolerance)
	d := &Day{Day: day, Present: []string{}, Tolerance: tolerance, Figures: map[string]Figures{},
		Signals: []DaySignal{}, Trades: []DayTrade{}}
	for _, name := range allTracks {
		if tracks[name] != nil {
			d.Present = append(d.Present, name)
		}
	}
	for _, r := range rows {
		said := r.signal()
		signal := DaySignal{Key: r.key, At: said.At, ClosedAt: said.ClosedAt, Action: said.Action, Title: said.Title,
			Near: r.near, Tracks: r.signals}
		if first := r.first(replayed); first != nil && r.first(raised) == nil && (tracks[Paper] != nil || tracks[Live] != nil) {
			signal.WhyNotRaised = whyNotRaised(first.ClosedAt, engine.Starts, engine.KeptSince)
		}
		d.Signals = append(d.Signals, signal)
		traded := slices.ContainsFunc(d.Present, func(name string) bool { return r.trades[name] != nil })
		if entry(said.Action) && traded {
			trade := DayTrade{Key: r.key, At: said.At, Action: said.Action, Title: said.Title, Near: r.near, Tracks: r.trades}
			if paper, live := r.trades[Paper], r.trades[Live]; paper != nil && live != nil {
				same := pyjson.Equal(paper.UIC, live.UIC)
				trade.SameTurbo = &same
			}
			d.Trades = append(d.Trades, trade)
		}
	}
	for _, name := range d.Present {
		var results []float64
		for _, trade := range d.Trades {
			if x := result(trade.Tracks[name]); x != nil {
				results = append(results, *x)
			}
		}
		signals := 0
		for _, r := range rows {
			if entry(r.signal().Action) && r.signals[name] != nil {
				signals++
			}
		}
		d.Figures[name] = Figures{total(results), signals, len(tracks[name].Unkeyed)}
	}
	d.Bridge = bridge(rows, tracks)
	d.Agreement = agreement(rows, tracks)
	return d
}

func agreement(rows []*row, present map[string]*Track) *Agreement {
	there := func(names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return present[name] != nil })
	}
	if !there(replayed) || !there(raised) {
		return nil
	}
	a := &Agreement{}
	for _, r := range rows {
		if !entry(r.signal().Action) {
			continue
		}
		live, again := r.first(raised) != nil, r.first(replayed) != nil
		switch {
		case live && again && r.near != nil:
			a.OtherBar++
		case live && again:
			a.SameBar++
		case live:
			a.NotReplayed++
		case again:
			a.NotRaised++
		}
	}
	return a
}

func (n *Near) object() any {
	if n == nil {
		return nil
	}
	return pyjson.Obj("key", n.Key, "seconds", n.Seconds)
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// FiguresObject is each present track's figures of the day.
func (d *Day) FiguresObject() *pyjson.Object {
	o := &pyjson.Object{}
	for _, name := range d.Present {
		f := d.Figures[name]
		o.Set(name, f.Total.object().Set("entry_signals", f.EntrySignals).Set("unkeyed", f.Unkeyed))
	}
	return o
}

// AgreementObject is the day's agreement, or null.
func (d *Day) AgreementObject() any {
	a := d.Agreement
	if a == nil {
		return nil
	}
	return pyjson.Obj("same_bar", a.SameBar, "other_bar", a.OtherBar, "not_replayed", a.NotReplayed, "not_raised", a.NotRaised)
}

// Gap is the day's gap in points of summed trade results: live against the backtest, else paper against it; null
// without either pair.
func (d *Day) Gap() any {
	base, has := d.Figures[Backtest]
	if !has {
		return nil
	}
	for _, name := range []string{Live, Paper} {
		if other, has := d.Figures[name]; has {
			return pyjson.Obj("against", name, "points", round3(less(other.Sum, base.Sum)))
		}
	}
	return nil
}

// Object is the day whole.
func (d *Day) Object() *pyjson.Object {
	signals := make([]*pyjson.Object, len(d.Signals))
	for i, s := range d.Signals {
		o := pyjson.Obj("key", s.Key, "at", pyjson.OrNull(s.At), "closed_at", pyjson.OrNull(s.ClosedAt),
			"action", orNull(s.Action), "title", s.Title, "near", s.Near.object())
		for _, name := range d.Present {
			o.Set(name, s.Tracks[name].said())
		}
		signals[i] = o.Set("why_not_raised", orNull(s.WhyNotRaised))
	}
	traded := make([]*pyjson.Object, len(d.Trades))
	for i, t := range d.Trades {
		o := pyjson.Obj("key", t.Key, "at", pyjson.OrNull(t.At), "action", t.Action, "title", t.Title, "near", t.Near.object())
		for _, name := range d.Present {
			o.Set(name, t.Tracks[name].orNull())
		}
		traded[i] = o.Set("same_turbo", pyjson.OrNull(t.SameTurbo))
	}
	return pyjson.Obj("day", d.Day.String(), "present", d.Present, "tolerance_seconds", d.Tolerance,
		"figures", d.FiguresObject(), "signals", signals, "trades", traded, "bridge", d.Bridge.Object(true),
		"agreement", d.AgreementObject())
}
