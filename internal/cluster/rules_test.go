package cluster

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What the made-up lives meet too seldom to hold: each danger set up exactly.

const s = time.Second

var noon = time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)

func standing(ready string) Document {
	d := Document{Cluster: "c", Serial: 5, Term: 2, Leader: "a", Ready: ready, Writer: "a", Write: "before"}
	for i, name := range []string{"a", "b", "v"} {
		d.Members = append(d.Members, Member{Name: name, Address: name + ":7443", Key: strings.Repeat(strconv.Itoa(i), 64), VoteOnly: name == "v"})
	}
	return d
}

func server(name string, ready string) *Rules {
	n := 0
	r := New(name, 0, Usual, func() string { n++; return name + strconv.Itoa(n) })
	r.Saw(0, standing(ready))
	return r
}

// leading is the server a that leads, at 1 s, its write accepted.
func leading(t *testing.T, ready string) *Rules {
	t.Helper()
	r := server("a", ready)
	o := r.Next(Sight{Now: s, Primary: true, Follower: ready, Waits: ready})
	if o.Leads || o.Write == nil {
		t.Fatalf("a leader that starts again leads before a write of its own is accepted: %+v", o)
	}
	r.Saw(s, o.Write.Document)
	if !r.Leading(s) {
		t.Fatal("it does not lead once its write is accepted")
	}
	return r
}

func TestAServerThatStartsAgainIsBoundByWhatItMayHavePromised(t *testing.T) {
	r := New("b", 100*s, Usual, func() string { return "x" })
	r.seen, r.seenAt = new(Document), 0 // it saw nothing change for long
	*r.seen = standing("b")
	if said := r.Refusal(Sight{Now: 117 * s, Online: true}); !strings.Contains(said, "promised") {
		t.Errorf("%q", said)
	}
	if said := r.Refusal(Sight{Now: 118 * s, Online: true}); said != "" {
		t.Errorf("%q", said)
	}
}

func TestATakeCutsTheCopyFirstAndThenPromisesNothing(t *testing.T) {
	r := server("b", "b")
	at := Sight{Now: 18 * s, Wall: noon, Online: true}
	o := r.Next(at)
	if !o.Cut || o.Follow != "" || o.Write != nil {
		t.Fatalf("the copy may still confirm rows to the leader: %+v", o)
	}
	at.Cut = true
	o = r.Next(at)
	if o.Write == nil || o.Write.Expected != 5 || o.Write.Document.Leader != "b" || o.Write.Document.Term != 3 || o.Write.Document.Ready != "" {
		t.Fatalf("%+v", o.Write)
	}
	if last := o.Write.Document.History[0]; last != (Change{At: noon, Term: 3, From: "a", To: "b", How: Took}) {
		t.Errorf("%+v", last)
	}
	if r.Asked(19*s, "a", 2) {
		t.Error("it promises to take nothing while its take may be accepted")
	}
	// Nor does its next agent, were this one to end here: it cannot know of that take before the vote answers it.
	if again := New("b", 19*s, Usual, nil); again.Asked(30*s, "a", 2) {
		t.Error("made again, it promises to take nothing, and may have taken the lead")
	}
	// Refused: the leader wrote first. It is a copy again.
	renewed := standing("b")
	renewed.Serial, renewed.Write = 6, "a's"
	r.Saw(20*s, renewed)
	if o = r.Next(Sight{Now: 20 * s, Online: true, Cut: true}); o.Cut || o.Follow != "a" || r.Leading(20*s) {
		t.Errorf("%+v", o)
	}
	if !r.Asked(20*s, "a", 2) || r.Asked(20*s, "v", 2) || r.Asked(20*s, "a", 1) {
		t.Error("it promises to the leader that it knows, for its term alone")
	}
}

func TestATakenLeadIsUsedOnceTheDatabaseIsItsOwn(t *testing.T) {
	r := server("b", "b")
	at := Sight{Now: 18 * s, Wall: noon, Online: true, Cut: true}
	r.Saw(18*s, r.Next(at).Write.Document)
	if o := r.Next(at); o.Leads || !o.Promote || o.KeepWaits || o.WaitFor != "" {
		t.Errorf("%+v", o)
	}
	at.Primary = true
	if o := r.Next(at); !o.Leads || o.Promote {
		t.Errorf("%+v", o)
	}
}

func TestAStandbyIsNamedReadyOnceEachWriteWaitsForIt(t *testing.T) {
	r := leading(t, "")
	at := Sight{Now: 2 * s, Primary: true, Follower: "b"}
	if o := r.Next(at); o.WaitFor != "b" || o.Write != nil {
		t.Fatalf("named before the writes wait for it: %+v", o)
	}
	at.Waits = "b"
	o := r.Next(at)
	if o.Write == nil || o.Write.Document.Ready != "b" {
		t.Fatalf("%+v", o)
	}
	// Named, perhaps: it may take over, so that this server no longer goes on by itself.
	if o = r.Next(Sight{Now: 10 * s, Primary: true}); o.Until != 17*s || o.WaitFor != "b" || o.Ask == nil || o.Ask.To != "b" {
		t.Errorf("%+v", o)
	}
	if o = r.Next(Sight{Now: 17 * s, Primary: true}); o.Leads {
		t.Errorf("%+v", o)
	}
}

func TestALostCopyIsWaitedForUntilItIsWrittenThatItIs(t *testing.T) {
	r := leading(t, "b")
	r.Next(Sight{Now: 2 * s, Primary: true})
	var write *Write
	for now := 3 * s; now <= 6*s; now += s {
		o := r.Next(Sight{Now: now, Primary: true, Waits: "b"})
		if o.WaitFor != "b" {
			t.Fatalf("no longer waited for at %s, before it is written", now)
		}
		if o.Write != nil && o.Write.Document.Ready == "" {
			write = o.Write
		} else if o.Write != nil {
			r.Saw(now, o.Write.Document)
		}
	}
	if write == nil {
		t.Fatal("not struck off after 4 s")
	}
	r.Saw(6*s, write.Document)
	if o := r.Next(Sight{Now: 6 * s, Primary: true}); o.WaitFor != "" || o.KeepWaits || !o.Leads {
		t.Errorf("%+v", o)
	}
}

// Its agent before may have written that a standby is ready, in a message that is still on its way.
func TestALeaderThatStartsAgainLetsNothingGoBeforeAWriteOfItsOwn(t *testing.T) {
	r := server("a", "")
	if o := r.Next(Sight{Now: s, Primary: true}); !o.KeepWaits {
		t.Errorf("%+v", o)
	}
	late := standing("b")
	late.Serial, late.Write = 6, "the agent's before"
	r.Saw(2*s, late)
	if o := r.Next(Sight{Now: 2 * s, Primary: true}); r.Leading(2*s) || o.KeepWaits || o.WaitFor != "b" {
		t.Errorf("a write that was refused lets it lead: %+v", o)
	}
}

func TestALeadLastsFromTheStartOfWhatRenewedIt(t *testing.T) {
	r := leading(t, "b")
	o := r.Next(Sight{Now: 5 * s, Primary: true, Follower: "b", Waits: "b"})
	r.Saw(12*s, o.Write.Document) // seven seconds on its way
	if o = r.Next(Sight{Now: 12 * s, Primary: true, Follower: "b", Waits: "b"}); o.Until != 20*s {
		t.Errorf("until %s", o.Until)
	}
	if o.Ask == nil || o.Ask.At != 12*s {
		t.Fatalf("%+v", o)
	}
	r.Promised(18*s, "v", 2, 12*s)
	r.Promised(18*s, "b", 1, 12*s)
	if r.until != 20*s {
		t.Error("another's promise, or one of another term, lets it lead")
	}
	if r.Promised(18*s, "b", 2, 12*s); r.until != 27*s {
		t.Errorf("until %s", r.until)
	}
}

func TestAServerThatSleptPastItsLeadNeedsAWriteToLeadAgain(t *testing.T) {
	r := leading(t, "") // nobody may take over by itself
	if o := r.Next(Sight{Now: 14 * s, Primary: true}); !o.Leads || o.Until != 29*s {
		t.Fatalf("%+v", o)
	}
	o := r.Next(Sight{Now: 60 * s, Primary: true}) // the operator may have had another lead meanwhile
	if o.Leads {
		t.Errorf("%+v", o)
	}
	if o = r.Next(Sight{Now: 61 * s, Primary: true}); o.Leads {
		t.Errorf("%+v", o)
	}
}

func TestTheLeadIsGivenOnceEverythingIsReceived(t *testing.T) {
	r := leading(t, "b")
	if r.Yield(2*s, "v") == nil || r.Yield(2*s, "") == nil {
		t.Error("given to a server that is not ready")
	}
	if err := r.Yield(2*s, "b"); err != nil {
		t.Fatal(err)
	}
	o := r.Next(Sight{Now: 2 * s, Primary: true, Follower: "b", Waits: "b"})
	if o.Leads || !o.Release || o.Write != nil {
		t.Fatalf("%+v", o)
	}
	o = r.Next(Sight{Now: 4 * s, Wall: noon, Primary: true, Released: true})
	if o.Write == nil || o.Write.Document.Leader != "b" || o.Write.Document.Term != 3 || o.Write.Document.History[0].How != Given {
		t.Fatalf("%+v", o)
	}
	b := server("b", "b")
	b.Saw(4*s, o.Write.Document)
	if got := b.Next(Sight{Now: 4 * s}); got.Leads || got.Promote || got.Write == nil {
		t.Errorf("it leads on another's write: %+v", got)
	}
}

func TestALeadThatCannotBeGivenIsKept(t *testing.T) {
	r := leading(t, "b")
	if err := r.Yield(2*s, "b"); err != nil {
		t.Fatal(err)
	}
	for now := 2 * s; now <= 63*s; now += s {
		o := r.Next(Sight{Now: now, Primary: true})
		if o.Write != nil {
			if o.Write.Document.Ready != "b" && now < 62*s {
				t.Fatalf("struck off at %s, its database being stopped on purpose", now)
			}
			r.Saw(now, o.Write.Document)
		}
		if o.Leads != (now > 62*s) {
			t.Fatalf("at %s: %+v", now, o)
		}
	}
}

func TestNobodyTakesOverWhen(t *testing.T) {
	good := Sight{Now: 30 * s, Wall: noon, Online: true}
	for why, change := range map[string]func(*Document, *Sight){
		"switched off":       func(d *Document, _ *Sight) { d.Hold = true },
		"not known to hold":  func(d *Document, _ *Sight) { d.Ready = "" },
		"reach the internet": func(_ *Document, at *Sight) { at.Online = false },
		"heard of":           func(_ *Document, at *Sight) { at.Now = 17 * s },
		"no copy":            func(_ *Document, at *Sight) { at.Primary = true },
		"taken 3 times a day": func(d *Document, _ *Sight) {
			d.History = slices.Repeat([]Change{{At: noon.Add(-time.Hour), How: Took}}, 3)
		},
	} {
		why = strings.Replace(why, "a day", "in a day", 1)
		d, at, r := standing("b"), good, New("b", 0, Usual, func() string { return "x" })
		change(&d, &at)
		r.Saw(0, d)
		if said := r.Refusal(at); !strings.Contains(said, why) {
			t.Errorf("%s: %q", why, said)
		}
		if o := r.Next(at); o.Cut || o.Write != nil {
			t.Errorf("%s: %+v", why, o)
		}
	}
	d, r := standing("b"), New("b", 0, Usual, func() string { return "x" })
	d.History = slices.Concat(slices.Repeat([]Change{{At: noon.Add(-25 * time.Hour), How: Took}}, 3), slices.Repeat([]Change{{At: noon, How: Given}}, 3))
	r.Saw(0, d)
	if said := r.Refusal(good); said != "" {
		t.Errorf("%q", said)
	}
}

func TestTheOperatorMakesAServerLead(t *testing.T) {
	r := server("b", "")
	if server("a", "").Force(0) == nil || server("v", "").Force(0) == nil || New("b", 0, Usual, nil).Force(0) == nil {
		t.Error("forced where it cannot be")
	}
	if err := r.Force(0); err != nil {
		t.Fatal(err)
	}
	if o := r.Next(Sight{Now: s}); !o.Cut || o.Write != nil {
		t.Fatalf("%+v", o)
	}
	o := r.Next(Sight{Now: 2 * s, Wall: noon, Cut: true})
	if o.Write == nil || o.Write.Document.History[0].How != Forced {
		t.Fatalf("%+v", o)
	}
	if o.Write.Document.Term != 3 {
		t.Errorf("term %d, where one vote gives the terms", o.Write.Document.Term)
	}
	r.Saw(2*s, o.Write.Document)
	if !r.Leading(2 * s) {
		t.Error("it does not lead")
	}
}

// The operator said that the leader is off. It is not, or it came back: the order is not carried out behind its back.
func TestAnOrderToLeadDoesNotStand(t *testing.T) {
	ordered := func() *Rules {
		r := server("b", "b")
		if err := r.Force(0); err != nil {
			t.Fatal(err)
		}
		if o := r.Next(Sight{Now: 2 * s, Online: true, Silent: true}); !o.Cut || o.Write != nil || !r.Ordered() {
			t.Fatalf("its database does not answer yet: %+v", o)
		}
		return r
	}
	goesOn := func(r *Rules, now time.Duration) {
		t.Helper()
		if o := r.Next(Sight{Now: now, Online: true, Cut: true}); r.Ordered() || o.Cut || o.Write != nil || o.Follow != "a" {
			t.Errorf("the order stands: %+v", o)
		}
	}
	r, renewed := ordered(), standing("b")
	renewed.Serial, renewed.Write = 6, "written before the order"
	if r.Saw(5*s, renewed); !r.Ordered() {
		t.Error("a write of before the order ends it")
	}
	renewed.Serial, renewed.Write = 7, "written since"
	r.Saw(7*s, renewed)
	goesOn(r, 7*s)

	r = ordered()
	r.seen.Hold = true // or it would take over by itself, nobody being heard of
	if r.Next(Sight{Now: 119 * s, Silent: true}); !r.Ordered() {
		t.Error("not carried out for less than two minutes")
	}
	goesOn(r, 120*s)
}

// Where the vote goes on with one server alone, those that it left behind may vote without it.
func TestAServerThatVotesAloneLeadsByOrderUnderATermThatNoOtherReaches(t *testing.T) {
	r := server("b", "b")
	r.Apart(true)
	if said := r.Refusal(Sight{Now: 30 * s, Online: true}); !strings.Contains(said, "votes alone") || !r.AwaitsOrder() {
		t.Errorf("it would take the lead by itself, beside those it left behind: %q", said)
	}
	if err := r.Force(30 * s); err != nil {
		t.Fatal(err)
	}
	if r.AwaitsOrder() {
		t.Error("it waits for another order as it carries this one out")
	}
	o := r.Next(Sight{Now: 30 * s, Wall: noon, Cut: true})
	if o.Write == nil || o.Write.Document.Term != noon.Unix() || o.Write.Document.History[0].Term != noon.Unix() {
		t.Fatalf("%+v", o.Write)
	}
	if r.Saw(30*s, o.Write.Document); !r.Leading(30*s) || r.AwaitsOrder() {
		t.Error("it does not lead")
	}

	// The last one that led may be the one that is left: without the others, its own vote did not let it lead.
	last := server("a", "b")
	last.Apart(true)
	if err := last.Force(30 * s); err != nil {
		t.Fatal(err)
	}
	if o = last.Next(Sight{Now: 30 * s, Wall: noon, Primary: true, Silent: true}); o.Write != nil && o.Write.Document.Term != 2 {
		t.Errorf("it leads without its database: %+v", o.Write)
	}
	last = server("a", "b")
	last.Apart(true)
	at := Sight{Now: 30 * s, Wall: noon.Add(time.Hour), Primary: true}
	if o = last.Next(at); o.Leads || o.Write != nil {
		t.Errorf("it takes up the lead of before by its own vote, with no order: another may have it: %+v", o)
	}
	_ = last.Force(30 * s)
	if at.Silent = true; last.Next(at).Write != nil {
		t.Error("it takes up the lead of before as the order waits for its database")
	}
	// Its database answers too late: the order is over, and another one is taken as the first was.
	at.Now = 30*s + Usual.Order
	if o = last.Next(at); o.Write != nil || !last.AwaitsOrder() {
		t.Errorf("the order that ran out: %+v", o)
	}
	at.Silent = false
	if o = last.Next(at); o.Write != nil {
		t.Errorf("it takes up the lead of before by its own vote, once its database answers: %+v", o)
	}
	if err := last.Force(at.Now); err != nil {
		t.Fatal(err)
	}
	if o = last.Next(at); o.Leads || o.Write == nil {
		t.Fatalf("%+v", o)
	}
	d := o.Write.Document
	if d.Leader != "a" || d.Ready != "" || d.Term != noon.Unix()+3600 || d.History[0].How != Forced {
		t.Errorf("%+v", d)
	}
	last.Saw(at.Now, d)
	if o = last.Next(at); !o.Leads || o.WaitFor != "" {
		t.Errorf("%+v", o)
	}

	// Started again, it goes on with the lead that the order gave.
	again := New("a", 200*s, Usual, func() string { return "again" })
	again.Apart(true)
	again.Saw(200*s, d)
	if at.Now = 201 * s; again.AwaitsOrder() || again.Next(at).Write == nil {
		t.Error("a lead that an order gave is not taken up again")
	}
}

func TestALeadIsOverOnceALaterOneIsHeardOf(t *testing.T) {
	r := leading(t, "")
	r.Overtaken(2)
	if o := r.Next(Sight{Now: 2 * s, Primary: true}); !o.Leads {
		t.Error("its own term ends its lead")
	}
	r.Overtaken(9)
	o := r.Next(Sight{Now: 5 * s, Primary: true})
	if o.Leads || o.Write == nil {
		t.Fatalf("%+v", o)
	}
	r.Saw(5*s, o.Write.Document) // its own vote still takes what it writes
	if o = r.Next(Sight{Now: 5 * s, Primary: true}); o.Leads || r.Leading(5*s) {
		t.Errorf("led again under the term of before: %+v", o)
	}
	if said := r.Refusal(Sight{Now: 5 * s}); !strings.Contains(said, "later lead") {
		t.Errorf("%q", said)
	}
	later := r.Seen().copied()
	later.Serial, later.Term, later.Writer, later.Write = later.Serial+3, 10, "b", "given back"
	r.Saw(10*s, later)
	if o = r.Next(Sight{Now: 10 * s, Primary: true}); o.Write == nil {
		t.Fatalf("%+v", o)
	}
	r.Saw(10*s, o.Write.Document)
	if !r.Leading(10 * s) {
		t.Error("it does not lead under a later term")
	}

	// Nor does a server that waits take over, or bind itself, by a vote that was left behind.
	b := server("b", "b")
	b.Overtaken(9)
	if o := b.Next(Sight{Now: 30 * s, Online: true}); o.Cut || b.Asked(30*s, "a", 2) {
		t.Errorf("%+v", o)
	}
}

func TestADocumentOfALaterTermIsTheNewerOne(t *testing.T) {
	r := server("b", "b")
	forced := standing("")
	forced.Serial, forced.Term, forced.Leader, forced.Write = 6, noon.Unix(), "b", "by order"
	r.Saw(s, forced)
	before := standing("b") // those that were left behind went on writing
	before.Serial, before.Write = 400, "a's"
	if r.Saw(2*s, before); r.Seen().Leader != "b" || r.Seen().Serial != 6 {
		t.Errorf("%+v", r.Seen())
	}
}

// With automatic takeover switched off, nobody takes the lead when the leader is not heard of: it goes on without the vote.
func TestALeaderGoesOnWithoutTheVoteWhileNobodyMayTakeOver(t *testing.T) {
	r := leading(t, "b")
	if err := r.Edit(2*s, func(d *Document) error { d.Hold = true; return nil }); err != nil {
		t.Fatal(err)
	}
	o := r.Next(Sight{Now: 2 * s, Primary: true, Follower: "b", Waits: "b"})
	if o.Until != 16*s {
		t.Fatalf("not written yet, and counted on: until %s", o.Until)
	}
	r.Saw(2*s, o.Write.Document)
	for now := 3 * s; now <= 90*s; now += s { // the vote answers nothing, nor does the other server
		if o = r.Next(Sight{Now: now, Primary: true, Waits: "b"}); !o.Leads || o.WaitFor != "b" {
			t.Fatalf("at %s: %+v", now, o)
		}
	}
	r.Saw(90*s, r.op.Document)
	if err := r.Edit(90*s, func(d *Document) error { d.Hold = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if o = r.Next(Sight{Now: 91 * s, Primary: true, Follower: "b", Waits: "b"}); o.Write == nil || o.Write.Document.Hold {
		t.Fatalf("%+v", o)
	}
	if o = r.Next(Sight{Now: 104 * s, Primary: true, Follower: "b", Waits: "b"}); !o.Leads {
		t.Errorf("%+v", o)
	}
	if o = r.Next(Sight{Now: 105 * s, Primary: true, Follower: "b", Waits: "b"}); o.Leads {
		t.Error("switched on again, perhaps: the other one may take over, and this one still goes on by itself")
	}
}

func TestAChangeThatNoLongerHoldsNeverStopsTheLead(t *testing.T) {
	r := leading(t, "b")
	comes := func(d *Document) error {
		d.Members = append(d.Members, Member{Name: "c", Address: "c:7443", Key: strings.Repeat("9", 64)})
		return nil
	}
	if err := r.Edit(2*s, comes); err != nil {
		t.Fatal(err)
	}
	if r.Edit(2*s, comes) == nil {
		t.Error("one server is let in twice")
	}
	// Taken while each held, though not together: what the leader writes can still be a document.
	r.edits = append(r.edits, comes, func(d *Document) error { d.Hold = true; return nil })
	o := r.Next(Sight{Now: 2 * s, Primary: true, Follower: "b", Waits: "b"})
	if o.Write == nil || o.Write.Document.Check() != nil || len(o.Write.Document.Members) != 4 || !o.Write.Document.Hold {
		t.Fatalf("%+v", o.Write)
	}
	if r.Saw(2*s, o.Write.Document); r.Changing() {
		t.Error("a change that cannot be made is tried for ever")
	}
}

func TestALeadThatTheVoteDoesNotLetGiveIsKept(t *testing.T) {
	r := leading(t, "b")
	r.Next(Sight{Now: 5 * s, Primary: true, Follower: "b", Waits: "b"}) // its renewal has no answer
	if err := r.Yield(5*s, "b"); err != nil {
		t.Fatal(err)
	}
	for now := 6 * s; now <= 66*s; now += s {
		o := r.Next(Sight{Now: now, Primary: true, Follower: "b", Waits: "b", Released: true})
		if o.Ask != nil {
			r.Promised(now, "b", 2, now)
		}
		if o.Leads != (now > 65*s) {
			t.Fatalf("at %s: %+v", now, o)
		}
	}
}

func TestTheLeaderAloneChangesTheCluster(t *testing.T) {
	hold := func(d *Document) error { d.Hold, d.Leader, d.Term = true, "v", 9; return nil }
	if server("b", "b").Edit(s, hold) == nil {
		t.Error("changed by a server that does not lead")
	}
	r := leading(t, "b")
	if err := r.Edit(2*s, func(*Document) error { return errors.New("no") }); err == nil {
		t.Error("a change that fails is taken")
	}
	if r.Edit(2*s, func(d *Document) error { d.Members = d.Members[1:]; return nil }) == nil {
		t.Error("the leader is removed")
	}
	if err := r.Edit(2*s, hold); err != nil {
		t.Fatal(err)
	}
	if err := r.Edit(2*s, func(d *Document) error { d.Members = d.Members[:1]; return nil }); err != nil {
		t.Fatal(err)
	}
	o := r.Next(Sight{Now: 2 * s, Primary: true, Follower: "b", Waits: "b"})
	d := o.Write.Document
	if !d.Hold || d.Leader != "a" || d.Term != 2 || len(d.Members) != 1 || d.Ready != "" {
		t.Errorf("%+v", d)
	}
	if o.WaitFor != "b" {
		t.Error("a server that may still take over is no longer waited for")
	}
	r.Saw(3*s, d)
	if o = r.Next(Sight{Now: 3 * s, Primary: true}); o.Write != nil || o.WaitFor != "" {
		t.Errorf("written twice: %+v", o)
	}
}

func TestAWriteWithoutAnAnswerIsSentAgainTheSame(t *testing.T) {
	r := leading(t, "b")
	first := r.Next(Sight{Now: 5 * s, Primary: true, Follower: "b"}).Write
	if o := r.Next(Sight{Now: 10 * s, Primary: true, Follower: "b"}); o.Write != nil {
		t.Errorf("%+v", o.Write)
	}
	o := r.Next(Sight{Now: 11 * s, Primary: true, Follower: "b"})
	if o.Write == nil || o.Write.Document.Write != first.Document.Write || o.Write.Expected != first.Expected || !o.Read {
		t.Errorf("%+v", o)
	}
}

func TestALeaderWhoseDatabaseIsDeadLetsTheReadyServerTakeOver(t *testing.T) {
	r := leading(t, "b")
	last := time.Duration(0)
	for now := 2 * s; now <= 60*s; now += s {
		o := r.Next(Sight{Now: now, Primary: true, Waits: "b", Silent: true})
		if o.Write != nil {
			if last = now; o.Write.Document.Ready != "b" {
				t.Fatalf("at %s the only server that could go on is struck off", now)
			}
			r.Saw(now, o.Write.Document)
		}
		if late := now > 22*s; late && (o.Write != nil || o.Ask != nil) {
			t.Fatalf("at %s it still holds the lead: %+v", now, o)
		}
	}
	if last < 17*s || r.Leading(60*s) {
		t.Errorf("last renewed at %s", last)
	}
	// It answers again before anybody took over: the lead is this server's still.
	if o := r.Next(Sight{Now: 61 * s, Primary: true, Follower: "b", Waits: "b"}); o.Write == nil || o.Write.Document.Leader != "a" {
		t.Errorf("%+v", o)
	}

	// With nobody to take over, or takeover switched off, it goes on.
	for _, ready := range []string{"", "b"} {
		r := server("a", ready)
		r.seen.Hold = ready != ""
		for now := s; now <= 60*s; now += s {
			if o := r.Next(Sight{Now: now, Primary: true, Waits: ready, Silent: true}); o.Write != nil {
				r.Saw(now, o.Write.Document)
			}
		}
		if !r.Leading(60 * s) {
			t.Errorf("ready %q: it let the lead go to nobody", ready)
		}
	}
}
