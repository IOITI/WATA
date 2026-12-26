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
	voteWithin  = 10 * time.Second
	askWithin   = 5 * time.Second
	lookedEvery = 5 * time.Second // at the internet and at the other servers
	lookedAgain = time.Second     // at Saxo, after a look that failed
	// A leader that did not reach Saxo for so long, nor in so many looks one after the other, gives the lead to a ready server
	// that does, and not again before long.
	withoutSaxo = 20 * time.Second
	missesOfIt  = 4
	givesAgain  = 10 * time.Minute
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
	online    atomic.Bool
	saxo      atomic.Bool
	missed    atomic.Int64           // the looks at Saxo that failed since the last that did not
	following atomic.Pointer[string] // the leader whose copy this server is, "" for none
	over      atomic.Pointer[string] // why this server has no part any more in what is decided, nil while it has
	db        Database
	mends     atomic.Bool // the leader may settle who votes
	saxoAt    time.Time   // when it was last reached
	gaveAt    time.Time
	giving    bool         // it is giving the lead
	voters    atomic.Int64 // as the leader last counted them
	known     atomic.Pointer[knows]

	mu      sync.Mutex
	clients map[string]*http.Client // by key
	state   State
	reached map[string]Reached
	files   map[string]Files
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
	members []cluster.Member
	serial  int64
	leader  string
	ready   string
	term    int64
}

func (k *knows) by(is func(cluster.Member) bool) (cluster.Member, bool) {
	if i := slices.IndexFunc(k.members, is); i >= 0 {
		return k.members[i], true
	}
	return cluster.Member{}, false
}

// Run is an agent until ctx is over.
func Run(ctx context.Context, o Options) (err error) {
	a := &Agent{Options: o, tell: make(chan func(), 64), clients: map[string]*http.Client{}, reached: map[string]Reached{}, files: map[string]Files{}, reasons: map[string]string{}}
	if a.settings, err = Load(o.Folder); err != nil {
		return err
	}
	if a.key, err = link.KeyIn(o.Folder); err != nil {
		return err
	}
	a.known.Store(&knows{members: a.settings.Members, serial: a.settings.Serial})
	ctx, end := context.WithCancel(ctx)
	defer end()
	a.ends, a.during = end, ctx
	a.hurried = map[string]chan struct{}{}
	for _, set := range mirror.Sets {
		a.hurried[set.Name] = make(chan struct{}, 1)
	}
	a.port, err = link.Open(ctx, a.settings.Listen, a.key, link.Rules{
		Known: func(key string) (string, bool) {
			m, is := a.known.Load().by(func(m cluster.Member) bool { return m.Key == key })
			return m.Name, is
		},
		Inviting: a.door.isOpen,
	})
	if err != nil {
		return fmt.Errorf("The agent cannot listen at %s: %w", a.settings.Listen, err)
	}
	defer a.port.Close()
	a.saxoAt = time.Now()
	if !a.settings.VoteOnly {
		a.db = o.Database(replica.Others{Dial: a.dialsCopy, Received: a.received})
	}
	if err := a.votes(); err != nil {
		return err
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
	if o.Host != nil {
		beside.Go(func() { fault.Keep(ctx, a.Log, "Looking after this server failed", a.minds) })
	}
	if a.db != nil {
		beside.Go(func() { a.copies(ctx) })
		for _, set := range mirror.Sets {
			beside.Go(func() { a.mirrors(ctx, set) })
		}
		beside.Go(func() {
			fault.Keep(ctx, a.Log, "The database's keeper failed", func(ctx context.Context) {
				if err := a.db.Run(ctx); err != nil {
					a.Log.Error(err.Error())
				}
			})
		})
	}
	go func() { <-ctx.Done(); _ = a.port.Close() }()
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
			Name: a.settings.Name, Address: a.settings.Address, Folder: filepath.Join(a.Folder, "votes"), Votes: a.port.On(link.Votes), Dial: a.dialsVote,
			Pass: a.pass, Log: a.lines(),
		}
		if a.settings.Forced == Rebuilds {
			if err := vote.Alone(seat); err != nil {
				return fmt.Errorf("The vote cannot go on with this server alone: %w", err)
			}
			a.settings.Forced = Takes
			if err := a.settings.Save(a.Folder); err != nil {
				return err
			}
		}
		a.quorum, err = vote.Sit(seat, voters...)
		a.store = a.quorum
	}
	return err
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
		a.standsBy(ctx)
		return
	}
	copies := a.db.Look()
	sight := cluster.Sight{Now: now, Wall: time.Now(), Online: a.online.Load(), Primary: copies.Primary, Cut: copies.Cut, Follower: copies.Follower, Waits: copies.Waits,
		Silent: copies.Silent, Released: copies.Released}
	if why := a.over.Load(); why != nil {
		a.leading.Store(false)
		a.lease(now, cluster.Orders{})
		a.standing(sight, cluster.Orders{}, copies)
		a.state.Refusal = *why
		return
	}
	if a.settings.Forced == Takes && a.rules.Seen() != nil {
		a.settings.Forced = Marks
		if err := a.rules.Force(); err != nil {
			a.settings.Forced = ""
			a.Log.Error("The lead is not taken: " + err.Error())
		}
		if err := a.settings.Save(a.Folder); err != nil {
			a.say("settings", fmt.Sprintf("The cluster's settings cannot be kept: %s", err))
		}
	}
	if a.settings.Forced == Marks && a.rules.Leading(now) {
		if err := a.rules.Edit(now, a.losesTheOthers); err != nil {
			a.say("lost", err.Error())
		} else {
			a.settings.Forced = "" // kept with the document, once it is written
		}
	}
	a.givesForSaxo(now)
	o := a.rules.Next(sight)
	a.leading.Store(a.rules.Leading(now))
	a.mends.Store(a.settings.Forced == "" && !a.rules.Changing())
	a.lease(now, o)
	if a.giving && !o.Release && a.rules.Seen().Leader == a.settings.Name {
		a.Log.Warn("The lead could not be given in time: this server goes on.")
	}
	a.giving = o.Release
	if a.rules.Seen() != nil { // before, nothing is known of what the database should be
		a.db.Carry(o, a.dataOthers())
		a.following.Store(&o.Follow)
	}
	if o.Read && !a.reading {
		a.reading = true
		a.beside(ctx, func(limited context.Context) func() {
			began := time.Now()
			paper, err := a.store.Read(limited)
			return func() { a.reading = false; a.voted(ctx, paper, err, time.Since(began)) }
		})
	}
	if o.Write != nil && !a.writing {
		a.writing = true
		write := *o.Write
		a.beside(ctx, func(limited context.Context) func() {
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

// beside does what waits for others, and hands what came of it back to the loop. The time that do is given ends with it: what
// it hands back must not go on with that.
func (a *Agent) beside(ctx context.Context, do func(ctx context.Context) func()) {
	go func() {
		limited, end := context.WithTimeout(ctx, voteWithin)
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
	if err == nil && d.Serial < a.settings.Serial {
		err = fmt.Errorf("The vote gives a document of before the one known (%d, %d is known).", d.Serial, a.settings.Serial)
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
	a.beside(ctx, func(limited context.Context) func() {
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
	if d.Serial <= before.serial {
		return
	}
	a.known.Store(&knows{members: d.Members, serial: d.Serial, leader: d.Leader, ready: d.Ready, term: d.Term})
	last := a.state
	moved := last.Term != d.Term || last.Leader != d.Leader || last.Ready != d.Ready || last.Hold != d.Hold || !slices.Equal(before.members, d.Members)
	if !moved && !a.settings.Begins {
		return
	}
	if last.Term != d.Term && last.Term != 0 {
		a.Log.Info(fmt.Sprintf("%s leads (term %d).", d.Leader, d.Term))
	}
	a.settings.Members, a.settings.Serial, a.settings.Begins = d.Members, d.Serial, false
	if err := a.settings.Save(a.Folder); err != nil {
		a.say("settings", fmt.Sprintf("The cluster's settings cannot be kept: %s", err))
	}
	a.port.Drop(func(key string) bool {
		_, still := a.known.Load().by(func(m cluster.Member) bool { return m.Key == key })
		return !still && (a.door.waiting() == nil || a.door.waiting().Key != key)
	})
}

func (a *Agent) ask(ctx context.Context, asked cluster.Ask) {
	m, is := a.named(asked.To)
	if !is {
		return
	}
	a.beside(ctx, func(limited context.Context) func() {
		limited, end := context.WithTimeout(limited, askWithin)
		defer end()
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
	if last == s && near >= 0 && near < time.Second && a.leasedAt != 0 && now-a.leasedAt < 5*time.Second {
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
	for {
		if err := pause.For(ctx, 50*time.Millisecond); err != nil {
			return errors.New("The change was not written in time: it may still be.")
		}
		written, lost := false, false
		if err := a.inLoop(ctx, func() {
			lost = a.rules.Seen().Leader != a.settings.Name
			written = a.rules.Seen().Serial > from && !a.rules.Changing()
		}); err != nil {
			return err
		}
		if lost {
			return errors.New("This server lost the lead before the change was known to be written.")
		}
		if written {
			return nil
		}
	}
}
