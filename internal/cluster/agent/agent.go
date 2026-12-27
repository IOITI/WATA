package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/mirror"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// Database is what this server does with WATA's data (replica.Keeper). Look and Carry wait for nothing.
type Database interface {
	Look() replica.Copies
	Carry(o cluster.Orders, others []string)
	Run(ctx context.Context) error
	Lets(ctx context.Context, c net.Conn, from string) error
	Received(ctx context.Context) (string, error)
}

// Options are what an agent runs with. Those of the tests have other times, folders and places.
type Options struct {
	Folder   string // its settings, its key, what was voted
	Base     string // WATA's folder, whose files the others hold too
	Lease    string // where the programs read whether they may act
	Config   string // config.json, whose digest they are told
	Release  string // this server's
	Log      *slog.Logger
	Timing   cluster.Timing
	Database func(replica.Others) Database // none for a server that only votes
	Outside  func(ctx context.Context) Outside
	Host     Host
	Console  string     // the folder of the sockets it has in common with WATA's console, "" for none
	Begins   *begins    // brings this server to its place in the cluster
	Store    vote.Store // instead of the one the settings name
}

// Outside is what a server reaches beside the others.
type Outside struct{ Internet, Saxo bool }

const (
	stepEvery   = 200 * time.Millisecond
	voteWithin  = 10 * time.Second // where the lead does not wait for it (patience)
	askWithin   = 5 * time.Second
	lookedEvery = 5 * time.Second // at the internet and at the other servers
	lookedAgain = time.Second     // at Saxo, after a look that failed
	keepsAgain  = 5 * time.Second // the database, after its keeper could not begin
	// A leader that did not reach Saxo for long (cluster.Timing), nor in so many looks one after the other, gives the lead to a
	// ready server that does, and not again before long.
	missesOfIt = 4
	givesAgain = 10 * time.Minute
)

// errAgain is an agent that has to begin again, with settings that it changed.
var errAgain = errors.New("again")

// Agent is one server's.
type Agent struct {
	again  atomic.Bool
	ends   context.CancelFunc
	during context.Context //nolint:containedctx // what is begun for the console outlives its request
	Options
	settings Settings
	key      link.Key
	port     *link.Port
	store    vote.Store
	quorum   *vote.Quorum // nil with a bucket
	door     door

	// The rules are the loop's alone: what others learn or want is handed to it.
	rules *cluster.Rules
	tell  chan func()

	leading   atomic.Bool
	apart     atomic.Bool // it votes alone by order, and the others are not written down as lost yet: none of them votes with it
	met       atomic.Bool // the other servers were asked once whether they know of a later lead
	online    atomic.Bool
	saxo      atomic.Bool
	missed    atomic.Int64           // the looks at Saxo that failed since the last that did not
	following atomic.Pointer[string] // the leader whose copy this server is, "" for none
	over      atomic.Pointer[string] // why this server has no part any more in what is decided, nil while it has
	later     atomic.Pointer[heard]  // which server knows of a later lead than the vote gives here, nil for none
	proving   atomic.Bool            // whether it does is being looked into
	db        Database
	mends     atomic.Bool // the leader may settle who votes
	saxoAt    time.Time   // when it was last reached
	gaveAt    time.Time
	giving    *atomic.Bool  // the lead is being given: whether the other server has the last of the files; nil while it is not
	ordered   bool          // an order to lead stood at the last step
	voters    atomic.Int64  // as the leader last counted them
	begun     chan struct{} // it begins to lead: who votes is settled at once
	settling  sync.Mutex    // held as who votes is changed
	known     atomic.Pointer[knows]

	mu      sync.Mutex
	clients map[string]*http.Client // by key
	state   State
	reached map[string]Reached
	files   map[string]Files
	tried   map[string]tried
	held    map[string]held          // by set of files
	hurried map[string]chan struct{} // the sets of files, each to be copied at once

	lately  atomic.Pointer[Own] // what this server said last of itself
	machine atomic.Pointer[Machine]

	wall      sync.Mutex
	admitting []string // whom the firewall lets in, nil while that is not known

	reading   bool
	writing   bool
	inherited lease.State // what the agent before this one left, which still holds
	leased    lease.State
	leasedAt  time.Duration
	reasons   map[string]string
}

// knows are the servers of the cluster as last read.
type knows struct {
	cluster.Edition // of the document that says so
	members         []cluster.Member
	behind          []cluster.Member // left behind, then removed: they may ask, and are told who leads
	leader          string
	ready           string
}

// heard is what a server said of a lead that the vote does not give here.
type heard struct {
	from   cluster.Member
	leader string
	term   int64
}

func (k *knows) by(is func(cluster.Member) bool) (cluster.Member, bool) {
	if i := slices.IndexFunc(k.members, is); i >= 0 {
		return k.members[i], true
	}
	return cluster.Member{}, false
}

// Run is an agent until ctx is over.
func Run(ctx context.Context, o Options) (err error) {
	a := &Agent{Options: o, tell: make(chan func(), 64), begun: make(chan struct{}, 1), clients: map[string]*http.Client{}, reached: map[string]Reached{},
		files: map[string]Files{}, tried: map[string]tried{}, reasons: map[string]string{}}
	if a.settings, err = Load(o.Folder); err != nil {
		return err
	}
	if a.key, err = link.KeyIn(o.Folder); err != nil {
		return err
	}
	a.held = heldIn(o.Folder)
	a.known.Store(a.settings.knows())
	a.apart.Store(a.settings.Forced != "")
	if why := a.settings.Over; why != "" {
		a.over.Store(&why)
		a.Log.Error(why)
	}
	ctx, end := context.WithCancel(ctx)
	defer end()
	a.ends, a.during = end, ctx
	a.hurried = map[string]chan struct{}{}
	for _, set := range mirror.Sets {
		a.hurried[set.Name] = make(chan struct{}, 1)
	}
	a.port, err = link.Open(ctx, a.settings.Listen, a.key, link.Rules{
		Known: func(key string) (string, bool) {
			has := func(m cluster.Member) bool { return m.Key == key }
			known := a.known.Load()
			if m, is := known.by(has); is {
				return m.Name, true
			}
			return "", slices.ContainsFunc(known.behind, has)
		},
		Inviting: a.door.isOpen,
	})
	if err != nil {
		return fmt.Errorf("The agent cannot listen at %s: %w", a.settings.Listen, err)
	}
	defer a.port.Close()
	context.AfterFunc(ctx, func() { _ = a.port.Close() }) // what answers at it ends with it, and is waited for below
	a.saxoAt = time.Now()
	if !a.settings.VoteOnly {
		a.db = o.Database(replica.Others{Dial: a.dialsCopy, Received: a.received})
	}
	if a.over.Load() == nil {
		if err := a.votes(); err != nil {
			return err
		}
	}
	if a.quorum != nil {
		defer a.quorum.Close()
	}
	now, err := lease.Clock()
	if err != nil {
		return err
	}
	a.rules = cluster.New(a.settings.Name, now, o.Timing, rand.Text)
	if left, err := lease.Now(o.Lease); err == nil && left.Server == a.settings.Name {
		a.inherited = left
	}

	var beside sync.WaitGroup
	defer beside.Wait()
	defer end()
	beside.Go(func() { a.serve(link.Calls, a.calls()) })
	beside.Go(func() { a.serve(link.Join, a.joins()) })
	socket, err := listens(ctx, o.Folder)
	if err != nil {
		return fmt.Errorf("The agent cannot take the operator's orders: %w", err)
	}
	orders := &http.Server{Handler: a.orders(), ReadHeaderTimeout: askWithin}
	defer orders.Close()
	beside.Go(func() { _ = orders.Serve(socket) })
	go func() { <-ctx.Done(); _ = orders.Close() }()
	if err := a.forTheConsole(ctx); err != nil {
		return fmt.Errorf("The agent cannot answer the console: %w", err)
	}
	beside.Go(func() { fault.Keep(ctx, a.Log, "Looking at the internet failed", a.looksOutside) })
	beside.Go(func() { fault.Keep(ctx, a.Log, "Looking at the other servers failed", a.looks) })
	if a.quorum != nil {
		beside.Go(func() { fault.Keep(ctx, a.Log, "Settling who votes failed", a.settles) })
	}
	if o.Host != nil {
		beside.Go(func() { fault.Keep(ctx, a.Log, "Looking after this server failed", a.minds) })
	}
	if a.db != nil {
		beside.Go(func() { a.copies(ctx) })
		for _, set := range mirror.Sets {
			beside.Go(func() { a.mirrors(ctx, set) })
		}
		beside.Go(func() { fault.Keep(ctx, a.Log, "The database's keeper failed", a.keepsTheDatabase) })
	}
	a.Log.Info(fmt.Sprintf("%s takes part in the cluster (WATA %s), at %s.", a.settings.Name, a.Release, a.settings.Address))

	step := time.NewTicker(stepEvery)
	defer step.Stop()
	for {
		select {
		case <-ctx.Done():
			if a.again.Load() {
				a.withdraw()
				return errAgain
			}
			return nil // the programs go on until the lead runs out: an agent that is only made again takes it up
		case told := <-a.tell:
			fault.Guard(a.Log, "What was learnt could not be taken in", told)
		case <-step.C:
			fault.Guard(a.Log, "A step of the agent failed", func() { a.step(ctx) })
		}
	}
}

// keepsTheDatabase has it kept for as long as the agent runs: a keeper that cannot begin is begun again.
func (a *Agent) keepsTheDatabase(ctx context.Context) {
	for said := ""; ; {
		if err := a.db.Run(ctx); err != nil && err.Error() != said {
			said = err.Error()
			a.Log.Error(said + " It is tried again.")
		}
		if pause.For(ctx, keepsAgain) != nil {
			return
		}
	}
}

func (a *Agent) serve(what link.Protocol, handler http.Handler) {
	if err := a.port.Serve(what, handler); err != nil {
		a.Log.Error(fmt.Sprintf("The agent no longer answers on %s: %s", what, err))
	}
}

// inLoop has the loop do something, unless it is over.
func (a *Agent) inLoop(ctx context.Context, do func()) error {
	done := make(chan struct{})
	select {
	case a.tell <- func() { defer close(done); do() }:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *Agent) votes() (err error) {
	switch {
	case a.Store != nil:
		a.store = a.Store
	case a.settings.VoteBy == ByBucket:
		a.store, err = vote.NewBucket(*a.settings.Place, nil)
	default:
		var voters []vote.Voter
		if a.settings.Begins {
			voters = []vote.Voter{{Name: a.settings.Name, Address: a.settings.Address}}
		}
		seat := vote.Seat{
			Name: a.settings.Name, Address: a.settings.Address, Folder: filepath.Join(a.Folder, "votes"), Votes: voting{a.port.On(link.Votes), a}, Dial: a.dialsVote,
			Pass: a.pass, Log: a.lines(),
		}
		if a.settings.Forced == Rebuilds {
			if err := vote.Alone(seat); err != nil {
				return fmt.Errorf("The vote cannot go on with this server alone: %w", err)
			}
			// What was read by way of another server may be newer than what this one wrote down itself: it begins again from that.
			a.settings.Forced, a.settings.Term, a.settings.Serial = Takes, 0, 0
			if err := a.settings.Save(a.Folder); err != nil {
				return err
			}
			a.known.Store(a.settings.knows())
		}
		a.quorum, err = vote.Sit(seat, voters...)
		a.store = a.quorum
	}
	return err
}

// voting are the connections of the servers that vote with this one.
type voting struct {
	net.Listener
	a *Agent
}

func (v voting) Accept() (net.Conn, error) {
	for {
		c, err := v.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if from, is := c.(*link.Conn); is && v.a.votesWith(from.Name) {
			return c, nil
		}
		_ = c.Close()
	}
}

// votesWith says whether another server has a part in what is voted here. One that was left behind goes on by what it knows, and
// would have this server take that for what stands.
func (a *Agent) votesWith(name string) bool {
	m, is := a.named(name)
	return is && !m.Lost && !a.apart.Load() && a.over.Load() == nil
}

// lines hands what Raft says to the agent's log.
func (a *Agent) lines() io.Writer { return slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn).Writer() }

// dialsVote opens a connection to vote to another server.
func (a *Agent) dialsVote(ctx context.Context, address string) (net.Conn, error) {
	m, is := a.at(address)
	if !is {
		return nil, fmt.Errorf("No server of the cluster is at %s.", address)
	}
	return link.Dial(ctx, a.key, m.Address, m.Key, link.Votes)
}

func (a *Agent) at(address string) (cluster.Member, bool) {
	return a.known.Load().by(func(m cluster.Member) bool { return m.Address == address })
}

func (a *Agent) named(name string) (cluster.Member, bool) {
	return a.known.Load().by(func(m cluster.Member) bool { return m.Name == name })
}

func (a *Agent) client(m cluster.Member) *http.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := m.Key + "@" + m.Address
	if a.clients[at] == nil {
		a.clients[at] = link.Client(a.key, m.Address, m.Key, link.Calls)
	}
	return a.clients[at]
}

func (a *Agent) step(ctx context.Context) {
	now, err := lease.Clock()
	if err != nil {
		a.say("clock", fmt.Sprintf("The machine's clock cannot be read: %s", err))
		return
	}
	if a.settings.VoteOnly {
		a.standsBy()
		return
	}
	copies := a.db.Look()
	sight := cluster.Sight{Now: now, Wall: time.Now(), Online: a.online.Load(), Primary: copies.Primary, Cut: copies.Cut, Follower: copies.Follower, Waits: copies.Waits,
		Silent: copies.Silent, Released: copies.Released && a.giving != nil && a.giving.Load()}
	if a.over.Load() != nil {
		a.leading.Store(false)
		a.following.Store(new(string))
		a.lease(now, cluster.Orders{})
		a.standing(sight, cluster.Orders{}, copies)
		return
	}
	if a.settings.VoteBy == ByServers && !a.met.Load() { // one of them may have been made to lead, without the vote that is known here
		a.lease(now, cluster.Orders{})
		a.standing(sight, cluster.Orders{}, copies)
		return
	}
	a.takesByOrder(now)
	a.givesForSaxo(now)
	o := a.rules.Next(sight)
	a.mends.Store(a.settings.Forced == "" && !a.rules.Changing())
	if led := a.leading.Swap(a.rules.Leading(now)); !led && a.leading.Load() {
		select {
		case a.begun <- struct{}{}:
		default:
		}
		a.hurryAll() // its files are its own from here on
	}
	if stands := a.rules.Ordered(); a.ordered != stands {
		if a.ordered = stands; !stands && !a.leading.Load() {
			a.Log.Warn("This server was told to lead, and could not in time: the order is over.")
		}
	}
	a.lease(now, o)
	switch {
	case o.Release && a.giving == nil:
		a.giving = a.handsOver(ctx, o.WaitFor)
	case !o.Release && a.giving != nil:
		if a.giving = nil; a.rules.Seen().Leader == a.settings.Name {
			a.Log.Warn("The lead could not be given in time: this server goes on.")
		}
	}
	if a.rules.Seen() != nil { // before, nothing is known of what the database should be
		a.db.Carry(o, a.dataOthers())
		if last := a.following.Swap(&o.Follow); last == nil || *last != o.Follow {
			a.hurryAll()
		}
	}
	if o.Read && !a.reading {
		a.reading = true
		a.beside(ctx, a.patience(), func(limited context.Context) func() {
			began := time.Now()
			paper, err := a.store.Read(limited)
			return func() { a.reading = false; a.voted(ctx, paper, err, time.Since(began)) }
		})
	}
	if o.Write != nil && !a.writing {
		a.writing = true
		write := *o.Write
		a.beside(ctx, a.patience(), func(limited context.Context) func() {
			began := time.Now()
			paper, err := write.Document.Sign(a.settings.Secret)
			if err == nil {
				paper, err = a.store.Replace(limited, write.Expected, paper)
			}
			return func() { a.writing = false; a.voted(ctx, paper, err, time.Since(began)) }
		})
	}
	if o.Ask != nil {
		a.ask(ctx, *o.Ask)
	}
	a.standing(sight, o, copies)
}

// takesByOrder goes on with what is left to do of an order to lead that this server took without a majority.
func (a *Agent) takesByOrder(now time.Duration) {
	last := a.settings.Forced
	a.rules.Apart(last != "")
	switch d := a.rules.Seen(); {
	case last == Takes && d != nil:
		a.settings.Forced = Marks
		if err := a.rules.Force(now); err != nil {
			a.settings.Forced = ""
			a.Log.Error("The lead is not taken: " + err.Error())
		}
	case last == Marks && a.rules.Leading(now):
		if !slices.ContainsFunc(d.Members, func(m cluster.Member) bool { return !m.Lost && m.Name != a.settings.Name }) {
			a.settings.Forced = ""
		} else if !a.rules.Changing() {
			if err := a.rules.Edit(now, a.losesTheOthers); err != nil {
				a.say("lost", err.Error())
			}
		}
	}
	if a.settings.Forced != last {
		a.keepsSettings()
	}
	a.apart.Store(a.settings.Forced != "")
	a.rules.Apart(a.settings.Forced != "")
}

func (a *Agent) keepsSettings() {
	words := ""
	if err := a.settings.Save(a.Folder); err != nil {
		words = fmt.Sprintf("The cluster's settings cannot be kept: %s", err)
	}
	a.say("settings", words)
}

// patience is how long the vote may take to answer. A write without an answer is sent again after a while, but only once the one
// before is given up: were it waited for much longer, the lead would run out before the second.
func (a *Agent) patience() time.Duration { return a.Timing.Again * 4 / 5 }

// beside does what waits for others, and hands what came of it back to the loop. The time that do is given ends with it: what
// it hands back must not go on with that.
func (a *Agent) beside(ctx context.Context, within time.Duration, do func(ctx context.Context) func()) {
	go func() {
		limited, end := context.WithTimeout(ctx, within)
		defer end()
		var then func()
		if err := fault.Try(func() error { then = do(limited); return nil }); err != nil {
			then = func() { a.reading, a.writing = false, false; a.say("vote", fault.Told(err)) }
		}
		select {
		case a.tell <- then:
		case <-ctx.Done():
		}
	}()
}

// voted takes in what the vote answered. An answer that is none leaves everything as it was: it never frees the lead.
func (a *Agent) voted(ctx context.Context, paper cluster.Paper, err error, took time.Duration) {
	now, wrong := lease.Clock()
	if wrong != nil {
		return
	}
	if errors.Is(err, vote.ErrNone) && a.settings.Begins && a.rules.Seen() == nil {
		a.begins(ctx)
		return
	}
	var d cluster.Document
	if err == nil {
		d, err = paper.Open(a.settings.Cluster, a.settings.Secret)
	}
	if last := a.settings.edition(); err == nil && last.After(d.Edition()) {
		err = fmt.Errorf("The vote gives a document of before the one known (term %d, serial %d; term %d, serial %d is known).", d.Term, d.Serial, last.Term, last.Serial)
	}
	a.state.Vote.Milliseconds, a.state.Vote.Error = took.Milliseconds(), ""
	if err != nil {
		a.state.Vote.Error = err.Error()
		a.say("vote", err.Error())
		return
	}
	a.state.Vote.At = time.Now().UTC()
	a.say("vote", "")
	a.rules.Saw(now, d)
	a.learns(*a.rules.Seen())
}

func (a *Agent) begins(ctx context.Context) {
	if a.writing {
		return
	}
	a.writing = true
	d := first(a.settings, rand.Text(), time.Now())
	a.beside(ctx, voteWithin, func(limited context.Context) func() {
		paper, err := d.Sign(a.settings.Secret)
		if err == nil {
			paper, err = a.store.Replace(limited, 0, paper)
		}
		return func() { a.writing = false; a.voted(ctx, paper, err, 0) }
	})
}

// learns keeps what the document says of the servers, and cuts off those that are no longer among them.
func (a *Agent) learns(d cluster.Document) {
	before := a.known.Load()
	if !d.Edition().After(before.Edition) {
		return
	}
	a.known.Store(&knows{Edition: d.Edition(), members: d.Members, behind: d.Behind, leader: d.Leader, ready: d.Ready})
	if said := a.later.Load(); said != nil && d.Term >= said.term {
		a.later.Store(nil)
	}
	last := a.state
	moved := last.Term != d.Term || last.Leader != d.Leader || last.Ready != d.Ready || last.Hold != d.Hold || !slices.Equal(before.members, d.Members)
	if !moved && !a.settings.Begins {
		return
	}
	if last.Term != d.Term && last.Term != 0 {
		a.Log.Info(fmt.Sprintf("%s leads (term %d).", d.Leader, d.Term))
	}
	a.settings.Members, a.settings.Behind, a.settings.Leader = d.Members, d.Behind, d.Leader
	a.settings.Serial, a.settings.Term, a.settings.Begins = d.Serial, d.Term, false
	a.keepsSettings()
	a.port.Drop(func(key string) bool {
		m, still := a.known.Load().by(func(m cluster.Member) bool { return m.Key == key })
		coming := a.door.waiting()
		return !still && (coming == nil || coming.Key != key) || m.Lost
	})
}

func (a *Agent) ask(ctx context.Context, asked cluster.Ask) {
	m, is := a.named(asked.To)
	if !is {
		return
	}
	a.beside(ctx, askWithin, func(limited context.Context) func() {
		var said promise
		err := call(limited, a.client(m), "/promise", promise{Term: asked.Term}, &said)
		return func() {
			if now, wrong := lease.Clock(); err == nil && wrong == nil && said.Given {
				a.rules.Promised(now, asked.To, asked.Term, asked.At)
			}
		}
	})
}

type promise struct {
	Term  int64 `json:"term"`
	Given bool  `json:"given,omitempty"`
}

// lease says to the programs whether they may act, whenever that changes.
func (a *Agent) lease(now time.Duration, o cluster.Orders) {
	s := lease.State{Server: a.settings.Name, Leads: o.Leads, Config: lease.Digest(a.Config)}
	if boot, err := lease.Boot(); err == nil {
		s.Boot = boot
	}
	if d := a.rules.Seen(); d != nil {
		s.Leader, s.Term = d.Leader, d.Term
	}
	if o.Leads {
		s.Until = o.Until
	}
	if a.takesUp(now, o) {
		return
	}
	last := a.leased
	near := s.Until - last.Until
	last.Until = s.Until
	if last == s && near >= 0 && near < a.Timing.Lead/15 && a.leasedAt != 0 && now-a.leasedAt < 5*time.Second {
		return
	}
	if err := lease.Write(a.Lease, s); err != nil {
		a.say("lease", fmt.Sprintf("The programs of this server cannot be told whether it leads: %s", err))
		return
	}
	a.say("lease", "")
	a.leased, a.leasedAt = s, now
}

// takesUp says whether the lead that the agent before this one wrote down is left as it is: it was given until then, and this one
// has not renewed it yet. Written over, each update of the agent would stop everything that trades.
func (a *Agent) takesUp(now time.Duration, o cluster.Orders) bool {
	if !a.inherited.Leads {
		return false
	}
	d := a.rules.Seen()
	same := d == nil || d.Leader == a.settings.Name && d.Term == a.inherited.Term
	if o.Leads || o.Release || !same || now >= a.inherited.Until || a.over.Load() != nil {
		a.inherited = lease.State{}
		return false
	}
	return true
}

// withdraw ends this server's lead at once: its agent begins again as another.
func (a *Agent) withdraw() {
	s := a.leased
	s.Leads, s.Until = false, 0
	if s.Server != "" {
		_ = lease.Write(a.Lease, s)
	}
}

// say logs a trouble once, and that it is over.
func (a *Agent) say(about, words string) {
	switch before := a.reasons[about]; {
	case before == words:
	case words == "":
		a.Log.Info("Over: " + before)
	default:
		a.Log.Warn(words)
	}
	a.reasons[about] = words
}

// change has the leader write something new in the document, and waits until it stands.
func (a *Agent) change(ctx context.Context, how func(*cluster.Document) error) error {
	var wrong error
	var from int64
	if err := a.inLoop(ctx, func() {
		now, err := lease.Clock()
		if err == nil {
			err = a.rules.Edit(now, how)
		}
		if wrong = err; err == nil {
			from = a.rules.Seen().Serial
		}
	}); err != nil {
		return err
	} else if wrong != nil {
		return wrong
	}
	late := unsure{errors.New("The change was not written in time: it may still be.")}
	for {
		if pause.For(ctx, 50*time.Millisecond) != nil {
			return late
		}
		written, lost := false, false
		if err := a.inLoop(ctx, func() {
			lost = a.rules.Seen().Leader != a.settings.Name
			written = a.rules.Seen().Serial > from && !a.rules.Changing()
		}); err != nil {
			return late
		}
		if lost {
			return unsure{errors.New("This server lost the lead before the change was known to be written.")}
		}
		if written {
			return nil
		}
	}
}
