package portfolio

import (
	"slices"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	leastCorrelated = 10  // sessions, or no correlation is said
	apart           = 300 // two entries of the same way within so many seconds are the same trade
	// NearCopy is the share of the lesser side's entries, in percent, from which one strategy is a near copy of another.
	NearCopy = 50
	// Fewer entries than these make no copy: two or three meet by chance.
	leastEntries = 5
)

// Beside is what one member did of the sessions that another lost.
type Beside struct{ Lost, Won, LostToo, Flat, Idle int }

func beside(one, other *Member, days []string) Beside {
	found := Beside{}
	for _, day := range days {
		if !lost(one.Days[day].Made) {
			continue
		}
		found.Lost++
		switch theirs := other.Days[day]; {
		case len(theirs.Deals) == 0:
			found.Idle++
		case won(theirs.Made):
			found.Won++
		case lost(theirs.Made):
			found.LostToo++
		default:
			found.Flat++
		}
	}
	return found
}

func (b Beside) object(one, other *Member) *pyjson.Object {
	return pyjson.Obj("of", one.ID, "lost", b.Lost, "other", other.ID, "won", b.Won, "lost_too", b.LostToo, "flat", b.Flat, "idle", b.Idle)
}

// Copies says how far two strategies take the same trades: the entries paired, by their way and their moment, of the lesser
// side's.
type Copies struct {
	Paired, Of int
	Share      *float64 // in percent, nil without an entry
}

// Near says that one is a near copy of the other: it complements nothing.
func (c Copies) Near() bool { return c.Of >= leastEntries && c.Share != nil && *c.Share >= NearCopy }

func copies(one, other *Member, days []string) Copies {
	ones, others := one.entries(days), other.entries(days)
	pairs, _, _ := paired.Entries(ones, others, apart)
	found := Copies{Paired: len(pairs), Of: min(len(ones), len(others))}
	if found.Of > 0 {
		found.Share = new(pynum.Round(float64(found.Paired)*100/float64(found.Of), 0))
	}
	return found
}

func (c Copies) object() *pyjson.Object {
	return pyjson.Obj("paired", c.Paired, "of", c.Of, "share_percent", pyjson.OrNull(c.Share), "near", c.Near())
}

// overlap is how long two members held a position, and held one at the same moment: the same way, twice exposed, or opposite
// ways, two spreads paid for nothing.
func overlap(one, other *Member, days []string) *pyjson.Object {
	held := func(m *Member) (long float64) {
		for _, day := range days {
			for _, deal := range m.Days[day].Deals {
				long += deal.Closed - deal.Opened
			}
		}
		return long
	}
	same, opposite := 0.0, 0.0
	for _, day := range days {
		for _, a := range one.Days[day].Deals {
			for _, b := range other.Days[day].Deals {
				together := min(a.Closed, b.Closed) - max(a.Opened, b.Opened)
				switch {
				case together <= 0:
				case a.Long == b.Long:
					same += together
				default:
					opposite += together
				}
			}
		}
	}
	minutes := func(seconds float64) float64 { return pynum.Round(seconds/60, 0) }
	ones, others := held(one), held(other)
	share := func(of float64) any {
		if least := min(ones, others); least > 0 {
			return pynum.Round(of*100/least, 0)
		}
		return nil
	}
	return pyjson.Obj("held_minutes", []any{minutes(ones), minutes(others)}, "same_minutes", minutes(same), "opposite_minutes", minutes(opposite),
		"same_percent", share(same), "opposite_percent", share(opposite))
}

// pair is two members beside one another on the sessions of the portfolio.
type pair struct {
	one, other  *Member
	correlation *float64
	copies      Copies
}

func pairOf(one, other *Member, days []string) *pair {
	return &pair{one, other, correlation(one.made(days), other.made(days)), copies(one, other, days)}
}

func (p *pair) object(days []string, shape func(day string) string) *pyjson.Object {
	kinds := []any{}
	for _, kind := range daykind.Shapes {
		of := slices.DeleteFunc(slices.Clone(days), func(day string) bool { return shape(day) != kind })
		if len(of) == 0 {
			continue
		}
		one, other := beside(p.one, p.other, of), beside(p.other, p.one, of)
		kinds = append(kinds, pyjson.Obj("kind", kind, "sessions", len(of), "lost", []any{one.Lost, other.Lost}, "lost_both", one.LostToo))
	}
	return pyjson.Obj("members", []any{p.one.ID, p.other.ID}, "correlation", pyjson.OrNull(p.correlation),
		"when_lost", []any{beside(p.one, p.other, days).object(p.one, p.other), beside(p.other, p.one, days).object(p.other, p.one)},
		"by_shape", kinds, "overlap", overlap(p.one, p.other, days), "copies", p.copies.object())
}
