package replica

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// Real PostgreSQL 16, one for each server, that copy each other through the keepers' own way.

type servers struct {
	mu  sync.Mutex
	all map[string]*one
}

type one struct {
	t       *testing.T
	name    string
	at      Place
	keeper  *Keeper
	cluster *servers
	end     context.CancelFunc
	ended   chan error
	log     *strings.Builder

	machine *postgrestest.Machine
}

// keeperOf is the one that a server has by now: its agent may begin again while another server asks for it.
func (s *servers) keeperOf(name string) *Keeper {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[name].keeper
}

func (s *servers) add(t *testing.T, name string, data bool) *one {
	t.Helper()
	m := postgrestest.NewMachine(t, data)
	o := &one{t: t, name: name, cluster: s, log: &strings.Builder{}, machine: m, at: Place{Data: m.Data, Socket: m.Socket, Link: m.Link, Inside: m.Link, User: "wata", Kept: t.TempDir()}}
	s.mu.Lock()
	s.all[name] = o
	s.mu.Unlock()
	o.begins()
	t.Cleanup(func() {
		o.leaves()
		if t.Failed() {
			t.Logf("%s said:\n%s", name, o.log)
		}
	})
	return o
}

type locked struct {
	mu sync.Mutex
	to *strings.Builder
}

func (l *locked) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.to.Write(p) }

// begins its agent's part, which knows nothing of before.
func (o *one) begins() { o.beginsWith(stuckFor, deadFor) }

func (o *one) beginsWith(stuck, dead time.Duration) {
	k := New(o.name, o.at, o.machine, Others{Dial: o.dial, Received: func(ctx context.Context, name string) (string, error) {
		return o.cluster.keeperOf(name).Received(ctx)
	}}, slog.New(slog.NewTextHandler(&locked{to: o.log}, nil)))
	k.stuck, k.dead = stuck, dead
	o.cluster.mu.Lock()
	o.keeper = k
	o.cluster.mu.Unlock()
	ctx, end := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	o.end, o.ended = end, ended
	go func() { ended <- k.Run(ctx) }()
}

func (o *one) leaves() {
	o.end()
	if err := <-o.ended; err != nil {
		o.t.Error(err)
	}
	o.ended <- nil
}

func (o *one) dial(_ context.Context, name string) (net.Conn, error) {
	far := o.cluster.keeperOf(name)
	here, there := net.Pipe()
	go func() { _ = far.Lets(context.Background(), there, o.name) }()
	return here, nil
}

func (o *one) must(sql string) string {
	o.t.Helper()
	said, err := o.machine.Asks(sql)
	if err != nil {
		o.t.Fatalf("%s: %s: %v", o.name, sql, err)
	}
	return said
}

func until(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); !so(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not after 40 s: %s", what)
		}
	}
}

func rows(o *one) string {
	said, _ := o.machine.Asks("SELECT string_agg(n::text, ' ' ORDER BY n) FROM kept")
	return said
}

// pair is a leader, and a copy that its writes wait for.
func pair(t *testing.T) (a, b *one) {
	t.Helper()
	s := &servers{all: map[string]*one{}}
	a, b = s.add(t, "srv-1", true), s.add(t, "srv-2", false)
	a.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-2"})
	until(t, "the database answers", func() bool { _, err := a.machine.Asks("SELECT '1'"); return err == nil && a.keeper.Look().Primary })
	a.must("CREATE TABLE kept (n int)")
	a.must("INSERT INTO kept VALUES (1)")
	b.keeper.Carry(cluster.Orders{Follow: "srv-1"}, []string{"srv-1"})
	until(t, "the copy is in step", func() bool { return a.keeper.Look().Follower == "srv-2" })
	if a.keeper.Look().Waits != "" {
		t.Error("nobody asked for its writes to wait")
	}
	a.keeper.Carry(cluster.Orders{Leads: true, WaitFor: "srv-2"}, []string{"srv-2"})
	until(t, "each write waits for the copy", func() bool { return a.keeper.Look().Waits == "srv-2" })
	return a, b
}

func TestACopyTakesOverWithEachConfirmedRow(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	if at := b.keeper.Look(); at.Primary || at.Silent {
		t.Errorf("%+v", at)
	}
	for n := 2; n <= 5; n++ {
		a.must(fmt.Sprintf("INSERT INTO kept VALUES (%d)", n))
	}
	// Cut, the copy confirms nothing more: a row written now is not confirmed.
	b.keeper.Carry(cluster.Orders{Cut: true}, nil)
	until(t, "it is cut", func() bool { return b.keeper.Look().Cut })
	if _, err := a.machine.Asks("INSERT INTO kept VALUES (6)"); err == nil {
		t.Error("a row was confirmed that the copy cannot have")
	}
	until(t, "the leader sees it", func() bool { return a.keeper.Look().Follower == "" })
	b.keeper.Carry(cluster.Orders{Promote: true}, []string{"srv-1"})
	until(t, "the copy is the database", func() bool { return b.keeper.Look().Primary })
	if said := rows(b); said != "1 2 3 4 5" {
		t.Errorf("%q", said)
	}
	b.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-1"})
	b.must("INSERT INTO kept VALUES (7)")

	// The former leader holds a row that nobody else has: it is copied again, and its own data are kept.
	a.keeper.Carry(cluster.Orders{Follow: "srv-2"}, []string{"srv-2"})
	until(t, "the former leader follows", func() bool { return b.keeper.Look().Follower == "srv-1" })
	until(t, "with what the new one wrote", func() bool { return rows(a) == "1 2 3 4 5 7" })
	if kept, _ := filepath.Glob(a.at.Data + ".before-*"); len(kept) != 1 {
		t.Errorf("%v", kept)
	}
}

// The vote is lost for good, and the leader too: the server that holds the copy goes on alone, with no agent to promote it.
func TestACopyIsTheDatabaseOfAServerThatGoesOnAlone(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	for n := 2; n <= 5; n++ {
		a.must(fmt.Sprintf("INSERT INTO kept VALUES (%d)", n))
	}
	a.leaves()
	if err := a.machine.Kill(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.leaves()
	if !IsCopy(b.at.Data) {
		t.Error("a copy is not known as one")
	}
	if err := errors.Join(WaitForNobody(b.at.Data), FollowNobody(b.at.Data), FollowNobody(b.at.Data)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(b.machine.Stop(t.Context()), b.machine.Start(t.Context())); err != nil { // watadeploy full
		t.Fatal(err)
	}
	until(t, "it can be written to", func() bool { _, err := b.machine.Asks("INSERT INTO kept VALUES (6)"); return err == nil })
	if said := rows(b); said != "1 2 3 4 5 6" || IsCopy(b.at.Data) {
		t.Errorf("%q", said)
	}
	if err := FollowNobody(filepath.Join(t.TempDir(), "postgresql", "data")); err != nil {
		t.Errorf("a server without data: %v", err)
	}
}

func TestTheLeadIsGivenWithoutACopyAndBack(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	give := func(from, to *one, n int) {
		t.Helper()
		from.keeper.Carry(cluster.Orders{Release: true, WaitFor: to.name}, []string{to.name})
		from.must(fmt.Sprintf("INSERT INTO kept VALUES (%d)", n)) // what its programs still had in hand
		until(t, from.name+" stopped, the other has everything", func() bool { return from.keeper.Look().Released })
		to.keeper.Carry(cluster.Orders{Promote: true}, []string{from.name})
		from.keeper.Carry(cluster.Orders{Follow: to.name}, []string{to.name})
		until(t, to.name+" is the database", func() bool { return to.keeper.Look().Primary })
		to.keeper.Carry(cluster.Orders{Leads: true}, []string{from.name})
		until(t, from.name+" follows", func() bool { return to.keeper.Look().Follower == from.name })
		to.keeper.Carry(cluster.Orders{Leads: true, WaitFor: from.name}, []string{from.name})
		until(t, "the writes wait for "+from.name, func() bool { return to.keeper.Look().Waits == from.name })
	}
	first := strings.Count(b.log.String(), "copied again") // the leader may not have expected it yet
	give(a, b, 2)
	b.must("INSERT INTO kept VALUES (3)")
	give(b, a, 4)
	a.must("INSERT INTO kept VALUES (5)")
	until(t, "both hold it all", func() bool { return rows(a) == "1 2 3 4 5" && rows(b) == "1 2 3 4 5" })
	for _, o := range []*one{a, b} {
		if kept, _ := filepath.Glob(o.at.Data + ".*"); len(kept) != 1 { // its log
			t.Errorf("%s was copied again: %v", o.name, kept)
		}
	}
	if strings.Count(b.log.String(), "copied again") != first || strings.Contains(a.log.String(), "copied again") {
		t.Error("a server that gave the lead in order was copied again")
	}
}

func TestALeadThatIsNotGivenAfterAllGoesOn(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.keeper.Carry(cluster.Orders{Release: true, WaitFor: "srv-2"}, []string{"srv-2"})
	until(t, "it stopped", func() bool { return a.keeper.Look().Released })
	a.keeper.Carry(cluster.Orders{Leads: true, WaitFor: "srv-2"}, []string{"srv-2"})
	until(t, "it is written to again", func() bool { return a.keeper.Look().Waits == "srv-2" && !a.keeper.Look().Released })
	a.must("INSERT INTO kept VALUES (2)")
	until(t, "the copy goes on", func() bool { return rows(b) == "1 2" })
	if exists(a.keeper.given()) || a.keeper.mayFollow() {
		t.Error("written to since, its data are still said to be the other's")
	}
}

func TestALostCopyHoldsNothingBackOnceItIsStruckOff(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	first := strings.Count(b.log.String(), "copied again")
	b.leaves() // its agent, and with it the way of its copy
	said := make(chan error, 1)
	go func() { _, err := a.machine.Asks("INSERT INTO kept VALUES (2)"); said <- err }()
	began := time.Now()
	until(t, "the leader sees it", func() bool { return a.keeper.Look().Follower == "" })
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("after %s", took)
	}
	select {
	case err := <-said:
		t.Fatalf("a row was confirmed by nobody: %v", err)
	default:
	}
	a.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-2"})
	if err := <-said; err != nil {
		t.Errorf("what waited is still held back: %v", err)
	}
	b.begins()
	b.keeper.Carry(cluster.Orders{Follow: "srv-1"}, []string{"srv-1"})
	until(t, "it is in step again", func() bool { return a.keeper.Look().Follower == "srv-2" })
	if strings.Count(b.log.String(), "copied again") != first {
		t.Error("it was copied again for a link that was lost")
	}
}

// The leader keeps what a copy has not received for as long as it expects it, and no more than so much. Past that the copy can
// never go on: it connects, is let in, and is refused, for ever.
func TestACopyThatLacksWhatTheLeaderHasNoMoreIsMadeAgain(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	b.leaves()
	a.keeper.Carry(cluster.Orders{Leads: true}, nil) // and it is expected no more
	until(t, "nothing is kept for it", func() bool { return a.must("SELECT count(*)::text FROM pg_replication_slots") == "0" })
	for n := 2; n <= 4; n++ {
		a.must(fmt.Sprintf("INSERT INTO kept VALUES (%d)", n))
		a.must("SELECT pg_switch_wal()::text")
		a.must("CHECKPOINT")
	}
	first := strings.Count(b.log.String(), "copied again")
	b.beginsWith(3*time.Second, deadFor)
	a.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-2"})
	b.keeper.Carry(cluster.Orders{Follow: "srv-1"}, []string{"srv-1"})
	until(t, "it is in step again", func() bool { return a.keeper.Look().Follower == "srv-2" && rows(b) == "1 2 3 4" })
	if said := b.log.String(); strings.Count(said, "copied again") != first+1 || !strings.Contains(said, "receives nothing from a leader that is there") {
		t.Errorf("copied again %d times", strings.Count(said, "copied again")-first)
	}
}

// The copy goes on by itself once its leader is back, however long it was away.
func TestACopyIsNotMadeAgainForALeaderThatWasAway(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	b.leaves()
	first := strings.Count(b.log.String(), "copied again")
	b.beginsWith(2*time.Second, deadFor)
	b.keeper.Carry(cluster.Orders{Follow: "srv-1"}, []string{"srv-1"})
	a.leaves()
	if err := a.machine.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Second)
	a.begins()
	a.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-2"})
	until(t, "it is in step again", func() bool { return a.keeper.Look().Follower == "srv-2" })
	a.must("INSERT INTO kept VALUES (2)")
	until(t, "with what is written", func() bool { return rows(b) == "1 2" })
	if again := strings.Count(b.log.String(), "copied again"); again != first {
		t.Errorf("copied again %d times", again-first)
	}
}

func TestACopyThatDoesNotStartIsMadeAgain(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	b.leaves()
	if err := errors.Join(b.machine.Stop(t.Context()), os.Remove(filepath.Join(b.at.Data, "PG_VERSION"))); err != nil {
		t.Fatal(err)
	}
	b.beginsWith(stuckFor, 2*time.Second)
	b.keeper.Carry(cluster.Orders{Follow: "srv-1"}, []string{"srv-1"})
	until(t, "it was seen to be gone", func() bool { return a.keeper.Look().Follower == "" })
	until(t, "it is in step again", func() bool { return a.keeper.Look().Follower == "srv-2" })
	a.must("INSERT INTO kept VALUES (2)")
	until(t, "with what is written", func() bool { return rows(b) == "1 2" })
	if !strings.Contains(b.log.String(), "the copy does not start") {
		t.Error("it says nothing of why")
	}
}

func TestADatabaseThatDiesIsStartedAndSaidSilentMeanwhile(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	if err := a.machine.Kill(t.Context()); err != nil {
		t.Fatal(err)
	}
	until(t, "it is back, and its writes wait again", func() bool {
		said, err := a.machine.Asks("SELECT pg_postmaster_start_time()::text")
		return err == nil && said != "" && a.keeper.Look().Waits == "srv-2"
	})
	a.must("INSERT INTO kept VALUES (2)")
}

func TestOnlyACopyIsLetThrough(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	for what, begins := range map[string][]byte{
		"the database itself":           starting("user", "wata", "database", "postgres"),
		"a copy that also reads tables": starting("user", "wata", "database", "postgres", "replication", "database"),
		"no replication":                starting("user", "wata", "replication", "false"),
		"something else":                []byte("GET / HTTP/1.1\r\n\r\n"),
		"a beginning without an end":    {0x7f, 0xff, 0xff, 0xff, 0, 3, 0, 0},
	} {
		here, there := net.Pipe()
		said := make(chan error, 1)
		go func() { said <- a.keeper.Lets(t.Context(), there, "srv-2") }()
		_ = here.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = here.Write(begins)
		if err := <-said; err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s: %v", what, err)
		}
		_ = here.Close()
	}
	here, there := net.Pipe()
	defer here.Close()
	if err := b.keeper.Lets(t.Context(), there, "srv-1"); err == nil {
		t.Error("a copy is copied")
	}
}
