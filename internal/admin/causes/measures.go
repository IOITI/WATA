package causes

import (
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	// The fewest losses in a row that make a streak, and trades that make too many.
	losingStreak = 3
	manyTrades   = 4
	// How many times what is usual for the strategy is too much.
	timesUsual = 2
	// The share of the day's loss limit that a fall reaches to be a deep one.
	deepShare = 0.5
)

// Facts are what the trades of a session, and its signals, hold of the causes. A nil one is not known.
type Facts struct {
	LosingStreak int     // the most trades lost one after the other
	Drawdown     float64 // the day's deepest fall from its own highest, 0 or less
	LossLimit    *float64
	OneTrade     bool // above 0 thanks to one trade alone
	// How many of its trades Saxo closed at their knock-out, were sold ahead of a US release, and lost against the way the
	// session went, for one typed as a trend.
	KnockedOut, SoldBeforeRelease, AgainstTrend *int
	// Spreads are those of its purchases, in percent of the ask, as each turbo was chosen; nil when they were not kept.
	Spreads []float64
	// Entries are its entry signals, Unquoted the signals and the trades that met a turbo without a quote.
	Entries, Unquoted *int
}

// usual is what the strategy's own sessions usually hold; 0 for what none of them says.
type usual struct{ trades, spread float64 }

func usually(sessions []Session) usual {
	var trades, spreads []float64
	for i := range sessions {
		if n := sessions[i].Trades; n > 0 {
			trades = append(trades, float64(n))
		}
		spreads = append(spreads, sessions[i].Facts.Spreads...)
	}
	var found usual
	if len(trades) > 0 {
		found.trades = pynum.Median(trades)
	}
	if len(spreads) > 0 {
		found.spread = pynum.Median(spreads)
	}
	return found
}

// Measured is how many of the strategy's sessions meet what measures a cause, whether they were noted or not.
type Measured struct {
	Said string // what is measured
	// Met are the sessions that meet it, out of those it is known of; Both those of them noted with the cause too.
	Met     Counted
	Both    int
	Unknown int
	// SoldBefore are the sessions with a trade sold ahead of a US release, for that cause alone.
	SoldBefore *int
}

// Object is the measure as a page and a tool have it.
func (m *Measured) Object() *pyjson.Object {
	said := m.Met.Object().Set("both", m.Both).Set("unknown", m.Unknown).Set("said", m.Said)
	if m.SoldBefore != nil {
		said.Set("sold_before", *m.SoldBefore)
	}
	return said
}

func some(n *int) (met, known bool) { return n != nil && *n > 0, n != nil }

// measures say of a session whether it meets what measures a cause, and whether that is known. A cause that is not there
// is a judgement: nothing in a run or a trade says it.
var measures = map[string]struct {
	said string
	of   func(*Session, usual) (met, known bool)
}{
	"streak": {
		"Three losing trades or more one after the other",
		func(s *Session, _ usual) (bool, bool) { return s.Facts.LosingStreak >= losingStreak, true },
	},
	"deep_drawdown": {
		"The day fell from its own highest by half its loss limit or more",
		func(s *Session, _ usual) (bool, bool) {
			limit := s.Facts.LossLimit
			return limit != nil && *limit < 0 && s.Facts.Drawdown <= *limit*deepShare, limit != nil && *limit < 0
		},
	},
	"one_trade": {
		"The session ended up thanks to its best trade alone",
		func(s *Session, _ usual) (bool, bool) { return s.Facts.OneTrade, true },
	},
	"knock_out": {
		"A trade was knocked out (of a real one: closed at Saxo, not by WATA)",
		func(s *Session, _ usual) (bool, bool) { return some(s.Facts.KnockedOut) },
	},
	"release": {
		"A US release (FOMC, CPI, NFP or PCE) fell on that day",
		func(s *Session, _ usual) (bool, bool) { return s.Release, true },
	},
	"spread": {
		"A turbo was bought with more than twice the strategy's usual spread",
		func(s *Session, u usual) (bool, bool) {
			wide := slices.ContainsFunc(s.Facts.Spreads, func(x float64) bool { return x > timesUsual*u.spread })
			return wide, s.Facts.Spreads != nil
		},
	},
	"overtrading": {
		"More than twice the strategy's usual number of trades, and four at least",
		func(s *Session, u usual) (bool, bool) {
			return s.Trades >= manyTrades && float64(s.Trades) > timesUsual*u.trades, true
		},
	},
	"unpriced": {
		"A signal or a trade met a turbo without a quote",
		func(s *Session, _ usual) (bool, bool) { return some(s.Facts.Unquoted) },
	},
	"no_signal": {
		"No entry signal came",
		func(s *Session, _ usual) (bool, bool) {
			n := s.Facts.Entries
			return n != nil && *n == 0, n != nil
		},
	},
	"gap": {
		"The session opened on a gap up or down, as Market days types it",
		func(s *Session, _ usual) (bool, bool) { return s.Gap != "" && s.Gap != "flat", s.Gap != "" },
	},
	"against_trend": {
		"A trade lost against a session typed as a trend, which is known after the close",
		func(s *Session, _ usual) (bool, bool) { return some(s.Facts.AgainstTrend) },
	},
	"worked": {
		"The session ended up",
		func(s *Session, _ usual) (bool, bool) { return s.won(), true },
	},
}

// measure is what the sessions say of a cause, nil for one that nothing measures.
func measure(cause string, sessions []Session, u usual) *Measured {
	by, is := measures[cause]
	if !is {
		return nil
	}
	found := &Measured{Said: by.said}
	before := 0
	for i := range sessions {
		session := &sessions[i]
		met, known := by.of(session, u)
		if !known {
			found.Unknown++
			continue
		}
		found.Met.Of++
		if met {
			found.Met.With++
			if session.Noted(cause) {
				found.Both++
			}
		}
		if sold, _ := some(session.Facts.SoldBeforeRelease); sold {
			before++
		}
	}
	if cause == "release" {
		found.SoldBefore = &before
	}
	return found
}

// Met says of each session whether it meets what measures a cause: true, false, or nil when nothing says it.
func Met(cause string, sessions []Session) []any {
	found := make([]any, len(sessions))
	by, is := measures[cause]
	if !is {
		return found
	}
	u := usually(sessions)
	for i := range sessions {
		if met, known := by.of(&sessions[i], u); known {
			found[i] = met
		}
	}
	return found
}
