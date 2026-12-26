package replica

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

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

	mu      sync.Mutex
	running *exec.Cmd
	gone    chan struct{}
	unheard bool // no other server reaches it
}

func (o *one) program(ctx context.Context, name string, arguments ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, filepath.Join(os.Getenv(postgrestest.Programs), name), arguments...)
	c.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	return c
}

func (o *one) Running(context.Context) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.running == nil {
		return false, nil
	}
	select {
	case <-o.gone:
		return false, nil
	default:
		return true, nil
	}
}

func (o *one) Start(ctx context.Context) error {
	if runs, _ := o.Running(ctx); runs {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	log, err := os.OpenFile(o.at.Data+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	c := o.program(context.Background(), "postgres", "-D", o.at.Data, "-c", "unix_socket_directories="+o.at.Socket, "-c", "listen_addresses=", "-c", "fsync=off")
	c.Stdout, c.Stderr = log, log
	if err := c.Start(); err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	o.running, o.gone = c, gone
	return nil
}

func (o *one) ends(ctx context.Context, by syscall.Signal) error {
	o.mu.Lock()
	c, gone := o.running, o.gone
	o.mu.Unlock()
	if c == nil {
		return nil
	}
	_ = c.Process.Signal(by)
	select {
	case <-gone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (o *one) Stop(ctx context.Context) error { return o.ends(ctx, syscall.SIGINT) }

func (o *one) Copy(ctx context.Context, into, slot string) error {
	said, err := o.program(ctx, "pg_basebackup", "-h", o.at.Link, "-U", o.at.User, "-D", into, "-X", "stream", "-S", slot, "-c", "fast", "--no-sync").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, said)
	}
	return nil
}

func (s *servers) named(name string) *one { s.mu.Lock(); defer s.mu.Unlock(); return s.all[name] }

func (s *servers) add(t *testing.T, name string, data bool) *one {
	t.Helper()
	if os.Getenv(postgrestest.Programs) == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal(postgrestest.Programs + " names no folder, and this run is meant to use PostgreSQL's programs")
		}
		t.Skip(postgrestest.Programs + " names no folder of PostgreSQL's programs")
	}
	short := func() string {
		at, err := os.MkdirTemp("", "wr")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(at) })
		return at
	}
	link := short()
	o := &one{t: t, name: name, cluster: s, log: &strings.Builder{}, at: Place{Data: filepath.Join(t.TempDir(), "data"), Socket: short(), Link: link, Inside: link, User: "wata"}}
	if data {
		if said, err := o.program(t.Context(), "initdb", "-D", o.at.Data, "-U", "wata", "-A", "trust", "-E", "UTF8", "--no-locale", "--no-sync").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, said)
		}
	}
	s.mu.Lock()
	s.all[name] = o
	s.mu.Unlock()
	o.begins()
	t.Cleanup(func() {
		o.leaves()
		ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
		defer end()
		if err := o.Stop(ctx); err != nil {
			_ = o.ends(context.Background(), syscall.SIGKILL)
		}
		if t.Failed() {
			said, _ := os.ReadFile(o.at.Data + ".log")
			t.Logf("%s said:\n%s\nits PostgreSQL:\n%s", name, o.log, said[max(0, len(said)-3000):])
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
func (o *one) begins() {
	o.keeper = New(o.name, o.at, o, Others{Dial: o.dial, Received: func(ctx context.Context, name string) (string, error) {
		return o.cluster.named(name).keeper.Received(ctx)
	}}, slog.New(slog.NewTextHandler(&locked{to: o.log}, nil)))
	ctx, end := context.WithCancel(context.Background())
	o.end, o.ended = end, make(chan error, 1)
	go func(k *Keeper) { o.ended <- k.Run(ctx) }(o.keeper)
}

func (o *one) leaves() {
	o.end()
	if err := <-o.ended; err != nil {
		o.t.Error(err)
	}
	o.ended <- nil
}

func (o *one) dial(_ context.Context, name string) (net.Conn, error) {
	far := o.cluster.named(name)
	far.mu.Lock()
	defer far.mu.Unlock()
	if far.unheard {
		return nil, errors.New("It cannot be reached.")
	}
	here, there := net.Pipe()
	go func() { _ = far.keeper.Lets(context.Background(), there, o.name) }()
	return here, nil
}

func (o *one) sql(sql string) (string, error) {
	ctx, end := context.WithTimeout(context.Background(), 5*time.Second)
	defer end()
	at, err := pgx.ParseConfig("sslmode=disable database=postgres")
	if err != nil {
		return "", err
	}
	at.Host, at.User, at.Fallbacks = o.at.Socket, "wata", nil
	db, err := pgx.ConnectConfig(ctx, at)
	if err != nil {
		return "", err
	}
	defer db.Close(ctx)
	var said *string
	if err := db.QueryRow(ctx, sql).Scan(&said); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if said == nil {
		return "", ctx.Err()
	}
	return *said, ctx.Err()
}

func (o *one) must(sql string) string {
	o.t.Helper()
	said, err := o.sql(sql)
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
	said, _ := o.sql("SELECT string_agg(n::text, ' ' ORDER BY n) FROM kept")
	return said
}

// pair is a leader, and a copy that its writes wait for.
func pair(t *testing.T) (a, b *one) {
	t.Helper()
	s := &servers{all: map[string]*one{}}
	a, b = s.add(t, "srv-1", true), s.add(t, "srv-2", false)
	a.keeper.Carry(cluster.Orders{Leads: true}, []string{"srv-2"})
	until(t, "the database answers", func() bool { _, err := a.sql("SELECT '1'"); return err == nil && a.keeper.Look().Primary })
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
	if _, err := a.sql("INSERT INTO kept VALUES (6)"); err == nil {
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
	if strings.Count(b.log.String(), "copied again") != 1 || strings.Contains(a.log.String(), "copied again") {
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
	if exists(a.keeper.beside("given")) || a.keeper.mayFollow() {
		t.Error("written to since, its data are still said to be the other's")
	}
}

func TestALostCopyHoldsNothingBackOnceItIsStruckOff(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	b.leaves() // its agent, and with it the way of its copy
	said := make(chan error, 1)
	go func() { _, err := a.sql("INSERT INTO kept VALUES (2)"); said <- err }()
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
	if strings.Count(b.log.String(), "copied again") != 1 {
		t.Error("it was copied again for a link that was lost")
	}
}

func TestADatabaseThatDiesIsStartedAndSaidSilentMeanwhile(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	if err := a.ends(t.Context(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	until(t, "it is back, and its writes wait again", func() bool {
		said, err := a.sql("SELECT pg_postmaster_start_time()::text")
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
