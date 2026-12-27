package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
)

// Two whole servers but for WATA's programs: their agents, the link between them, their real databases and their files.

// holds gives a server a PostgreSQL 16 of its own.
func (s *server) holds(data bool) *postgrestest.Machine {
	m := postgrestest.NewMachine(s.t, data)
	s.keeps = func(others replica.Others) Database {
		at := replica.Place{Data: m.Data, Socket: m.Socket, Link: m.Link, Inside: m.Link, User: "wata", Kept: s.folder}
		return replica.New(s.name, at, m, others, slog.New(slog.NewTextHandler(s.log, nil)))
	}
	return m
}

func (s *server) keepsFile(name, text string) {
	s.t.Helper()
	at := filepath.Join(s.base, name)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) file(name string) string {
	text, _ := os.ReadFile(filepath.Join(s.base, name))
	return string(text)
}

func TestTwoWholeServers(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv-1"), newServer(t, "srv-2")
	one, two := a.holds(true), b.holds(false)
	bucket := &sheet{}
	a.keepsFile("etc/config.json", `{"of": 1}`)
	a.keepsFile("var/lib/backtests/runs/r/summary.json", "run")
	a.creates(ByBucket)
	a.run(bucket, nil)
	until(t, "srv-1 leads", a.acts)
	until(t, "its database answers", func() bool { _, err := one.Asks("SELECT '1'"); return err == nil })
	wrote := func(m *postgrestest.Machine, sql string) {
		t.Helper()
		if _, err := m.Asks(sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	wrote(one, "CREATE TABLE kept (n int)")
	b.comes(a, false)
	b.run(bucket, nil)
	until(t, "srv-2 is ready", func() bool { return a.state().Ready == "srv-2" })
	until(t, "srv-2 holds the files", func() bool {
		return b.file("etc/config.json") == `{"of": 1}` && b.file("var/lib/backtests/runs/r/summary.json") == "run" && !b.state().Files["history"].At.IsZero()
	})
	for n := range 20 {
		wrote(one, fmt.Sprintf("INSERT INTO kept VALUES (%d)", n))
	}

	// The server dies at once, its database with it.
	if err := one.Kill(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.stop()
	began := time.Now()
	until(t, "srv-2 leads", b.acts)
	t.Logf("srv-2 leads %s after the end of srv-1, of which %s are the rules'", time.Since(began).Round(10*time.Millisecond), swift.Wait)
	if said, err := two.Asks("SELECT count(*)::text FROM kept"); err != nil || said != "20" {
		t.Errorf("%s rows of 20 that were confirmed: %v", said, err)
	}
	wrote(two, "INSERT INTO kept VALUES (100)")
	b.keepsFile("etc/config.json", `{"of": 2, "changed": true}`)

	// It comes back, copies what it missed, then is given the lead again: nothing is copied for that.
	a.run(bucket, nil)
	until(t, "srv-1 is ready", func() bool { return b.state().Ready == "srv-1" })
	until(t, "it has the files of now", func() bool { return a.file("etc/config.json") == `{"of": 2, "changed": true}` })
	if a.acts() {
		t.Error("the one before leads again by itself")
	}
	if err := a.tell("/lead", switched{false}, nil); err != nil {
		t.Fatal(err)
	}
	began = time.Now()
	until(t, "srv-1 leads", a.acts)
	t.Logf("the lead was given in %s", time.Since(began).Round(10*time.Millisecond))
	if s := a.state(); s.Term != 3 || s.History[len(s.History)-1].How != cluster.Given || !s.Database.Primary {
		t.Errorf("%+v", s)
	}
	if said, err := one.Asks("SELECT count(*)::text FROM kept"); err != nil || said != "21" {
		t.Errorf("%s rows of 21: %v", said, err)
	}
	until(t, "srv-2 is ready again", func() bool { return a.state().Ready == "srv-2" })
	if copied, _ := filepath.Glob(two.Data + ".before-*"); len(copied) != 0 {
		t.Errorf("a server that gave the lead in order was copied again: %v", copied)
	}
}
