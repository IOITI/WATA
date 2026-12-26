package postgrestest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Programs is the variable that names the folder of PostgreSQL's own programs (initdb, postgres, pg_basebackup), for the
// tests that need a server of their own: the one WATA_TEST_POSTGRES_DSN names is every test's, and cannot be made to wait for
// another, to copy itself or to stop.
const Programs = "WATA_TEST_POSTGRES_BIN"

// Server is a PostgreSQL of a test's own, stopped at its end. It is reached by a socket in a folder, never over a network.
type Server struct {
	Data, Sockets string // its folders

	t        testing.TB
	programs string
	running  *exec.Cmd
}

// Start makes one with these settings, and starts it. Without the programs the test is passed over, unless
// WATA_TEST_REQUIRE_LIVE says that this run is meant to use them (CI's).
func Start(t testing.TB, settings map[string]string) *Server {
	t.Helper()
	s := ServerIn(t, filepath.Join(t.TempDir(), "data"))
	s.Do("initdb", "-D", s.Data, "-U", "wata", "-A", "trust", "-E", "UTF8", "--no-locale", "--no-sync")
	s.Configure(map[string]string{"listen_addresses": "", "unix_socket_directories": s.Sockets, "fsync": "off"})
	s.Configure(settings)
	s.Run()
	return s
}

// ServerIn is one whose folder of data is made otherwise, a copy of another's. It is not running yet.
func ServerIn(t testing.TB, data string) *Server {
	t.Helper()
	programs := os.Getenv(Programs)
	if programs == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal(Programs + " names no folder, and this run is meant to use PostgreSQL's programs")
		}
		t.Skip(Programs + " names no folder of PostgreSQL's programs")
	}
	sockets, err := os.MkdirTemp("", "pg") // not the test's own: a socket's path is a hundred characters long at most
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Data: data, Sockets: sockets, t: t, programs: programs}
	t.Cleanup(func() {
		s.Stop()
		_ = os.RemoveAll(sockets)
	})
	return s
}

// Do runs one of PostgreSQL's programs to its end.
func (s *Server) Do(program string, arguments ...string) {
	s.t.Helper()
	if said, err := s.command(program, arguments...).CombinedOutput(); err != nil {
		s.t.Fatalf("%s: %v\n%s", program, err, said)
	}
}

func (s *Server) command(program string, arguments ...string) *exec.Cmd {
	c := exec.CommandContext(context.Background(), filepath.Join(s.programs, program), arguments...)
	c.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC") // a Mac's PostgreSQL does not start in some locales
	return c
}

// Configure adds settings to those of its file: they hold from its next start.
func (s *Server) Configure(settings map[string]string) {
	s.t.Helper()
	file, err := os.OpenFile(filepath.Join(s.Data, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	for name, value := range settings {
		if _, err := fmt.Fprintf(file, "%s = '%s'\n", name, strings.ReplaceAll(value, "'", "''")); err != nil {
			s.t.Fatal(err)
		}
	}
}

// Run starts it, and waits until it answers.
func (s *Server) Run() {
	s.t.Helper()
	log, err := os.OpenFile(s.Data+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	defer log.Close()
	s.running = s.command("postgres", "-D", s.Data)
	s.running.Stdout, s.running.Stderr = log, log
	if err := s.running.Start(); err != nil {
		s.t.Fatal(err)
	}
	for since := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		c, err := pgx.Connect(s.t.Context(), s.DSN())
		if err == nil {
			_ = c.Close(s.t.Context())
			return
		}
		if time.Since(since) > 30*time.Second {
			said, _ := os.ReadFile(s.Data + ".log")
			s.t.Fatalf("PostgreSQL does not start: %v\n%s", err, said)
		}
	}
}

// Stop stops it as a server that is stopped does, whoever is connected. One that does not run is left alone.
func (s *Server) Stop() {
	s.end(syscall.SIGINT)
}

func (s *Server) end(signal syscall.Signal) {
	if s.running == nil {
		return
	}
	_ = s.running.Process.Signal(signal)
	ended := make(chan struct{})
	go func() {
		_ = s.running.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		_ = s.running.Process.Kill()
		s.t.Error("PostgreSQL did not stop within 30 s")
	}
	s.running = nil
}

// DSN is its address.
func (s *Server) DSN() string {
	return "postgres://wata@/postgres?" + url.Values{"host": {s.Sockets}}.Encode()
}

// Database is the one it holds, for what a test opens on it.
func (s *Server) Database() *Database { return &Database{dsn: s.DSN(), schema: "public"} }

// SQL runs a command, and gives the first value it answers as a text, "" for none.
func (s *Server) SQL(sql string, arguments ...any) string {
	s.t.Helper()
	ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
	defer end()
	c, err := pgx.Connect(ctx, s.DSN())
	if err != nil {
		s.t.Fatal(err)
	}
	defer c.Close(ctx)
	var said *string
	if err := c.QueryRow(ctx, sql, arguments...).Scan(&said); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.t.Fatalf("%s: %v", sql, err)
	}
	if said == nil {
		return ""
	}
	return *said
}

// Set changes a setting while it runs, for all that is connected.
func (s *Server) Set(name, value string) {
	s.t.Helper()
	s.SQL("ALTER SYSTEM SET " + pgx.Identifier{name}.Sanitize() + " = '" + strings.ReplaceAll(value, "'", "''") + "'")
	s.SQL("SELECT pg_reload_conf()::text")
}
