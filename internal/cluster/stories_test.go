package cluster

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Made-up lives of a cluster, second by second: links that break, messages late or lost, servers that crash, or that their
// host freezes. In each, no two servers lead at once, and no confirmed row is lost.

// world is what may be changed of it, to see that the stories do find a fault.
type world struct {
	servers    int
	timing     Timing
	clocksStop bool // a frozen server's clock stops with it, so that it wakes up believing that no time went by
	loosens    bool // broken: the leader waits no more for a copy as soon as it is behind, before it is written
	unproven   bool // broken: a purchase leaves though its row is not confirmed
	crashes    bool // nothing happens but the leader's end, to see how long the others take
	moves      bool // the operator moves the lead now and then
	holds      bool // and switches automatic takeover off, or on again
}

type machine struct {
	name    string
	rules   *Rules
	clock   time.Duration
	frozen  int
	stopped bool // its clock is, while it is frozen
	dead    int

	orders  Orders
	primary bool
	cut     bool
	follows string
	waits   string // what its database's writes wait for
	rows    map[int]bool
}

type letter struct {
	at       int
	from, to string
	what     any
}

type (
	read     struct{}
	answered struct{ Document }
	asking   struct{ Ask }
	promised struct{ Ask }
)

const vote = "the vote"

type told struct {
	faults            map[string]int
	takes, gives      int
	held              int // seconds with automatic takeover switched off
	seconds, twoLeads int
	led               int
	after             int // seconds from the leader's end to the next lead
}

func live(seed uint64, w world, seconds int) told {
	rnd := rand.New(rand.NewPCG(seed, 7))
	is := told{faults: map[string]int{}, after: -1}
	ids := 0
	id := func() string { ids++; return strconv.Itoa(ids) }
	var all []*machine
	stands := Document{Cluster: "c", Serial: 1, Term: 1, Leader: "a", Write: "0"}
	for i := range w.servers {
		name := string(rune('a' + i))
		stands.Members = append(stands.Members, Member{Name: name, Address: name, Key: fmt.Sprintf("%064d", i)})
		clock := time.Duration(rnd.IntN(1000)) * time.Second
		all = append(all, &machine{name: name, clock: clock, rules: New(name, clock, w.timing, id), primary: i == 0, follows: "a", rows: map[int]bool{}})
	}
	by := func(name string) *machine {
		return all[slices.IndexFunc(all, func(m *machine) bool { return m.name == name })]
	}
	cut := map[string]bool{}
	pair := func(a, b string) string { return min(a, b) + "|" + max(a, b) }
	up := func(a, b string) bool { return !cut[pair(a, b)] }
	awake := func(m *machine) bool { return m.dead == 0 && m.frozen == 0 }
	copies := func(from, to *machine) bool {
		return to != from && awake(from) && awake(to) && up(from.name, to.name) && from.primary && !to.primary && !to.cut && to.follows == from.name
	}
	leads := func(m *machine) bool {
		return awake(m) && m.orders.Leads && m.clock < m.orders.Until && m.primary
	}
	slow := !w.crashes && rnd.Float64() < 0.3
	delay := func() int {
		switch {
		case w.crashes:
			return rnd.IntN(5) / 4
		case slow:
			return []int{0, 1, 2, 3, 5, 8, 12}[rnd.IntN(7)]
		}
		return []int{0, 0, 0, 1, 1, 2, 3}[rnd.IntN(7)]
	}
	var post []letter
	now, rows := 0, 0
	send := func(from, to string, what any) { post = append(post, letter{now + delay(), from, to, what}) }
	confirmed := map[int]bool{}
	crash := 60 + rnd.IntN(30)
	began := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	for now = range seconds {
		if w.crashes && now == crash {
			by(stands.Leader).dead = 1 << 30
		}
		if !w.crashes {
			for i, m := range all {
				for _, other := range append([]string{vote}, func() (names []string) {
					for _, o := range all[i+1:] {
						names = append(names, o.name)
					}
					return
				}()...) {
					if key := pair(m.name, other); cut[key] {
						cut[key] = rnd.Float64() >= 0.05
					} else {
						cut[key] = rnd.Float64() < 0.012
					}
				}
			}
		}
		for _, m := range all {
			if m.dead > 0 {
				m.clock += time.Second
				if m.dead--; m.dead == 0 { // it remembers nothing but its data
					m.rules, m.orders, m.cut = New(m.name, m.clock, w.timing, id), Orders{}, false
				}
				continue
			}
			if m.frozen > 0 {
				if m.frozen--; !m.stopped {
					m.clock += time.Second
				}
				continue
			}
			m.clock += time.Second
			if !w.crashes {
				if at := rnd.Float64(); at < 0.004 {
					m.frozen, m.stopped = 2+rnd.IntN(58), w.clocksStop && rnd.Float64() < 0.7
				} else if at < 0.006 {
					m.dead = 5 + rnd.IntN(75)
				}
			}
		}

		waiting := post
		post = nil
		for _, one := range waiting {
			switch {
			case one.at > now:
				post = append(post, one)
				continue
			case !up(one.from, one.to):
				if rnd.Float64() < 0.5 { // held by the network, or lost
					one.at = now + 1 + rnd.IntN(10)
					post = append(post, one)
				}
				continue
			}
			if one.to == vote {
				if put, ok := one.what.(Write); ok && put.Expected == stands.Serial {
					was := stands.Leader
					stands = put.Document.copied()
					if err := stands.Check(); err != nil {
						panic(err)
					}
					if stands.Leader != was {
						if stands.Writer == stands.Leader {
							for row := range confirmed {
								if !by(stands.Leader).rows[row] {
									is.faults["a confirmed row is lost"]++
									break
								}
							}
							is.takes++
						} else {
							is.gives++
						}
					}
				}
				send(vote, one.from, answered{stands.copied()})
				continue
			}
			m := by(one.to)
			if m.dead > 0 {
				continue
			}
			if m.frozen > 0 {
				one.at = now + 1
				post = append(post, one)
				continue
			}
			switch what := one.what.(type) {
			case answered:
				m.rules.Saw(m.clock, what.Document)
			case asking:
				if m.rules.Asked(m.clock, one.from, what.Term) {
					send(m.name, one.from, promised(what))
				}
			case promised:
				m.rules.Promised(m.clock, one.from, what.Term, what.At)
			}
		}

		for _, m := range all {
			if !awake(m) {
				continue
			}
			s := Sight{Now: m.clock, Wall: began.AddDate(0, 0, 2*now), Online: true, Primary: m.primary, Cut: m.cut, Waits: m.waits}
			for _, other := range all {
				if copies(m, other) && (s.Follower == "" || m.rules.Seen() != nil && other.name == m.rules.Seen().Ready) {
					s.Follower = other.name
				}
			}
			if d := m.rules.Seen(); m.orders.Release && d != nil && d.Ready != "" && copies(m, by(d.Ready)) {
				s.Released = maps.Equal(m.rows, by(d.Ready).rows)
			}
			if w.moves && d(m) != "" && rnd.Float64() < 0.01 {
				_ = m.rules.Yield(m.clock, d(m))
			}
			if w.holds && rnd.Float64() < 0.02 {
				_ = m.rules.Edit(m.clock, func(d *Document) error { d.Hold = !d.Hold; return nil })
			}
			o := m.rules.Next(s)
			m.orders = o
			if o.Read {
				send(m.name, vote, read{})
			}
			if o.Write != nil {
				send(m.name, vote, *o.Write)
			}
			if o.Ask != nil {
				send(m.name, o.Ask.To, asking{*o.Ask})
			}
			if !o.KeepWaits {
				m.waits = o.WaitFor
			}
			if w.loosens && m.primary && s.Follower == "" {
				m.waits = ""
			}
			m.cut = o.Cut
			if o.Promote && !m.cut {
				m.primary = true
			}
			if o.Follow != "" {
				m.follows = o.Follow
				if leader := by(o.Follow); m.primary && leader != m && leader.primary && leads(leader) && up(m.name, leader.name) {
					m.primary, m.waits, m.rows = false, "", maps.Clone(leader.rows) // it is copied again
				}
			}
			for _, other := range all { // a copy that is reached catches up
				if copies(m, other) {
					other.rows = maps.Clone(m.rows)
				}
			}
			// A purchase: its row, the row confirmed, a last look at the lead, the order.
			if leads(m) && rnd.Float64() < 0.25 {
				rows++
				m.rows[rows] = true
				sure := m.waits == ""
				for _, other := range all {
					if copies(m, other) {
						other.rows[rows] = true
						sure = sure || other.name == m.waits
					}
				}
				if sure {
					confirmed[rows] = true
				}
				if sure || w.unproven {
					for _, other := range all {
						if other != m && leads(other) && stands.Leader == other.name {
							is.faults["a purchase while another leads"]++
						}
					}
				}
			}
		}
		is.seconds++
		if stands.Hold {
			is.held++
		}
		leading := 0
		for _, m := range all {
			if leads(m) {
				leading++
			}
		}
		if leading > 1 {
			is.twoLeads++
		}
		if leading > 0 {
			is.led++
		}
		if w.crashes && now > crash && leading > 0 {
			is.after = now - crash
			return is
		}
	}
	return is
}

func d(m *machine) string {
	if seen := m.rules.Seen(); seen != nil {
		return seen.Ready
	}
	return ""
}

func many(w world, stories, seconds int) (all told, after []int) {
	all.faults = map[string]int{}
	for seed := range stories {
		one := live(uint64(seed), w, seconds)
		for what, times := range one.faults {
			all.faults[what] += times
		}
		all.takes, all.gives, all.seconds, all.held = all.takes+one.takes, all.gives+one.gives, all.seconds+one.seconds, all.held+one.held
		all.twoLeads, all.led = all.twoLeads+one.twoLeads, all.led+one.led
		after = append(after, one.after)
	}
	slices.Sort(after)
	return all, after
}

func stories(t *testing.T) int {
	if testing.Short() {
		return 200
	}
	return 1500
}

func TestNoTwoServersLeadAndNoConfirmedRowIsLost(t *testing.T) {
	for _, servers := range []int{2, 3} {
		got, _ := many(world{servers: servers, timing: Usual, moves: true}, stories(t), 500)
		t.Logf("%d servers: %d h, %d takeovers, %d moves, led %d %% of these very broken hours", servers, got.seconds/3600, got.takes, got.gives, 100*got.led/got.seconds)
		if got.twoLeads > 0 || len(got.faults) > 0 {
			t.Errorf("%d servers: two leads for %d s, %v", servers, got.twoLeads, got.faults)
		}
		if got.takes < stories(t)/2 || got.gives < stories(t)/20 || got.led < got.seconds/2 {
			t.Errorf("%d servers: too little happened for this to say anything: %+v", servers, got)
		}
	}
}

// While automatic takeover is switched off, the leader goes on without the vote: not one second longer than that is known.
func TestNoTwoServersLeadWhileAutomaticTakeoverIsSwitchedOffAndOn(t *testing.T) {
	for _, servers := range []int{2, 3} {
		got, _ := many(world{servers: servers, timing: Usual, moves: true, holds: true}, stories(t), 500)
		t.Logf("%d servers: %d h, held for %d %%, %d takeovers, %d moves, led %d %%", servers, got.seconds/3600, 100*got.held/got.seconds, got.takes, got.gives, 100*got.led/got.seconds)
		if got.twoLeads > 0 || len(got.faults) > 0 {
			t.Errorf("%d servers: two leads for %d s, %v", servers, got.twoLeads, got.faults)
		}
		if got.held < got.seconds/5 || got.held > 4*got.seconds/5 || got.takes < stories(t)/10 {
			t.Errorf("%d servers: too little happened for this to say anything: %+v", servers, got)
		}
	}
}

// A server that its host froze with its clock wakes up believing that it leads. Nothing in it can know better: what holds it
// back is the row that nobody confirms.
func TestAServerThatWakesUpBuysNothingWhileAnotherLeads(t *testing.T) {
	w := world{servers: 2, timing: Usual, clocksStop: true}
	got, _ := many(w, stories(t), 500)
	if len(got.faults) > 0 {
		t.Errorf("%v", got.faults)
	}
	if got.twoLeads == 0 {
		t.Error("no server woke up so: this says nothing")
	}
	w.unproven = true
	if got, _ = many(w, stories(t), 500); got.faults["a purchase while another leads"] == 0 {
		t.Error("without the confirmed row, no purchase was seen that should not be")
	}
}

func TestTheOthersTakeOverSoonAfterTheLeaderEnds(t *testing.T) {
	_, after := many(world{servers: 2, timing: Usual, crashes: true}, stories(t), 160)
	middle, last := after[len(after)/2], after[len(after)-1]
	t.Logf("median %d s, at most %d s", middle, last)
	// The 18 s of the wait, then a whole second here for each step: the copy cut, the write, its answer, the database, the lead.
	if after[0] < 0 || last > 25 || middle > 23 {
		t.Errorf("from %d s to %d s, median %d s", after[0], last, middle)
	}
}

// The same stories with a rule broken find it: they would see it broken by a change.
func TestTheStoriesFindARuleThatIsBroken(t *testing.T) {
	hasty := Usual
	hasty.Wait = 6 * time.Second
	if got, _ := many(world{servers: 2, timing: hasty}, stories(t), 500); got.twoLeads == 0 {
		t.Error("a standby that waits for less than the lead lasts was not seen to lead beside the leader")
	}
	if got, _ := many(world{servers: 2, timing: Usual, loosens: true}, stories(t), 500); got.faults["a confirmed row is lost"] == 0 {
		t.Error("a leader that waits no more before it is written was not seen to lose a row")
	}
}
