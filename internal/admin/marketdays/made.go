package marketdays

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/causes"
	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/dayrisk"
	backtest "github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// made is what a strategy made of a session, and what its trades and signals hold of the causes.
type made struct {
	percent float64
	trades  int
	facts   causes.Facts
	lost    map[string]int // its losing trades, by direction
	source  string         // realKind, paperKind or runKind
	run     string         // "" for the real trades
	version any            // of the script that a run of a strategy ran
	// experiment is that of the run, nil for none.
	experiment any
	runDay     string
	stale      bool
	partial    bool
}

const runKind = "run"

// unquoted are what a trade rests on when its turbo had no quote for a while.
var unquoted = []string{simulated.Hole, simulated.SoldAfterHole, simulated.Carried, simulated.Unresolved}

// ofTrades is what a session's trades hold; window is what they made of it, as dayresults gives it.
func ofTrades(window *pyjson.Object, byID map[any]*pyjson.Object, most *float64) *made {
	whole := func(key string) int { n, _ := pyjson.Whole(window.Get(key)); return int(n) }
	number := func(key string) float64 { x, _ := pyjson.Real(window.Get(key)); return x }
	found := &made{percent: number("percent"), trades: whole("trades"), lost: map[string]int{}}
	facts := &found.facts
	facts.LosingStreak, facts.Drawdown, facts.OneTrade, facts.LossLimit = whole("losing_streak"), number("drawdown"), window.Get("one_trade") == true, most
	facts.KnockedOut, facts.SoldBeforeRelease = new(0), new(0)
	noQuote := 0
	for _, id := range window.List("trade_ids") {
		trade := byID[id]
		if result, _ := pyjson.Real(trade.Get("performance_percent")); result < 0 {
			found.lost[trade.Text("direction")]++
		}
		exit, entry := trade.In("exit"), trade.In("entry")
		// A run names what sold a trade, a real one only how the console groups its reason.
		if exit.Get("kind") == simulated.KnockedOut || !exit.Has("kind") && exit.Get("group") == "Closed at Saxo" {
			*facts.KnockedOut++
		}
		if exit.Get("kind") == simulated.FlatBeforeRelease || !exit.Has("kind") && exit.Get("group") == "Before a US release" {
			*facts.SoldBeforeRelease++
		}
		ask, asked := pyjson.Real(entry.Get("selected_ask"))
		bid, bidden := pyjson.Real(entry.Get("selected_bid"))
		if asked && bidden && ask > 0 {
			facts.Spreads = append(facts.Spreads, (ask-bid)/ask*100)
		}
		if slices.ContainsFunc(trade.List("flags"), func(flag any) bool { return slices.Contains(unquoted, pytext.Str(flag)) }) {
			noQuote++
		}
	}
	facts.Unquoted = &noQuote
	return found
}

func byTheirID(trades []*pyjson.Object) map[any]*pyjson.Object {
	found := map[any]*pyjson.Object{}
	for _, trade := range trades {
		found[trade.Get("id")] = trade
	}
	return found
}

// madeOf is what a run made of each session through the first window, by its day; nothing for a run that is gone.
func (s *Service) madeOf(run string, first, last pytime.Date, t trading) (map[string]*made, error) {
	key := fmt.Sprint(run, " ", first, last, t.digest, t.zone)
	if found, there := read(s, &s.made, key); there {
		return found, nil
	}
	found, err := s.readMade(run, first, last, t)
	if gone(err) {
		found, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.made.within(keptSessions, key, found, func(of map[string]*made) int { return max(1, len(of)) })
	return found, nil
}

func (s *Service) readMade(run string, first, last pytime.Date, t trading) (map[string]*made, error) {
	days, err := s.Runs.Days(run)
	if err != nil {
		return nil, err
	}
	trades, err := s.Runs.Trades(run)
	if err != nil {
		return nil, err
	}
	signals, err := s.Runs.Signals(run)
	if err != nil {
		return nil, err
	}
	with, err := s.Runs.SettingsOf(run)
	if err != nil {
		return nil, err
	}
	spans, err := s.spans(first.Add(-1), last.Add(1), t.windows[:1], t.zone)
	if err != nil {
		return nil, err
	}
	entries, unpriced := map[string]int{}, map[string]int{}
	for _, signal := range signals {
		day := signal.Text("day")
		if action := signal.Get("action"); action == "long" || action == "short" {
			entries[day]++
		}
		if signal.Get("fate") == simulated.Unpriced {
			unpriced[day]++
		}
	}
	most, byID := dayrisk.Cap(with), byTheirID(trades)
	results := dayresults.Results(days, trades, spans, nil, most).In("sessions")
	found := map[string]*made{}
	for _, span := range spans {
		window := resultOf(pyjson.Obj("sessions", results), span.Day, t.windows[0].Name)
		if window == nil {
			continue
		}
		one := ofTrades(window, byID, most)
		one.source, one.run, one.runDay, one.partial = runKind, run, span.RunDay, pyjson.Truthy(window.Get("partial"))
		one.facts.Entries = new(entries[span.RunDay])
		*one.facts.Unquoted += unpriced[span.RunDay]
		found[span.Day] = one
	}
	return found, nil
}

// madeOfRuns is what the runs of a strategy made, each for the sessions no run before it tested.
func (s *Service) madeOfRuns(runs []*pyjson.Object, t trading) (map[string]*made, error) {
	found := map[string]*made{}
	for _, run := range runs {
		first, one := dayOf(run.Get("from"))
		last, other := dayOf(run.Get("to"))
		if !one || !other {
			continue
		}
		of, err := s.madeOf(pytext.Str(run.Get("run")), first, last, t)
		if err != nil {
			return nil, err
		}
		for day, each := range of {
			if found[day] == nil {
				kept := *each
				kept.stale, kept.version, kept.experiment = pyjson.Truthy(run.Get("stale")), run.Get("version"), run.Get("experiment")
				found[day] = &kept
			}
		}
	}
	return found, nil
}

// madeOnPaper is what a rule's days on paper made of their sessions.
func (s *Service) madeOnPaper(rule string, t trading) (map[string]*made, error) {
	found := map[string]*made{}
	if s.Runs == nil {
		return found, nil
	}
	for _, day := range listed(s.paperDays(), rule) {
		date, is := dayOf(day.Get("day"))
		if !is {
			continue
		}
		of := map[string]*made{}
		var err error
		switch run := day.Get("run_id"); {
		case day.Get("state") == "no_entry":
			of, err = s.withoutEntry(date, t)
		case pyjson.Truthy(run):
			of, err = s.madeOf(pytext.Str(run), date, date, t)
		}
		if err != nil {
			return nil, err
		}
		for session, each := range of {
			kept := *each
			kept.source, kept.stale = paperKind, pyjson.Truthy(day.Get("stale"))
			found[session] = &kept
		}
	}
	return found, nil
}

// withoutEntry is a day on paper that no run was made of: the rule raised no entry signal.
func (s *Service) withoutEntry(day pytime.Date, t trading) (map[string]*made, error) {
	spans, err := s.spans(day.Add(-1), day.Add(1), t.windows[:1], t.zone)
	if err != nil {
		return nil, err
	}
	found := map[string]*made{}
	for _, span := range spans {
		if span.RunDay == day.String() {
			found[span.Day] = &made{runDay: span.RunDay, facts: causes.Facts{KnockedOut: new(0), SoldBeforeRelease: new(0), Entries: new(0), Unquoted: new(0)}}
		}
	}
	return found, nil
}

// spell is a time a rule was live, from one moment to another.
type spell struct{ from, to float64 }

// spells are the times a rule was live, by the switches its history tells and the mode it is in now.
func spells(rule *pyjson.Object, changes []causes.Change, now float64) []spell {
	var found []spell
	since, live := 0.0, false
	for _, change := range changes {
		switch change.Kind {
		case causes.WentLive:
			if !live {
				since, live = change.At, true
			}
		case causes.LeftLive:
			if live {
				found = append(found, spell{since, change.At})
			}
			live = false
		}
	}
	at, is := seconds(rule.Get("mode_changed_at"))
	switch {
	case rule.Get("mode") == "live" && is:
		// What rules.json says of its mode now stands over a trail that no longer goes back to the switch.
		return append(found, spell{at, now})
	case live:
		found = append(found, spell{since, cmp.Or(at, now)})
	}
	return found
}

// madeForReal is what a rule's own positions made of the sessions it was live for.
func (s *Service) madeForReal(ctx context.Context, rule string, since []spell, most *float64, t trading) (map[string]*made, error) {
	found := map[string]*made{}
	if s.Positions == nil {
		return found, nil
	}
	t.windows = t.windows[:1]
	var lived []dayresults.Session
	for _, one := range since {
		of, err := s.lived(one.from, t, one.to)
		if err != nil {
			return nil, err
		}
		lived = append(lived, of...)
	}
	if len(lived) == 0 {
		return found, nil
	}
	first, last := lived[0].Windows[0].Start, lived[0].Windows[0].End
	for _, session := range lived {
		first, last = min(first, session.Windows[0].Start), max(last, session.Windows[0].End)
	}
	positions, err := s.Positions(ctx, []string{rule}, pytime.FromTimestamp(first, time.UTC), pytime.FromTimestamp(last, time.UTC))
	if err != nil {
		return nil, err
	}
	closed, _ := realTrades(positions)
	byID, results := byTheirID(closed), realSessions(positions, lived, most)
	for _, session := range lived {
		window := resultOf(results, session.Day, t.windows[0].Name)
		if window == nil {
			continue // a position that is not over: nothing is said of the session
		}
		one := ofTrades(window, byID, most)
		one.source, one.runDay = realKind, session.RunDay
		one.facts.Unquoted = nil // told by its day on paper alone, as its signals are
		found[session.Day] = one
	}
	return found, nil
}

// lossLimit is the day's loss limit WATA trades with now, nil when it has none.
func lossLimit(config *pyjson.Object) *float64 {
	with := backtest.Live(config, nil)
	return new(with.MaxDayLoss.Float())
}

// madeByRule is what a rule made of each session as it happened: its real trades while it was live, its day on paper
// otherwise. What only a day on paper knows of a session that was traded for real is taken from it.
// unread says that the real trades could not be read: nothing then stands for the sessions the rule was live for.
func (s *Service) madeByRule(ctx context.Context, config, rule *pyjson.Object, changes []causes.Change, t trading,
) (found map[string]*made, unread bool, err error) {
	id := pytext.Str(rule.Get("id"))
	if found, err = s.madeOnPaper(id, t); err != nil {
		return nil, false, err
	}
	since := spells(rule, changes, s.now())
	if len(since) == 0 {
		return found, false, nil
	}
	bought, err := s.madeForReal(ctx, id, since, lossLimit(config), t)
	if unread = postgres.Failed(err); err != nil && !unread {
		return nil, false, err
	}
	for _, one := range since {
		lived, err := s.lived(one.from, trading{t.windows[:1], t.digest, t.zone}, one.to)
		if err != nil {
			return nil, false, err
		}
		for _, session := range lived {
			paper := found[session.Day]
			delete(found, session.Day)
			if traded := bought[session.Day]; traded != nil {
				if paper != nil {
					traded.facts.Entries, traded.facts.Unquoted = paper.facts.Entries, paper.facts.Unquoted
				}
				found[session.Day] = traded
			}
		}
	}
	return found, unread, nil
}

// against are the losing trades against the way a session went, nil for one that was no trend.
func (m *made) against(shape string) *int {
	switch shape {
	case daykind.Shapes[0]: // up
		return new(m.lost["short"])
	case daykind.Shapes[1]: // down
		return new(m.lost["long"])
	}
	return nil
}
