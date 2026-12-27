package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// Whole agents on this machine, each with its key, its port and its folder; the vote and the databases are made up.

// swift are the usual times, ten times shorter.
var swift = cluster.Timing{
	Renew: 300 * time.Millisecond, Lead: 2 * time.Second, Wait: 2500 * time.Millisecond, Again: time.Second, Ask: 200 * time.Millisecond,
	Strike: 800 * time.Millisecond, Look: 200 * time.Millisecond, LookLead: 400 * time.Millisecond, Yield: 20 * time.Second, Silent: 2 * time.Second,
	Saxo: 2 * time.Second, Order: 10 * time.Second,
}

// sheet is a vote kept in memory, which can be cut off.
type sheet struct {
	mu    sync.Mutex
	paper cluster.Paper
	off   bool
}

func (s *sheet) Read(context.Context) (cluster.Paper, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.off:
		return cluster.Paper{}, errors.New("The vote does not answer.")
	case s.paper.Serial == 0:
		return cluster.Paper{}, vote.ErrNone
	}
	return s.paper, nil
}

func (s *sheet) Replace(_ context.Context, expected int64, p cluster.Paper) (cluster.Paper, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.off {
		return cluster.Paper{}, errors.New("The vote does not answer.")
	}
	if s.paper.Serial == expected {
		s.paper = p
	}
	return s.paper, nil
}

func (s *sheet) cut(off bool) { s.mu.Lock(); s.off = off; s.mu.Unlock() }

// copying are the databases of all the servers.
type copying struct {
	mu  sync.Mutex
	all map[string]*made
}

type made struct {
	of                 *copying
	name               string
	primary, cut, runs bool
	released           bool
	follows, waits     string
}

func (c *copying) has(name string, primary bool) *made {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.all[name] == nil {
		c.all[name] = &made{of: c, name: name, primary: primary}
	}
	c.all[name].runs = true
	return c.all[name]
}

func (c *copying) stops(name string) { c.mu.Lock(); c.all[name].runs = false; c.mu.Unlock() }

func (m *made) Look() (seen replica.Copies) {
	m.of.mu.Lock()
	defer m.of.mu.Unlock()
	seen = replica.Copies{Primary: m.primary, Cut: m.cut, Waits: m.waits, Released: m.released}
	for _, other := range m.of.all {
		if other != m && other.runs && !other.primary && !other.cut && other.follows == m.name {
			seen.Follower = other.name
		}
	}
	return seen
}

func (m *made) Run(ctx context.Context) error                { <-ctx.Done(); return nil }
func (m *made) Lets(context.Context, net.Conn, string) error { return nil }
func (m *made) Received(context.Context) (string, error)     { return "0/0", nil }

func (m *made) Carry(o cluster.Orders, _ []string) {
	m.of.mu.Lock()
	defer m.of.mu.Unlock()
	if !o.KeepWaits {
		m.waits = o.WaitFor
	}
	m.cut, m.released = o.Cut, o.Release
	if o.Follow != "" {
		m.follows = o.Follow
		if m.primary {
			m.primary = false // copied again
		}
	}
	m.primary = m.primary || o.Promote
}

type server struct {
	t                   *testing.T
	name, folder, lease string
	base                string
	address             string
	known               string // the address that the others are given, a gate's; its own when there is none
	end                 context.CancelFunc
	ended               chan error
	log                 *said
	noSaxo              atomic.Bool
	saxoLate            atomic.Int64                  // so many looks at Saxo end without an answer, a second later each
	keeps               func(replica.Others) Database // a real database
	host                Host
	console             string
}

func silent() *slog.Logger { return slog.New(slog.DiscardHandler) }

type said struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *said) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.text.Write(p) }
func (s *said) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.text.String() }

func newServer(t *testing.T, name string) *server {
	t.Helper()
	folder, err := os.MkdirTemp("", "wc") // a socket's path is a hundred characters long at most
	if err != nil {
		t.Fatal(err)
	}
	free, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, name: name, folder: folder, lease: t.TempDir(), base: t.TempDir(), address: free.Addr().String(), log: &said{}}
	_ = free.Close()
	t.Cleanup(func() {
		s.stop()
		_ = os.RemoveAll(folder)
		if t.Failed() {
			t.Logf("%s said:\n%s", name, s.log)
		}
	})
	return s
}

func (s *server) database(db Database) func(replica.Others) Database {
	return func(others replica.Others) Database {
		if s.keeps != nil {
			return s.keeps(others)
		}
		return db
	}
}

func (s *server) run(store vote.Store, db Database) {
	s.t.Helper()
	ctx, end := context.WithCancel(context.Background())
	s.end, s.ended = end, make(chan error, 1)
	o := Options{Folder: s.folder, Base: s.base, Lease: s.lease, Release: "1.3.0", Log: slog.New(slog.NewTextHandler(s.log, nil)), Timing: swift, Database: s.database(db),
		Outside: s.sees, Store: store, Host: s.host, Console: s.console}
	go func() {
		err := errAgain
		for errors.Is(err, errAgain) {
			err = Run(ctx, o)
		}
		s.ended <- err
	}()
}

func (s *server) sees(ctx context.Context) Outside {
	if s.saxoLate.Load() > 0 {
		_ = pause.For(ctx, time.Second)
		s.saxoLate.Add(-1)
		return Outside{Internet: true}
	}
	return Outside{Internet: true, Saxo: !s.noSaxo.Load()}
}

func (s *server) stop() {
	if s.end == nil {
		return
	}
	s.end()
	select {
	case err := <-s.ended:
		if err != nil {
			s.t.Errorf("%s: %v", s.name, err)
		}
	case <-time.After(20 * time.Second):
		s.t.Errorf("%s does not stop", s.name)
	}
	s.end = nil
}

func (s *server) tell(path string, asked, into any) error {
	ctx, end := context.WithTimeout(s.t.Context(), 15*time.Second)
	defer end()
	return Tell(ctx, s.folder, path, asked, into)
}

func (s *server) state() (st State) {
	_ = s.tell("/state", nil, &st)
	return st
}

// acts says whether the programs of this server would act.
func (s *server) acts() bool {
	is, err := lease.Read(s.lease)
	now, wrong := lease.Clock()
	return err == nil && wrong == nil && is.Leads && now < is.Until
}

func until(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !so(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not after 20 s: %s", what)
		}
	}
}

// hasEnv gives a server the .env that the first one always has.
func (s *server) hasEnv() {
	s.t.Helper()
	if s.file(".env") == "" {
		s.keepsFile(".env", "POSTGRES_PASSWORD=p\n")
	}
}

func (s *server) creates(by VoteBy) {
	s.t.Helper()
	s.hasEnv()
	if by == ByBucket { // without a bucket to prove
		key, err := link.KeyIn(s.folder)
		if err != nil {
			s.t.Fatal(err)
		}
		at := cmp.Or(s.known, s.address)
		made := Settings{Cluster: "c", Name: s.name, Address: at, Listen: s.address, VoteBy: by, Place: &vote.Place{}, Secret: make([]byte, 32), Begins: true,
			Members: []cluster.Member{{Name: s.name, Address: at, Key: key.Print()}}}
		if err := errors.Join(holdsAll(s.folder, s.name), made.Save(s.folder)); err != nil {
			s.t.Fatal(err)
		}
		return
	}
	if err := Creates(s.t.Context(), s.folder, Settings{Name: s.name, Address: s.address, Listen: s.address, VoteBy: by}); err != nil {
		s.t.Fatal(err)
	}
}

// comes into the cluster that another leads, as the operator does it.
func (s *server) comes(leader *server, voteOnly bool) {
	s.t.Helper()
	s.comesAt(leader, s.address, voteOnly)
}

func (s *server) comesAt(leader *server, address string, voteOnly bool) {
	s.t.Helper()
	var code coded
	if err := leader.tell("/invite", nil, &code); err != nil {
		s.t.Fatal(err)
	}
	in := make(chan error, 1)
	go func() {
		in <- Joins(s.t.Context(), s.folder, code.Code, s.name, address, s.address, voteOnly, func(string) {})
	}()
	until(s.t, s.name+" waits to come in", func() bool { c := leader.state().Coming; return c != nil && c.Name == s.name })
	if err := leader.tell("/let-in", keyed{strings.Repeat("0", 64)}, nil); err == nil {
		s.t.Error("let in under another key")
	}
	key, err := link.KeyIn(s.folder)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := leader.tell("/let-in", keyed{key.Print()}, nil); err != nil {
		s.t.Fatal(err)
	}
	if err := <-in; err != nil {
		s.t.Fatal(err)
	}
}

func TestTheSecondServerTakesOver(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return a.state().Ready == "srv2" && b.state().Leader == "srv1" })
	if a.state().Reached["srv2"].Release != "1.3.0" || b.acts() {
		t.Errorf("%+v", a.state())
	}

	// The vote is cut: the leader goes on with the promise of the other, past what it was let lead for.
	bucket.cut(true)
	for end := time.Now().Add(2 * swift.Wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if !a.acts() || b.acts() {
			t.Fatalf("srv1 acts: %t, srv2 acts: %t", a.acts(), b.acts())
		}
	}
	bucket.cut(false)
	until(t, "the vote is back", func() bool { return a.state().Vote.Error == "" && b.state().Vote.Error == "" })

	data.stops("srv1")
	a.stop()
	until(t, "srv2 leads", func() bool {
		acts := b.acts()
		if acts && a.acts() {
			t.Fatal("the programs of a server whose agent stopped still act once another leads")
		}
		return acts
	})
	if s := b.state(); s.Term != 2 || s.History[len(s.History)-1].How != cluster.Took {
		t.Errorf("%+v", s)
	}
	// It comes back, and does not take the lead again.
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 is ready in its turn", func() bool { return b.state().Ready == "srv1" })
	if a.acts() || !b.acts() {
		t.Error("the one before leads again")
	}

	if err := a.tell("/hold", switched{true}, nil); err == nil {
		t.Error("changed by a server that does not lead")
	}
	if err := b.tell("/hold", switched{true}, nil); err != nil || !b.state().Hold {
		t.Errorf("%v", err)
	}
	if err := b.tell("/remove", named{"srv2"}, nil); err == nil || !strings.Contains(err.Error(), "have another lead first") {
		t.Errorf("%v", err)
	}
	key, err := link.KeyIn(a.folder)
	if err != nil {
		t.Fatal(err)
	}
	open, err := link.Dial(t.Context(), key, b.address, b.key(), link.Calls)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	if err := b.tell("/remove", named{"srv1"}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "srv1 is out", func() bool { return len(b.state().Members) == 1 && b.state().Ready == "" })
	cut := func(c net.Conn) bool {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := c.Read(make([]byte, 1))
		return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
	}
	if !cut(open) {
		t.Error("what a server that was removed had open is not closed")
	}
	if c, err := link.Dial(t.Context(), key, b.address, b.key(), link.Calls); err == nil {
		if !cut(c) {
			t.Error("a server that was removed is still let in")
		}
		_ = c.Close()
	}
}

func (s *server) key() string {
	k, err := link.KeyIn(s.folder)
	if err != nil {
		s.t.Fatal(err)
	}
	return k.Print()
}

func TestThreeServersVoteThemselves(t *testing.T) {
	t.Parallel()
	a, b, v := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "vote")
	data := &copying{all: map[string]*made{}}
	a.creates(ByServers)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(nil, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	v.comes(a, true)
	v.run(nil, nil)

	text, err := os.ReadFile(filepath.Join(v.folder, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var kept Settings
	if err := json.Unmarshal(text, &kept); err != nil || len(kept.Secret) > 0 || kept.Place != nil || !kept.VoteOnly {
		t.Errorf("a server that only votes holds a secret: %s", text)
	}
	until(t, "all three have a vote", func() bool { return a.state().Vote.Voters == 3 && len(v.state().Members) == 3 })
	until(t, "all are reached", func() bool {
		s := a.state()
		return !s.Reached["srv2"].At.IsZero() && !s.Reached["vote"].At.IsZero()
	})

	data.stops("srv1")
	a.stop()
	until(t, "srv2 leads, with the vote of the third", b.acts)
	if v.acts() {
		t.Error("a server that only votes leads")
	}
	// The one before was only late to learn of it: it goes on in the cluster.
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 is ready in its turn", func() bool { return b.state().Ready == "srv1" })
	if s := a.state(); a.acts() || s.Leader != "srv2" || strings.Contains(s.Refusal, "by force") {
		t.Errorf("%+v", s)
	}
}

// An agent that cannot begin ends, and says why: systemd starts it again.
func TestAnAgentThatCannotBeginEnds(t *testing.T) {
	t.Parallel()
	s := newServer(t, "srv1")
	s.creates(ByBucket)
	s.console = t.TempDir()
	if err := os.MkdirAll(filepath.Join(s.console, "agent", "agent.sock", "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.run(&sheet{}, (&copying{all: map[string]*made{}}).has("srv1", true))
	select {
	case err := <-s.ended:
		if s.end = nil; err == nil || !strings.Contains(err.Error(), "cannot answer the console") {
			t.Errorf("%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("it has not ended")
	}
}

func TestACodeIsGoodOnce(t *testing.T) {
	t.Parallel()
	a, b, c := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "srv3")
	data := &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(&sheet{}, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	join := func(s *server, code string) error {
		ctx, end := context.WithTimeout(t.Context(), 3*time.Second)
		defer end()
		return Joins(ctx, s.folder, code, s.name, s.address, s.address, false, func(string) {})
	}
	if err := join(b, "wata-xx"); err == nil || !strings.Contains(err.Error(), "no code") {
		t.Errorf("%v", err)
	}
	if err := join(b, invitation{Address: a.address, Key: a.key(), Word: "guess"}.code()); err == nil {
		t.Error("nobody was invited")
	}
	var code coded
	if err := a.tell("/invite", nil, &code); err != nil {
		t.Fatal(err)
	}
	if err := join(b, code.Code); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("not let in yet: %v", err)
	}
	if err := join(c, code.Code); err == nil || !strings.Contains(err.Error(), "Another server came") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(c.folder, settingsFile)); err == nil {
		t.Error("a server that was refused was given something")
	}
	if err := a.tell("/turn-away", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := join(b, code.Code); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	// Five guesses, and the word is good no more.
	if err := a.tell("/invite", nil, &code); err != nil {
		t.Fatal(err)
	}
	for range mostTries {
		if err := join(c, invitation{Address: a.address, Key: a.key(), Word: "guess"}.code()); err == nil {
			t.Fatal("guessed")
		}
	}
	if err := join(b, code.Code); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

func TestTheCommandSaysWhatItCannotDo(t *testing.T) {
	t.Parallel()
	folder, err := os.MkdirTemp("", "wc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	p := places{base: folder, folder: filepath.Join(folder, "cluster"), lease: t.TempDir(), lookEvery: time.Second,
		shows: func(context.Context, io.Writer, string, ...string) error { return errors.New("no systemd here") }}
	for asked, said := range map[string]string{
		"status": ErrNoCluster.Error(), "hold": ErrNoCluster.Error(),
		"": "usage", "fly": "usage", "join": "usage", "remove": "usage", "create --name x": "usage",
		"create --name x --address h --vote google":    "A cluster votes by a bucket or by its servers.",
		"create --name x --address h:0 --vote servers": `"h:0" is no address of a server: its host and its port, as 203.0.113.7:7443.`,
		"create --name X_ --address h --vote servers":  `"X_" is no name of a server: small letters, digits and dashes, 32 at most.`,
		"create --name x --address h --vote bucket":    "The bucket was not given whole.",
	} {
		var out bytes.Buffer
		if err := p.command(t.Context(), strings.Fields(asked), strings.NewReader(""), &out, &out); err == nil || err.Error() != said {
			t.Errorf("%s: %v", asked, err)
		}
	}
	var out bytes.Buffer
	if err := p.command(t.Context(), strings.Fields("create --name x --address h --vote servers"), nil, &out, &out); err == nil || err.Error() != "no systemd here" {
		t.Fatal(err)
	}
	if err := p.command(t.Context(), []string{"status"}, nil, &out, &out); err == nil || !strings.Contains(err.Error(), "does not run") {
		t.Errorf("%v", err)
	}
	if at, err := os.Stat(filepath.Join(p.folder, settingsFile)); err != nil || at.Mode().Perm() != 0o600 {
		t.Errorf("%v", err)
	}
}

func TestTheLeadMovesByOrderAndWhenSaxoIsNotReached(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	if err := b.tell("/lead", switched{true}, nil); err == nil || !strings.Contains(err.Error(), "switch it off first") {
		t.Errorf("taken from a leader that answers: %v", err)
	}
	if err := a.tell("/lead", switched{false}, nil); err == nil {
		t.Error("the leader asks for its own lead")
	}
	until(t, "the lead is given", func() bool { return b.tell("/lead", switched{false}, nil) == nil })
	until(t, "srv2 leads", b.acts)
	if s := b.state(); s.History[len(s.History)-1].How != cluster.Given || a.acts() {
		t.Errorf("%+v", s.History)
	}
	until(t, "each knows whose programs act", func() bool {
		here, there := a.state(), b.state()
		leads, known := here.Acts("srv2", time.Now())
		waits, heard := there.Acts("srv1", time.Now())
		return known && leads && heard && !waits
	})
	until(t, "srv1 is ready", func() bool { return b.state().Ready == "srv1" })
	b.noSaxo.Store(true)
	always(t, "srv2 leads, though it does not reach Saxo for a moment", swift.Saxo/2, b.acts)
	until(t, "srv1 leads, which reaches Saxo", a.acts)
	if s := a.state(); s.History[len(s.History)-1].How != cluster.Given {
		t.Errorf("%+v", s.History)
	}
}

// A few connections that are lost on their way are no reason to move what trades, however long each was waited for.
func TestAFewLooksAtSaxoThatFailMoveNothing(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	a.saxoLate.Store(3)
	until(t, "Saxo is reached again", func() bool { return a.saxoLate.Load() == 0 && a.state().Saxo })
	if s := a.state(); s.Leader != "srv1" || s.Term != 1 {
		t.Errorf("srv1 gave the lead: %+v", s.History)
	}
}

func TestAServerIsMadeToLeadWithoutAMajorityAndTheOthersAreLeftBehind(t *testing.T) {
	t.Parallel()
	a, b, v := newServer(t, "srv1"), newServer(t, "srv2"), newServer(t, "vote")
	data := &copying{all: map[string]*made{}}
	a.creates(ByServers)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(nil, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	v.comes(a, true)
	v.run(nil, nil)
	until(t, "all three have a vote", func() bool { return a.state().Vote.Voters == 3 && len(b.state().Members) == 3 })
	data.stops("srv1")
	a.stop()
	v.stop()
	until(t, "srv2 sees nobody", func() bool { s := b.state(); return s.Reached["srv1"].Error != "" && s.Vote.Error != "" })
	time.Sleep(2 * swift.Wait)
	if b.acts() {
		t.Fatal("it leads without a majority")
	}
	if err := b.tell("/lead", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "srv2 leads", b.acts)
	until(t, "the others are written down as lost", func() bool { m := b.state().Members; return len(m) == 3 && m[0].Lost && !m[1].Lost && m[2].Lost })

	// The two come back, a majority by what they know: the former leader must not lead beside the new one.
	v.run(nil, nil)
	a.run(nil, data.has("srv1", true))
	until(t, "srv1 learns that it was left behind", func() bool { return strings.Contains(a.state().Refusal, "by force") })
	if s := a.state(); !s.LeftBehind || s.Leader != "" || b.state().LeftBehind {
		t.Errorf("srv1, whose leader is %q, says that it was left behind: %t; srv2: %t", s.Leader, s.LeftBehind, b.state().LeftBehind)
	}
	until(t, "the third does", func() bool { return strings.Contains(v.state().Refusal, "by force") })
	for _, one := range []*server{a, v} { // nobody counts on them, and a deploy says why it stops there
		p := one.at(new([]string), nil)
		if err := p.mayRenew(t.Context()); err != nil {
			t.Errorf("%s: %v", one.name, err)
		}
		if err := p.atWork(t.Context()); err == nil || !strings.Contains(err.Error(), "leave the cluster, and to join it again") {
			t.Errorf("%s: %v", one.name, err)
		}
	}
	for end := time.Now().Add(2 * swift.Wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if a.acts() || !b.acts() {
			t.Fatalf("srv1 acts: %t, srv2 acts: %t", a.acts(), b.acts())
		}
	}
}
