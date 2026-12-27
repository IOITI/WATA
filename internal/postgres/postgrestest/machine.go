package postgrestest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

// Machine is a PostgreSQL that is started, stopped and copied by what keeps it, not by the test: a server of a cluster has one.
type Machine struct {
	Data, Socket, Link string // its folder of data, that of its socket, that of the socket which leads to the leader
	t                  testing.TB

	mu      sync.Mutex
	running *exec.Cmd
	gone    chan struct{}
	left    []int // the shared memory of those that were killed
}

// NewMachine is one that does not run, with an empty database or with no data at all: as on a new server, the folder that they
// would stand in is not there either. Without the programs the test is passed over, as by Start.
func NewMachine(t testing.TB, withData bool) *Machine {
	t.Helper()
	if os.Getenv(Programs) == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal(Programs + " names no folder, and this run is meant to use PostgreSQL's programs")
		}
		t.Skip(Programs + " names no folder of PostgreSQL's programs")
	}
	short := func() string { // a socket's path is a hundred characters long at most
		at, err := os.MkdirTemp("", "pg")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(at) })
		return at
	}
	m := &Machine{t: t, Data: filepath.Join(t.TempDir(), "postgresql", "data"), Socket: short(), Link: short()}
	if withData {
		if said, err := m.program(t.Context(), "initdb", "-D", m.Data, "-U", "wata", "-A", "trust", "-E", "UTF8", "--no-locale", "--no-sync").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, said)
		}
	}
	t.Cleanup(func() {
		ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
		defer end()
		if m.Stop(ctx) != nil {
			_ = m.Kill(context.Background())
		}
		for _, id := range m.left {
			_, _ = unix.SysvShmCtl(id, unix.IPC_RMID, nil) // PostgreSQL may have done it, once started again
		}
		if t.Failed() {
			said, _ := os.ReadFile(m.Data + ".log")
			t.Logf("PostgreSQL in %s said:\n%s", m.Data, said[max(0, len(said)-3000):])
		}
	})
	return m
}

func (m *Machine) program(ctx context.Context, name string, arguments ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, filepath.Join(os.Getenv(Programs), name), arguments...)
	c.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	return c
}

// Running says whether it runs.
func (m *Machine) Running(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running == nil {
		return false, nil
	}
	select {
	case <-m.gone:
		return false, nil
	default:
		return true, nil
	}
}

// Start starts it, and does not wait until it answers.
func (m *Machine) Start(ctx context.Context) error {
	if runs, _ := m.Running(ctx); runs {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	log, err := os.OpenFile(m.Data+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	c := m.program(context.Background(), "postgres", "-D", m.Data, "-c", "unix_socket_directories="+m.Socket, "-c", "listen_addresses=", "-c", "fsync=off")
	c.Stdout, c.Stderr = log, log
	if err := c.Start(); err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	m.running, m.gone = c, gone
	return nil
}

func (m *Machine) ends(ctx context.Context, by syscall.Signal) error {
	m.mu.Lock()
	c, gone := m.running, m.gone
	m.mu.Unlock()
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

// Stop stops it in order.
func (m *Machine) Stop(ctx context.Context) error { return m.ends(ctx, syscall.SIGINT) }

// Kill ends it as a server that dies does. It leaves a segment of shared memory, whose number is in the seventh line of its
// postmaster.pid, and which is given back with the test: a Mac has 32 of them for all that runs there.
func (m *Machine) Kill(ctx context.Context) error {
	err := m.ends(ctx, syscall.SIGKILL)
	text, _ := os.ReadFile(filepath.Join(m.Data, "postmaster.pid"))
	if lines := strings.Split(string(text), "\n"); len(lines) > 6 {
		var key, id int
		if _, wrong := fmt.Sscan(lines[6], &key, &id); wrong == nil {
			m.mu.Lock()
			m.left = append(m.left, id)
			m.mu.Unlock()
		}
	}
	return err
}

// Copy copies the database that Link leads to.
func (m *Machine) Copy(ctx context.Context, into, slot string) error {
	said, err := m.program(ctx, "pg_basebackup", "-h", m.Link, "-U", "wata", "-D", into, "-X", "stream", "-S", slot, "-c", "fast", "--no-sync").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, said)
	}
	return nil
}

// Asks gives the first value that a command answers as a text. One that PostgreSQL answers only once its time has run out is an
// error: it was not confirmed.
func (m *Machine) Asks(sql string) (string, error) {
	ctx, end := context.WithTimeout(context.Background(), 5*time.Second)
	defer end()
	at, err := pgx.ParseConfig("sslmode=disable database=postgres")
	if err != nil {
		return "", err
	}
	at.Host, at.User, at.Fallbacks = m.Socket, "wata", nil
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
