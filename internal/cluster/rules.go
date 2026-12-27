package cluster

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// Timing is how long each thing lasts. A server that leads stops by itself after Lead; the others wait for Wait. What stands
// between the two is what its programs take to end, and what two clocks may drift apart meanwhile.
type Timing struct {
	Renew    time.Duration // the leader writes this often
	Lead     time.Duration // how long an accepted write lets it lead, from when it was begun
	Wait     time.Duration // how long a standby sees nothing change before it takes over, and how long its promise binds it
	Again    time.Duration // a write without an answer is sent again, the same
	Ask      time.Duration // how often a promise is asked for
	Strike   time.Duration // how long a copy may be behind before its server is no longer ready
	Look     time.Duration // how often a standby reads the document
	LookLead time.Duration // and the leader, which learns it from its writes
	Yield    time.Duration // how long a server tries to give the lead before it goes on
	Silent   time.Duration // how long the leader's database may answer nothing before the lead is let go
	Saxo     time.Duration // how long the leader may not reach Saxo before it gives the lead to a ready server that does
	Order    time.Duration // how long an order to lead stands that this server could not carry out
}

// Usual are the times WATA runs with.
var Usual = Timing{
	Renew: 4 * time.Second, Lead: 15 * time.Second, Wait: 18 * time.Second, Again: 5 * time.Second, Ask: 2 * time.Second,
	Strike: 4 * time.Second, Look: 2 * time.Second, LookLead: 6 * time.Second, Yield: 60 * time.Second, Silent: 20 * time.Second,
	Saxo: 20 * time.Second, Order: 2 * time.Minute,
}

// takesADay is how many times a day the lead may be taken by itself: past it something else is wrong, and a person looks.
const takesADay = 3

// Sight is what a server sees of itself and of the others at a moment.
type Sight struct {
	Now  time.Duration // its own clock, which never goes back and counts the time it sleeps
	Wall time.Time     // the time of day, for the history alone

	Online   bool   // it reaches the internet
	Primary  bool   // its database is written to, and is no copy
	Cut      bool   // its copy receives nothing more
	Follower string // to the leader: the server whose copy is in step with it, "" for none
	Waits    string // to the leader: the server that each confirmed write waits for by now, "" for none
	Silent   bool   // its database does not answer
	Released bool   // it stopped all that writes, and the server that is to lead has received everything
}

// Orders are what a server has to do now. All but Read, Write and Ask are states to be in, not steps: carried out again they
// change nothing.
type Orders struct {
	Read  bool
	Write *Write
	Ask   *Ask

	Leads bool          // its programs may act
	Until time.Duration // until then, by its own clock

	KeepWaits bool   // leave what the confirmed writes wait for as it is
	WaitFor   string // otherwise have them wait for this server, "" for none

	Follow  string // be a copy of this server, "" for no change
	Cut     bool   // receive nothing more
	Promote bool   // make the copy the database
	Release bool   // stop all that writes, and see that the next leader has everything
}

// Write is a document to put in the place of the one with the serial before.
type Write struct {
	Expected int64
	Document Document
}

// Ask is a request to a server not to take over.
type Ask struct {
	To   string
	Term int64
	At   time.Duration
}

// underWay is a write whose outcome is not known.
type underWay struct {
	Write
	began time.Duration
	sent  time.Duration
	take  bool
	edits int
}

// Rules is what one server knows. It is owned by one goroutine.
type Rules struct {
	name string
	t    Timing
	id   func() string // a new id at each call

	seen   *Document
	seenAt time.Duration
	op     *underWay

	leads      bool
	until      time.Duration
	accepted   time.Duration // when its last accepted write began
	tried      time.Duration
	bound      time.Duration // it promised to take nothing until then
	behind     time.Duration // since when the ready server's copy is behind
	isBehind   bool
	silent     time.Duration // since when its own database does not answer
	isSilent   bool
	waits      string
	waitsKnown bool

	nextLook, nextAsk time.Duration
	cutting           bool

	forced   bool // the operator told it to lead
	forcedAt time.Duration
	apart    bool  // the vote goes on with this server alone: the others may vote without it
	later    int64 // the latest term that another server knows of

	yieldTo    string
	yieldSince time.Duration

	edits []func(*Document) error
}

// New is a server that has just started, and remembers nothing: what it may have promised still binds it.
func New(name string, now time.Duration, t Timing, id func() string) *Rules {
	return &Rules{name: name, t: t, id: id, seenAt: now, bound: now + t.Wait, accepted: now - time.Hour, tried: now - time.Hour,
		nextLook: now, nextAsk: now}
}

// Seen is the newest document this server knows of, nil for none.
func (r *Rules) Seen() *Document { return r.seen }

// Leading says whether this server holds the lead now, whatever its database is.
func (r *Rules) Leading(now time.Duration) bool { return r.leads && now < r.until }

// Saw takes in a document that stands, or stood, where the servers vote: read there, or answered to a write.
func (r *Rules) Saw(now time.Duration, d Document) {
	if r.seen == nil || d.Edition().After(r.seen.Edition()) {
		if d.Writer != r.name && r.op == nil && now-r.forcedAt > r.t.Renew+r.t.Look {
			r.forced = false // written since the order: the leader is not off, as the operator had said
		}
		stands := d.copied()
		r.seen, r.seenAt = &stands, now
	}
	if op := r.op; op != nil {
		switch {
		case d.Write == op.Document.Write: // its own, accepted
			r.op, r.forced, r.cutting = nil, false, false
			r.edits = r.edits[op.edits:]
			if d.Leader == r.name && r.seen.Leader == r.name && d.Term >= r.later {
				if op.take {
					r.waits, r.waitsKnown, r.isBehind = "", true, false
				}
				r.accepted, r.leads, r.until = op.began, true, max(r.until, op.began+r.t.Lead)
			}
		case d.Serial > op.Expected: // another was: this one never can be
			r.op, r.forced, r.cutting = nil, false, false
		}
	}
	if r.seen.Leader != r.name {
		r.leads, r.yieldTo, r.edits = false, "", nil
	}
}

// Asked answers a leader that wants a promise that this server takes nothing for a while.
func (r *Rules) Asked(now time.Duration, from string, term int64) bool {
	if r.op != nil || r.forced || r.seen == nil || r.seen.Leader != from || r.seen.Term != term || from == r.name || term < r.later {
		return false
	}
	r.bound = max(r.bound, now+r.t.Wait)
	return true
}

// Promised takes in the promise of a server that was asked at a moment of this server's clock.
func (r *Rules) Promised(now time.Duration, from string, term int64, asked time.Duration) {
	if r.Leading(now) && r.seen.Term == term && from == r.mayTake() && asked <= now {
		r.until = max(r.until, asked+r.t.Lead)
	}
}

// mayTake is the one server that may take over by itself, as far as this one knows: "" for none.
func (r *Rules) mayTake() string {
	if r.op != nil && r.op.Document.Ready != "" {
		return r.op.Document.Ready // named, though the answer has not come
	}
	return r.seen.Ready
}

// Yield begins to give the lead to the server that is ready.
func (r *Rules) Yield(now time.Duration, to string) error {
	switch {
	case !r.Leading(now):
		return errors.New("This server does not lead: it has no lead to give.")
	case r.seen.Ready != to || to == "":
		return fmt.Errorf("The server %q is not ready to lead.", to)
	}
	if r.yieldTo == "" {
		r.yieldTo, r.yieldSince = to, now
	}
	return nil
}

// Force has this server take the lead whatever it knows of the others. The one before must be off: the operator says so. The
// order ends once it was not carried out for long, or once the leader is seen to go on.
func (r *Rules) Force(now time.Duration) error {
	switch {
	case r.seen == nil:
		return errors.New("The cluster's document was not read yet: nothing can be put in its place.")
	case r.seen.Leader == r.name && !r.apart:
		return errors.New("This server is the leader already.")
	case !r.seen.holdsData(r.name):
		return errors.New("This server only votes: it cannot lead.")
	}
	r.forced, r.forcedAt = true, now
	return nil
}

// Ordered says whether an order to lead still stands.
func (r *Rules) Ordered() bool { return r.forced }

// Apart says that the vote goes on with this server alone, and that the others do not count as lost yet: they may vote without
// it, and one of them may lead by that. It then leads by order only, under a term that they cannot reach by themselves.
func (r *Rules) Apart(is bool) { r.apart = is }

// Overtaken takes in that another server knows of a later term than the vote gives here. A lead of before is over, whatever is
// voted here; a document of that term, or of a later one, gives it again.
func (r *Rules) Overtaken(term int64) {
	r.later = max(r.later, term)
	if r.seen != nil && r.seen.Term < r.later {
		r.leads, r.yieldTo = false, ""
	}
}

// Edit changes the document, but for what the lead rests on, with the leader's next write.
func (r *Rules) Edit(now time.Duration, change func(*Document) error) error {
	if !r.Leading(now) {
		return errors.New("The leader alone changes the cluster.")
	}
	if _, err := r.edited(r.withEdits(r.seen.copied()), change); err != nil {
		return err
	}
	r.edits = append(r.edits, change)
	return nil
}

// Changing says whether a change that Edit took is not known to be written yet.
func (r *Rules) Changing() bool { return len(r.edits) > 0 }

// edited is a document with a change made, or the same one, and why, when it cannot be.
func (r *Rules) edited(d Document, change func(*Document) error) (Document, error) {
	changed, next := d.copied(), d
	if err := change(&changed); err != nil {
		return d, err
	}
	next.Hold, next.Members, next.Behind = changed.Hold, changed.Members, changed.Behind
	if !next.holdsData(next.Ready) {
		next.Ready = "" // it was removed
	}
	if err := next.Check(); err != nil {
		return d, err
	}
	return next, nil
}

// withEdits is a document with every change that is not written yet. One that no longer holds changes nothing: a document that
// cannot be one would never be written, nor the lead renewed.
func (r *Rules) withEdits(d Document) Document {
	for _, one := range r.edits {
		d, _ = r.edited(d, one)
	}
	return d
}

// Refusal says why this server does not take the lead by itself, "" when it does.
func (r *Rules) Refusal(s Sight) string {
	why := r.Unfit(s)
	switch {
	case r.forced:
		return "This server is told to lead, and waits for its database to take nothing more from the one before."
	case why != "":
	case s.Now-r.seenAt < r.t.Wait:
		return "The leader was heard of a moment ago."
	case s.Now < r.bound:
		return "This server promised the leader to wait."
	}
	return why
}

// Unfit says why this server would not take the lead by itself were the leader to end now, "" when it would.
func (r *Rules) Unfit(s Sight) string {
	switch d := r.seen; {
	case d == nil:
		return "The cluster's document was not read yet."
	case d.Term < r.later:
		return "Another server knows of a later lead than the vote gives here."
	case r.apart:
		return "This server votes alone since it was told to lead: it leads by order only."
	case d.Leader == r.name:
		return "This server is the leader."
	case d.Ready != r.name:
		return "This server's copy is not known to hold every confirmed write."
	case d.Hold:
		return "Automatic takeover is switched off."
	case s.Primary:
		return "This server's database is no copy of the leader's."
	case !s.Online:
		return "This server does not reach the internet."
	case taken(d.History, s.Wall) >= takesADay:
		return fmt.Sprintf("The lead was taken %d times in a day: a person has to look.", takesADay)
	}
	return ""
}

func taken(history []Change, now time.Time) (times int) {
	for _, one := range history {
		if one.How == Took && now.Sub(one.At) < 24*time.Hour {
			times++
		}
	}
	return times
}

// Next says what to do now.
func (r *Rules) Next(s Sight) (o Orders) {
	now := s.Now
	if r.leads && now >= r.until {
		r.leads = false // from here on it takes an accepted write to lead again
	}
	if r.forced && r.op == nil && now-r.forcedAt >= r.t.Order {
		r.forced = false // carried out much later, it would take the lead from a server that came back
	}
	if now >= r.nextLook {
		o.Read, r.nextLook = true, now+r.t.Look
		if r.leads {
			r.nextLook = now + r.t.LookLead
		}
	}
	if r.seen != nil {
		if r.op != nil && now-r.op.sent > r.t.Again {
			// The same write once more: at most one of the two can be accepted, for the serial that both expect.
			r.op.sent, o.Read = now, true
			again := r.op.Write
			o.Write = &again
		}
		if r.seen.Leader == r.name {
			r.lead(s, &o)
		} else {
			r.stand(s, &o)
		}
	}
	o.KeepWaits, o.WaitFor = !r.waitsKnown, r.waits
	return o
}

func (r *Rules) lead(s Sight, o *Orders) {
	now := s.Now
	if !s.Silent {
		r.isSilent = false
	} else if !r.isSilent {
		r.isSilent, r.silent = true, now
	}
	// A database that does not answer confirms nothing that the ready server lacks: that one stays ready, and is let take over.
	letsGo := r.isSilent && now-r.silent >= r.t.Silent && r.seen.Ready != "" && !r.seen.Hold && r.yieldTo == ""
	if s.Silent || s.Follower != "" && s.Follower == r.seen.Ready {
		r.isBehind = false
	} else if !r.isBehind {
		r.isBehind, r.behind = true, now
	}
	keeps := r.op == nil || r.op.Document.Leader == r.name // no write under way gives the lead
	if r.yieldTo != "" && keeps && (r.seen.Ready != r.yieldTo || now-r.yieldSince > r.t.Yield) {
		r.yieldTo = "" // it could not be given: this server goes on
	}
	yields := r.yieldTo != ""

	// What the confirmed writes wait for. It is let go only once no server may take over, by an accepted write.
	switch may := r.mayTake(); {
	case may != "":
		r.waits, r.waitsKnown = may, true
	case r.leads && r.op == nil:
		r.waits, r.waitsKnown = "", true
		if s.Follower != "" && r.seen.holdsData(s.Follower) {
			r.waits = s.Follower
		}
	}

	if r.op == nil && !letsGo && !r.awaits(s) {
		next := r.next()
		switch {
		case r.forced: // the last that led, whose others are gone: it leads again, alone
			next.Term, next.Ready = r.byOrder(s.Wall), ""
			r.write(now, change(next, s.Wall, "", Forced), true, 0, o)
		case yields && s.Released:
			next.Ready, next.Leader, next.Term = "", r.yieldTo, next.Term+1
			r.write(now, change(next, s.Wall, r.name, Given), false, 0, o)
		case !yields && r.leads && next.Ready == "" && r.waits != "" && s.Waits == r.waits && s.Follower == r.waits:
			next.Ready = r.waits
			r.write(now, next, false, 0, o)
		case !yields && next.Ready != "" && r.isBehind && now-r.behind >= r.t.Strike:
			next.Ready = ""
			r.write(now, next, false, 0, o)
		case len(r.edits) > 0 || now-r.tried >= r.t.Renew:
			r.write(now, r.withEdits(next), false, len(r.edits), o)
		}
	}

	if r.leads {
		if may := r.mayTake(); may == "" || r.holds() {
			// Nobody can take over by itself. While that is switched off, a ready server is waited for all the same: the operator
			// may have it lead, and counts on its copy.
			r.until = now + r.t.Lead
		} else if now-r.accepted >= r.t.Renew && now >= r.nextAsk && !letsGo {
			r.nextAsk = now + r.t.Ask
			o.Ask = &Ask{To: may, Term: r.seen.Term, At: now}
		}
	}
	o.Leads, o.Until = r.leads && s.Primary && !yields, r.until
	o.Promote = r.leads && !s.Primary
	o.Release = yields
}

// awaits says that the lead is not to be taken up again yet. An order to lead is carried out once the database answers; and where
// this server votes alone, the lead of before the order is not for its own vote to give again: another may have taken it since.
func (r *Rules) awaits(s Sight) bool { return r.forced && s.Silent || r.AwaitsOrder() }

// AwaitsOrder says that this server votes alone and has not led since it was told to: that could not be done in time, or its agent
// ended before. It takes another such order for it to lead.
func (r *Rules) AwaitsOrder() bool {
	if r.seen == nil || !r.apart || r.forced || r.leads {
		return false
	}
	last := len(r.seen.History) - 1
	return r.seen.Leader != r.name || last < 0 || r.seen.History[last].How != Forced
}

// holds says that automatic takeover is switched off, and that no write under way switches it on.
func (r *Rules) holds() bool { return r.seen.Hold && (r.op == nil || r.op.Document.Hold) }

// byOrder is the term of a lead taken by order. Where the vote went on with this server alone, it is one that the others cannot
// reach by themselves: the time of day, in seconds. Of two servers that were each told to lead so, the last one told goes on.
func (r *Rules) byOrder(wall time.Time) int64 {
	term := r.seen.Term + 1
	if r.apart {
		term = max(term, wall.Unix())
	}
	return term
}

func (r *Rules) stand(s Sight, o *Orders) {
	if r.op == nil {
		r.cutting = r.forced || r.Refusal(s) == ""
		if r.cutting && (s.Cut || s.Primary) {
			next, how := r.next(), Took
			from := next.Leader
			next.Term, next.Leader, next.Ready = next.Term+1, r.name, ""
			if r.forced {
				next.Term, how = r.byOrder(s.Wall), Forced
			}
			r.write(s.Now, change(next, s.Wall, from, how), true, 0, o)
		}
	}
	o.Cut = r.cutting
	if !r.cutting {
		o.Follow = r.seen.Leader
	}
}

func change(d Document, at time.Time, from string, how How) Document {
	d.History = append(d.History, Change{At: at.UTC(), Term: d.Term, From: from, To: d.Leader, How: how})
	if extra := len(d.History) - changesKept; extra > 0 {
		d.History = slices.Clone(d.History[extra:])
	}
	return d
}

// next is the document that would follow the one that stands.
func (r *Rules) next() Document {
	d := r.seen.copied()
	d.Serial, d.Writer, d.Write = d.Serial+1, r.name, r.id()
	return d
}

func (r *Rules) write(now time.Duration, d Document, take bool, edits int, o *Orders) {
	r.op = &underWay{Write: Write{Expected: r.seen.Serial, Document: d}, began: now, sent: now, take: take, edits: edits}
	r.tried = now
	out := r.op.Write
	o.Write = &out
}
