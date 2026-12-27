package replica

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/cluster"
)

// made is a machine whose database never answers.
type made struct {
	hangs  bool          // it says nothing until it is given up
	starts func() error  // nil accepts
	stops  func() error  // nil stops it
	copies func() error  // nil makes one
	takes  time.Duration // for a copy

	asked, started, copied int
}

func (m *made) Running(ctx context.Context) (bool, error) {
	m.asked++
	if m.hangs {
		<-ctx.Done()
		return false, ctx.Err()
	}
	return false, nil
}

func (m *made) Start(context.Context) error {
	m.started++
	if m.starts != nil {
		return m.starts()
	}
	return nil
}

func (m *made) Stop(context.Context) error {
	if m.stops != nil {
		return m.stops()
	}
	return nil
}

func (m *made) Copy(ctx context.Context, into, _ string) error {
	m.copied++
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.takes):
	}
	if m.copies != nil {
		return m.copies()
	}
	return errors.Join(os.Mkdir(into, 0o700), os.WriteFile(filepath.Join(into, "postgresql.conf"), nil, 0o600))
}

// lets is the leader's database, which lets a copy in.
func lets(context.Context, string) (net.Conn, error) {
	here, there := net.Pipe()
	go func() {
		defer there.Close()
		if _, err := there.Read(make([]byte, 512)); err == nil {
			_, _ = there.Write([]byte("R"))
		}
	}()
	return here, nil
}

// goesOn has a server follow another one for so long, and gives the lines that its keeper wrote.
func (m *made) goesOn(t *testing.T, dial func(context.Context, string) (net.Conn, error), long time.Duration) (log string) {
	t.Helper()
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var said bytes.Buffer
		k := New("srv1", Place{Data: filepath.Join(folder, "postgresql", "data"), Socket: folder, Link: folder, Inside: folder, User: "wata", Kept: folder}, m, Others{Dial: dial},
			slog.New(slog.NewTextHandler(&said, nil)))
		k.Carry(cluster.Orders{Follow: "srv2"}, []string{"srv2"})
		for began := time.Now(); time.Since(began) < long; time.Sleep(turnEvery) {
			k.turn(t.Context())
		}
		k.abandons()
		log = said.String()
	})
	return log
}

// Stopped by hand, the database does not start: a copy of it, made again, would not either.
func TestAServerThatIsStoppedByHandIsNotCopiedAgain(t *testing.T) {
	t.Parallel()
	m := &made{takes: 4 * time.Minute, starts: func() error { return ErrStopped }}
	log := m.goesOn(t, lets, time.Hour)
	if m.copied != 1 || strings.Count(log, "\n") > 5 || !strings.Contains(log, "stopped by hand") {
		t.Errorf("%d copies:\n%s", m.copied, log)
	}
	if m.asked > 3700 {
		t.Errorf("Docker is asked %d times in an hour", m.asked)
	}
}

// A copy may be of no use each time. The leader is not to send all that it has every five minutes for that.
func TestACopyThatIsOfNoUseIsMadeAgainLessAndLessOften(t *testing.T) {
	t.Parallel()
	m := &made{takes: 4 * time.Minute}
	if m.goesOn(t, lets, 2*time.Hour); m.copied < 6 || m.copied > 10 {
		t.Errorf("%d copies in two hours", m.copied)
	}
	m = &made{copies: func() error { return io.EOF }}
	log := m.goesOn(t, lets, time.Hour)
	if m.copied < 12 || m.copied > 20 || !strings.Contains(log, "the copy failed, and is tried again: EOF") {
		t.Errorf("%d copies that fail in an hour", m.copied)
	}
	if over := strings.Count(log, "over: the copy failed"); over > m.copied {
		t.Errorf("%d copies fail, and it is said %d times that this is over:\n%s", m.copied, over, log)
	}
	// One that comes to its end and cannot be made to follow, on a disk that is full, is one that failed.
	m = &made{copies: func() error { return nil }}
	if log = m.goesOn(t, lets, time.Hour); m.copied < 12 || m.copied > 20 || !strings.Contains(log, "the copy failed, and is tried again: ") {
		t.Errorf("%d copies that cannot be readied in an hour:\n%s", m.copied, log)
	}
	// Without a leader to copy, nothing failed: it is copied as soon as there is one.
	m = &made{}
	began := time.Time{}
	log = m.goesOn(t, func(ctx context.Context, name string) (net.Conn, error) {
		if began.IsZero() {
			began = time.Now()
		}
		if time.Since(began) < 50*time.Minute {
			return nil, io.EOF
		}
		return lets(ctx, name)
	}, 50*time.Minute+10*time.Second)
	if m.copied != 1 || strings.Contains(log, "failed") || strings.Count(log, "is waited for") != 2 { // and once more as it is over
		t.Errorf("%d copies:\n%s", m.copied, log)
	}
}

// The leader changes while its database is on its way: what came of it is of no use, and as large as the disk may be small.
func TestACopyThatIsCutShortLeavesNothing(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	at := filepath.Join(folder, "data")
	k := New("srv1", Place{Data: at, Socket: folder, Link: folder, Inside: folder, User: "wata", Kept: folder}, &half{}, Others{Dial: lets}, slog.New(slog.DiscardHandler))
	if err := k.copiesFrom(t.Context(), "srv2", "a test"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); !exists(k.beside("new")); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it did not begin")
		}
	}
	k.abandons()
	if left, err := os.ReadDir(folder); err != nil || len(left) > 0 {
		t.Errorf("%v %v", left, err)
	}
}

// half is a machine whose copy never ends.
type half struct{ made }

func (*half) Copy(ctx context.Context, into, _ string) error {
	if err := errors.Join(os.Mkdir(into, 0o700), os.WriteFile(filepath.Join(into, "PG_VERSION"), []byte("16"), 0o600)); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

// A copy that took an hour is not to be made again because Docker did not stop what it takes the place of.
func TestAWholeCopyWaitsUntilItCanBePutInItsPlace(t *testing.T) {
	t.Parallel()
	refuses := 5
	m := &made{takes: time.Hour, stops: func() error {
		if refuses--; refuses >= 0 {
			return io.EOF
		}
		return nil
	}}
	if log := m.goesOn(t, lets, time.Hour+30*time.Second); m.copied != 1 || m.started == 0 || strings.Count(log, "the copy is whole") != 1 {
		t.Errorf("%d copies:\n%s", m.copied, log)
	}
}

// Docker that hangs holds the keeper. The lead goes to the server that says it: its database answers nobody.
func TestADatabaseIsSaidSilentWhateverTheKeeperWaitsFor(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	if err := errors.Join(os.Mkdir(filepath.Join(folder, "data"), 0o700), os.WriteFile(filepath.Join(folder, "data/postgresql.conf"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		m := &made{hangs: true}
		k := New("srv1", Place{Data: filepath.Join(folder, "data"), Socket: folder, Link: folder, Inside: folder, User: "wata", Kept: folder}, m, Others{Dial: lets}, slog.New(slog.DiscardHandler))
		k.Carry(cluster.Orders{Leads: true}, nil)
		ctx, end := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() { defer close(over); k.turn(ctx) }()
		time.Sleep(silentFor / 2)
		if now := k.Look(); now.Silent || !now.Primary {
			t.Errorf("%+v", now)
		}
		time.Sleep(silentFor)
		if now := k.Look(); !now.Silent || !now.Primary {
			t.Errorf("%+v", now)
		}
		end()
		<-over
	})
}

// Each install leaves all of var/lib to root alone. What copies the database is not root, and goes through the folder above the
// data: a server where a release was installed since its first copy could never be copied to again.
func TestTheUserOfPostgresEntersTheFolderOfItsCopy(t *testing.T) {
	above := filepath.Join(t.TempDir(), "postgresql")
	if err := os.Mkdir(above, 0o700); err != nil {
		t.Fatal(err)
	}
	// What the container would run is run here, on the folder itself, with stand-ins for what its image alone has.
	dockers(t, `case "$1" in
inspect) printf 'postgres:16-alpine\n/run/wata-leader|/run/wata-postgres/leader\n' ;;
run)
	while [ "$1" != -ec ]; do shift; done
	install() { mkdir "`+above+`/data.new"; }
	script=$(printf '%s' "$2" | sed 's/exec su-exec/seen/')
	seen() { ls -ld "`+above+`" > "`+above+`/seen"; }
	set -- "`+above+`/data.new" slot
	eval "$script" ;;
esac
`)
	if err := (Container{Name: "postgres"}).Copy(t.Context(), filepath.Join(above, "data.new"), "slot"); err != nil {
		t.Fatal(err)
	}
	if seen, err := os.ReadFile(filepath.Join(above, "seen")); err != nil || !strings.HasPrefix(string(seen), "drwx--x--x") {
		t.Errorf("as the copy begins: %s %v", seen, err)
	}
}

// dockers puts a program in the place of docker, and gives the file that it writes what it is asked in.
func dockers(t *testing.T, script string) (asked string) {
	t.Helper()
	folder := t.TempDir()
	asked = filepath.Join(folder, "asked")
	if err := os.WriteFile(filepath.Join(folder, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> '"+asked+"'\n"+script), 0o700); err != nil { //nolint:gosec // it is run
		t.Fatal(err)
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	return asked
}

func TestWhatDockerSaysOfAContainer(t *testing.T) {
	c := Container{Name: "postgres"}
	for _, one := range []struct {
		script string
		runs   bool
		fails  string
	}{
		{"echo true", true, ""},
		{"echo false", false, ""},
		{"echo 'WARNING: the configuration file cannot be read' >&2; echo true", true, ""},
		{"echo 'Error: No such object: postgres' >&2; exit 1", false, ""},
		{"echo 'error: no such object: postgres' >&2; exit 1", false, ""},
		{"echo 'Error response from daemon: No such container: postgres' >&2; exit 1", false, ""},
		{"echo 'Cannot connect to the Docker daemon' >&2; exit 1", false, "Cannot connect"},
		{"echo 'failed to connect to the docker API at unix:///var/run/docker.sock: dial unix /var/run/docker.sock: connect: no such file or directory' >&2; exit 1", false, "failed to connect"},
	} {
		dockers(t, one.script)
		if runs, err := c.Running(t.Context()); runs != one.runs || (err == nil) != (one.fails == "") || err != nil && !strings.Contains(err.Error(), one.fails) {
			t.Errorf("%s: %t, %v", one.script, runs, err)
		}
	}
	asked := dockers(t, "echo 'Error response from daemon: No such container: postgres' >&2; exit 1")
	if err := c.Stop(t.Context()); err != nil {
		t.Errorf("what is not there is stopped: %v", err)
	}
	if err := c.Start(t.Context()); err == nil || !strings.Contains(err.Error(), "docker start: it is not there") {
		t.Errorf("%v", err)
	}
	dockers(t, "echo 'dial unix /var/run/docker.sock: connect: no such file or directory' >&2; exit 1")
	if err := c.Stop(t.Context()); err == nil {
		t.Error("a container is stopped by a Docker that is not there: its data would be moved from under it")
	}
	c.Stopped = asked // any file
	if err := c.Start(t.Context()); !errors.Is(err, ErrStopped) {
		t.Errorf("%v", err)
	}
	if text, _ := os.ReadFile(asked); strings.Count(string(text), "start postgres") != 1 {
		t.Errorf("started all the same: %s", text)
	}
}

func TestADockerThatHangsIsGivenUp(t *testing.T) {
	dockers(t, "sleep 20") // and what it began goes on, its answer open
	began := time.Now()
	_, err := Container{}.docker(t.Context(), 200*time.Millisecond, "inspect")
	if took := time.Since(began); err == nil || !strings.Contains(err.Error(), "docker inspect: no answer in 0 s") || took > endsWithin+2*time.Second {
		t.Errorf("after %s: %v", took, err)
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, err := (Container{}).docker(ctx, 0, "run"); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

func TestACopyLeavesNoContainerNorVolume(t *testing.T) {
	c := Container{Name: "postgres"}
	asked := dockers(t, `case "$1" in inspect) printf 'postgres:16\n/run/wata-leader|/run/wata-postgres/leader\n';; run) echo 'no room' >&2; exit 1;; esac`)
	if err := c.Copy(t.Context(), "/app/wata/var/lib/postgresql/data.new", "wata_srv1"); err == nil || !strings.Contains(err.Error(), "no room") {
		t.Errorf("%v", err)
	}
	text, _ := os.ReadFile(asked)
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	const removed = "rm --force --volumes postgres-copy"
	if len(lines) < 4 || lines[1] != removed || lines[len(lines)-1] != removed || !strings.Contains(lines[2], "--volume /app/wata/var/lib/postgresql:/copy --volume /run/wata-postgres/leader:/run/wata-leader") {
		t.Errorf("%q", lines)
	}
}
