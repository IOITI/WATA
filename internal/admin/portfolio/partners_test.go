package portfolio

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func candidate(id string, results ...any) *Candidate {
	found := &Candidate{Member: member(id, 100, results...)}
	for _, its := range found.Days { // of its own moments, or all would copy one another
		for i := range its.Deals {
			its.Deals[i].Opened += float64(len(id)) * 1000
			its.Deals[i].Closed += float64(len(id)) * 1000
		}
	}
	return found
}

// The base loses every other session, and wins the rest.
func base(sessions int) *Candidate {
	results := make([]any, sessions)
	for i := range results {
		results[i] = 2.0
		if i%2 == 0 {
			results[i] = -2.0
		}
	}
	return &Candidate{Member: member("base", 100, results...)}
}

func made(sessions int, of func(i int) float64) []any {
	found := make([]any, sessions)
	for i := range found {
		found[i] = of(i)
	}
	return found
}

func row(answer *pyjson.Object, id string) *pyjson.Object {
	for _, one := range answer.Objects("rows") {
		if one.Get("configuration") == id {
			return one
		}
	}
	return nil
}

func TestPartnersAreRankedOnTheEarlierSessionsAlone(t *testing.T) {
	// Of twenty sessions, the first twelve rank. One that did well there and badly after goes before one that did the reverse:
	// the later ones are shown, and choose nothing.
	early := candidate("early", made(20, func(i int) float64 {
		if i < 12 {
			return 1
		}
		return -5
	})...)
	late := candidate("later-on", made(20, func(i int) float64 {
		if i < 12 {
			return 0.5
		}
		return 9
	})...)
	answer := (&Search{Base: base(20), Candidates: []*Candidate{late, early}}).Object()
	if rows := answer.Objects("rows"); len(rows) != 2 || rows[0].Get("configuration") != "early" {
		t.Fatalf("got %v", answer.Get("rows"))
	}
	first := row(answer, "early")
	if first.In("earlier").Get("sessions") != 6 || first.In("earlier").Get("mean") != 1.0 || first.In("later").Get("mean") != -5.0 {
		t.Errorf("on the six it lost of twelve, then of the four after: %v", first)
	}
	if half := first.In("earlier_half"); half.In("half").Get("lost") != 6 || half.In("base").Get("lost") != 6 || half.In("half").Get("worst_drawdown") != -0.5 {
		t.Errorf("half and half: %v", half)
	}
	if answer.Get("screened") != 2 || answer.Get("nobody") != false {
		t.Errorf("got %v", answer)
	}
}

func TestACandidateThatSharesFewSessionsOrTheBasesTradesIsNotRanked(t *testing.T) {
	same := &Candidate{Member: base(20).Member}
	same.ID = "copy"
	short := candidate("short", made(14, func(int) float64 { return 1 })...)
	answer := (&Search{Base: base(20), Candidates: []*Candidate{same, short}}).Object()
	if len(answer.Objects("rows")) != 0 || answer.Get("too_short") != 1 || answer.Objects("copies_of_base")[0].Get("configuration") != "copy" {
		t.Errorf("got %v", answer)
	}
}

func TestCopiesOfOneAnotherAndNeighboursGoUnderTheMostTested(t *testing.T) {
	one := candidate("one", made(20, func(int) float64 { return 1 })...)
	copied := &Candidate{Member: &Member{ID: "of-one", Name: "Of one", Days: map[string]*Day{}}}
	for i := range 18 {
		copied.Days[day(i)] = one.Days[day(i)]
	}
	first, second := candidate("in-one", made(20, func(int) float64 { return 1 })...), candidate("in-second", made(19, func(int) float64 { return 1 })...)
	first.Strategy, second.Strategy = "s", "s"
	first.Inputs, second.Inputs = pyjson.Obj("in_0", 5, "in_1", 2), pyjson.Obj("in_0", 6, "in_1", 2)
	other := candidate("in-another-one", made(17, func(int) float64 { return 1 })...)
	other.Strategy, other.Inputs = "s", pyjson.Obj("in_0", 9, "in_1", 9)
	answer := (&Search{Base: base(20), Candidates: []*Candidate{copied, one, second, first, other}}).Object()
	if len(answer.Objects("rows")) != 3 || answer.Get("screened") != 5 {
		t.Fatalf("got %v", answer.Get("rows"))
	}
	if near := row(answer, "one").Objects("near"); len(near) != 1 || near[0].Get("configuration") != "of-one" || near[0].Get("why") != "entries" {
		t.Errorf("got %v", near)
	}
	if near := row(answer, "in-one").Objects("near"); len(near) != 1 || near[0].Get("why") != "input" {
		t.Errorf("one input away, and two are too many: %v", near)
	}
}

func TestACausesFewSessionsAreAHypothesisOnly(t *testing.T) {
	wins := candidate("wins", made(20, func(int) float64 { return 1 })...)
	loses := candidate("loses", made(20, func(int) float64 { return -1 })...)
	few := &Search{Base: base(20), Candidates: []*Candidate{loses, wins}, Sessions: []string{day(0), day(2), day(3), "2026-11-02"}}
	answer := few.Object()
	if on := answer.In("on"); on.Get("sessions") != 3 || on.Get("hypothesis_only") != true || answer.Objects("rows")[0].Get("configuration") != "wins" {
		t.Errorf("got %v, %v", on, answer.Objects("rows"))
	}
	if first := row(answer, "wins"); first.In("later").Get("sessions") != 0 {
		t.Errorf("nothing is kept apart of three: %v", first)
	}
	few.Candidates = []*Candidate{loses}
	if few.Object().Get("nobody") != true {
		t.Error("nobody won there, and it is not said")
	}
	few.Sessions = nil
	for i := range 10 {
		few.Sessions = append(few.Sessions, day(i))
	}
	if on := few.Object().In("on"); on.Get("hypothesis_only") != false || on.Get("earlier") != 6 {
		t.Errorf("of ten, four are kept apart: %v", on)
	}
}

func TestFewLosingSessionsRankNobody(t *testing.T) {
	seldom := &Candidate{Member: member("base", 100, made(20, func(i int) float64 {
		if i < 4 {
			return -1
		}
		return 1
	})...)}
	answer := (&Search{Base: seldom, Candidates: []*Candidate{candidate("wins", made(20, func(int) float64 { return 1 })...)}}).Object()
	if answer.In("on").Get("too_few") != true || answer.Objects("rows")[0].Get("too_few") != true {
		t.Errorf("got %v", answer)
	}
}
