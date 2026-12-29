// Package causes counts, for one strategy, how often each cause was noted of its sessions: out of how many sessions
// somebody looked at, what they made, whether it came back after the last change, and what the runs themselves measure
// beside it. A note is written once the result is known, by whoever looked at that day: a cause counted only where
// somebody looked is no frequency, so every count is given with what it is counted out of.
package causes

import (
	"cmp"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	// A cause is recurring once it was noted on LeastSessions sessions, in LeastWeeks different weeks.
	LeastSessions = 4
	LeastWeeks    = 3
	// LeastSince is the fewest noted sessions after a change that say something of it.
	LeastSince = 5
	// flat is how far from 0 a session's result counts as neither won nor lost: the day map's own tie.
	flat = 0.05
)

// What the sessions noted since a change say of a cause.
const (
	TooEarly = "too_early"
	NotSeen  = "not_seen_since"
	Still    = "still_there"
)

// Session is a session of the index, as the strategy traded it.
type Session struct {
	Day pytime.Date
	// Opens is when it opened, in seconds: a change made before it is one it was traded with.
	Opens float64
	// Its type, known once it was over: "" where it has none.
	Shape, Size, Gap string
	// Release says that a US release fell on that day.
	Release bool
	// Percent is what the strategy made of it, its trades one after the other.
	Percent float64
	Trades  int
	Facts   Facts
	// Version is that of the script it was traded with, 0 where nothing says it.
	Version int
	// Notes are those that count for the strategy, as Counting gives them.
	Notes []*pyjson.Object
}

func (s *Session) lost() bool { return s.Percent < -flat }
func (s *Session) won() bool  { return s.Percent > flat }

// Noted says whether a note that counts names a cause of the session.
func (s *Session) Noted(cause string) bool {
	return slices.ContainsFunc(s.Notes, func(note *pyjson.Object) bool { return slices.Contains(note.List("causes"), any(cause)) })
}

// Change is what the strategy ran, or a setting it was traded with, made otherwise at a moment.
type Change struct {
	At float64
	// Kind is what changed, Said how a page and a tool say it.
	Kind string
	Said *pyjson.Object
	// Aside says that it is no correction, only shown on the time line: the rule taken live, say.
	Aside bool
	// Version is that of a script saved then, 0 for another change: a session that a run of an earlier one traded since says
	// nothing of it.
	Version int
}

// Counted is how many of some noted sessions carry a cause.
type Counted struct{ With, Of int }

// Object is the two numbers, never one without the other.
func (c Counted) Object() *pyjson.Object { return pyjson.Obj("with", c.With, "of", c.Of) }

// Counting are the notes that count for a strategy (rule:<id>, configuration:<id> or script:<id>), by their day, and how
// many of the days given hold one that names no strategy at all. A note answered by a later one counts no more: its
// answer stands for it. configurationOf names the configuration a run is of, "" for one that is gone.
func Counting(notes []*pyjson.Object, strategy string, configurationOf func(run string) string,
) (byDay map[string][]*pyjson.Object, unnamed []*pyjson.Object) {
	answered := daynotes.Answered(notes)
	byID := map[string]*pyjson.Object{}
	for _, note := range notes {
		byID[note.Text("id")] = note
	}
	byDay = map[string][]*pyjson.Object{}
	for _, note := range notes {
		if answered[note.Text("id")] {
			continue
		}
		switch of := about(note, byID, configurationOf); of {
		case strategy:
			byDay[note.Text("day")] = append(byDay[note.Text("day")], note)
		case "":
			unnamed = append(unnamed, note)
		}
	}
	return byDay, unnamed
}

// about is the strategy a note explains: the one it names, else the configuration that every run it rests on is of, else
// that of the note it answers; "" when none of them says.
func about(note *pyjson.Object, byID map[string]*pyjson.Object, configurationOf func(string) string) string {
	for range byID { // a note answers an earlier one: never more steps than there are notes
		if note == nil {
			return ""
		}
		if of := note.Text("about"); of != "" {
			return of
		}
		if of := sameConfiguration(note, configurationOf); of != "" {
			return daynotes.Configuration + ":" + of
		}
		note = byID[note.Text("answers")]
	}
	return ""
}

func sameConfiguration(note *pyjson.Object, configurationOf func(string) string) string {
	found := ""
	for _, run := range note.List("runs") {
		id, _ := run.(string)
		of := configurationOf(id)
		if of == "" || found != "" && of != found {
			return ""
		}
		found = of
	}
	return found
}

// Coverage is how many of the sessions somebody noted.
type Coverage struct {
	Sessions, Noted     int
	Losing, LosingNoted int
	Winning, WonNoted   int
	Flat, FlatNoted     int
	Untraded            int // of them all, those without a trade
	// Without are the losing sessions nobody noted, the newest first.
	Without []string
}

// Object is all of it.
func (c Coverage) Object() *pyjson.Object {
	return pyjson.Obj("sessions", c.Sessions, "noted", c.Noted, "losing", c.Losing, "losing_noted", c.LosingNoted,
		"winning", c.Winning, "winning_noted", c.WonNoted, "flat", c.Flat, "flat_noted", c.FlatNoted,
		"untraded", c.Untraded, "losing_without", c.Without)
}

// Cover counts the sessions somebody noted. They are in the order of their days.
func Cover(sessions []Session) Coverage {
	found := Coverage{Sessions: len(sessions), Without: []string{}}
	for i := range slices.Backward(sessions) {
		session := &sessions[i]
		noted := 0
		if len(session.Notes) > 0 {
			noted = 1
		}
		found.Noted += noted
		if session.Trades == 0 {
			found.Untraded++
		}
		switch {
		case session.lost():
			found.Losing++
			found.LosingNoted += noted
			if noted == 0 {
				found.Without = append(found.Without, session.Day.String())
			}
		case session.won():
			found.Winning++
			found.WonNoted += noted
		default:
			found.Flat++
			found.FlatNoted += noted
		}
	}
	return found
}

// Row is what the notes say of one cause.
type Row struct {
	Cause string
	// Sessions are those it was noted on, out of those somebody noted; Losing those of them that lost.
	Sessions    Counted
	Weeks       int
	Losing      Counted
	First, Last string
	// Percent is what those sessions made one after the other, Worst the worst of them. A session with several causes is in
	// the row of each: two rows are never added.
	Percent, Worst float64
	WorstDay       string
	Recurring      bool
	// Since is what came after the last change, nil when there was none.
	Since *Since
	// Measured is what the sessions' own trades say, noted or not; nil for a cause that nothing measures.
	Measured *Measured
}

// Since is a cause before and after a change.
type Since struct {
	Change        Change
	Before, After Counted
	// Older are the sessions noted since that were traded with an earlier version: on neither side.
	Older   int
	Verdict string
}

func (s *Since) object() *pyjson.Object {
	said := s.Change.object().Set("before", s.Before.Object()).Set("after", s.After.Object()).Set("verdict", s.Verdict)
	if s.Older > 0 {
		said.Set("older", s.Older)
	}
	return said
}

func (c Change) object() *pyjson.Object {
	said := pyjson.Obj("at", pytime.ISOSeconds(pytime.FromTimestamp(c.At, time.UTC)), "kind", c.Kind, "correction", !c.Aside)
	for key, value := range c.Said.All() {
		said.Set(key, value)
	}
	return said
}

// Object is the row as a page and a tool have it.
func (r *Row) Object() *pyjson.Object {
	said := pyjson.Obj("cause", r.Cause, "sessions", r.Sessions.With, "noted", r.Sessions.Of, "weeks", r.Weeks,
		"losing", r.Losing.With, "losing_noted", r.Losing.Of, "first", pyjson.TextOrNull(r.First), "last", pyjson.TextOrNull(r.Last),
		"percent", nil, "worst", nil, "worst_day", pyjson.TextOrNull(r.WorstDay), "recurring", r.Recurring, "since", nil,
		"measured", nil)
	if r.Sessions.With > 0 {
		said.Set("percent", r.Percent).Set("worst", r.Worst)
	}
	if r.Since != nil {
		said.Set("since", r.Since.object())
	}
	if r.Measured != nil {
		said.Set("measured", r.Measured.Object())
	}
	return said
}

// neverRecurring are the causes that name no failure of their own.
var neverRecurring = []string{"worked", "other"}

// Rows are what the notes say of each cause, those noted most first, then those only measured. sessions are in the order
// of their days, changes in that of their moments.
func Rows(sessions []Session, changes []Change) []*Row {
	noted := looked(sessions)
	usual := usually(sessions)
	losing := 0
	for i := range noted {
		if noted[i].lost() {
			losing++
		}
	}
	last := lastCorrection(changes)
	found := make([]*Row, len(daynotes.Causes))
	for place, cause := range daynotes.Causes {
		row := &Row{Cause: cause, Sessions: Counted{Of: len(noted)}, Losing: Counted{Of: losing}, Measured: measure(cause, sessions, usual)}
		weeks := map[[2]int]bool{}
		var results []float64
		for i := range noted {
			session := &noted[i]
			if !session.Noted(cause) {
				continue
			}
			day := session.Day.String()
			if row.First == "" {
				row.First = day
			}
			row.Last = day
			if len(results) == 0 || session.Percent < row.Worst {
				row.Worst, row.WorstDay = session.Percent, day
			}
			results = append(results, session.Percent)
			if session.lost() {
				row.Losing.With++
			}
			year, week := session.Day.ISOWeek()
			weeks[[2]int{year, week}] = true
		}
		row.Sessions.With, row.Weeks, row.Percent = len(results), len(weeks), rules.Compounded(results)
		row.Recurring = len(results) >= LeastSessions && len(weeks) >= LeastWeeks && !slices.Contains(neverRecurring, cause)
		if last != nil {
			row.Since = since(noted, cause, *last)
		}
		found[place] = row
	}
	slices.SortStableFunc(found, func(a, b *Row) int { return cmp.Compare(b.Sessions.With, a.Sessions.With) })
	return found
}

// looked are the sessions somebody noted.
func looked(sessions []Session) []Session {
	var found []Session
	for _, session := range sessions {
		if len(session.Notes) > 0 {
			found = append(found, session)
		}
	}
	return found
}

func lastCorrection(changes []Change) *Change {
	for _, change := range slices.Backward(changes) {
		if !change.Aside {
			return &change
		}
	}
	return nil
}

func since(noted []Session, cause string, change Change) *Since {
	found := &Since{Change: change}
	for i := range noted {
		side := &found.Before
		if noted[i].Opens >= change.At {
			if noted[i].Version < change.Version {
				found.Older++
				continue
			}
			side = &found.After
		}
		side.Of++
		if noted[i].Noted(cause) {
			side.With++
		}
	}
	switch {
	case found.After.Of < LeastSince:
		found.Verdict = TooEarly
	case found.After.With <= 1:
		found.Verdict = NotSeen
	default:
		found.Verdict = Still
	}
	return found
}

// Line is a cause before and after each change, in the order of their moments.
func Line(sessions []Session, cause string, changes []Change) []*pyjson.Object {
	noted, found := looked(sessions), []*pyjson.Object{}
	for _, change := range changes {
		found = append(found, since(noted, cause, change).object())
	}
	return found
}

// After is how many of the sessions noted from a moment on carry a cause.
func After(sessions []Session, cause string, moment float64) Counted {
	return since(looked(sessions), cause, Change{At: moment}).After
}

// Kinds are how many of the noted sessions of each type carry a cause: by shape, by size.
func Kinds(sessions []Session, cause string, shapes, sizes []string) *pyjson.Object {
	noted := looked(sessions)
	by := func(names []string, of func(*Session) string) *pyjson.Object {
		counts := &pyjson.Object{}
		for _, name := range names {
			var counted Counted
			for i := range noted {
				if of(&noted[i]) == name {
					counted.Of++
					if noted[i].Noted(cause) {
						counted.With++
					}
				}
			}
			counts.Set(name, counted.Object())
		}
		return counts
	}
	return pyjson.Obj("shape", by(shapes, func(s *Session) string { return s.Shape }), "size", by(sizes, func(s *Session) string { return s.Size }))
}
