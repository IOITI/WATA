package admin

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/cluster"
	"github.com/IOITI/wata/internal/elsewhere"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
)

// awayProgram has the program that follows it run on the server that waits.
const awayProgram = "wata-away"

// onTheOther is what stands before a program to have it run on the server that is ready to take over, its console being of this
// one's release: nothing while there is none.
func onTheOther(places []string) []string { return away(places) }

// studyOnTheOther is the same for a study, whose answer somebody waits for: it waits less for the copy there, only where that
// console has the memory for it, and is started here by who asked for it, once this one has.
func studyOnTheOther(places []string, answer string, roomMB int) []string {
	return away(places, "--answer", answer, "--within", studyWaits.String(), "--room-mb", strconv.Itoa(roomMB), "--or-say")
}

// studyWaits is how long a study waits there for what this server had when it was asked: the files are copied within seconds.
const studyWaits = 10 * time.Second

func away(places []string, more ...string) []string {
	ctx, end := context.WithTimeout(context.Background(), time.Second)
	defer end()
	s, err := cluster.Agent{Folder: sockets()}.State(ctx)
	if err != nil || !s.Leads || s.Ready == "" {
		return nil
	}
	own := s.Reached[s.Ready].Own
	if own == nil || own.Machine == nil {
		return nil
	}
	version := program.Version()
	for _, one := range own.Machine.Containers {
		if one.Name != "admin1" || one.State != "running" || one.Release != version {
			continue
		}
		path, err := program.Beside(awayProgram)
		if err != nil {
			return nil
		}
		command := []string{path, "--socket", filepath.Join(sockets(), elsewhere.Socket), "--files", "settings,history"}
		for _, place := range places {
			command = append(command, "--place", place)
		}
		return append(append(command, more...), "--")
	}
	return nil
}

// forTheLeader runs the backtests and the studies of the server that leads, while this one waits. over ends them.
func (s *Settings) forTheLeader(ctx context.Context, log *slog.Logger) (over func(), err error) {
	at := filepath.Join(sockets(), elsewhere.HostSocket)
	if _, err := os.Stat(filepath.Dir(at)); err != nil {
		return func() {}, nil //nolint:nilerr // a server that no agent runs on
	}
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", at)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(at, 0o600); err != nil {
		return nil, errors.Join(err, socket.Close())
	}
	ctx, end := context.WithCancel(ctx)
	agent := cluster.Agent{Folder: sockets()}
	base := copied{log: log}
	answers := backtests.New(backtests.Options{Folder: s.Backtests, AnswersKept: new(int64(s.AnswersKept) << 20), Log: log})
	host := &elsewhere.Host{
		Version: program.Version(), Database: base.holds, Unbroken: base.unbroken, Log: log, Memory: process.Kernel{}.ContainerMemory,
		After: answers.PruneNowAndThen, // of the Pine runner, which the leader's console prunes on its own disk alone
		Files: func(ctx context.Context, set string) (time.Time, error) {
			s, err := agent.State(ctx)
			if err != nil {
				return time.Time{}, err
			}
			return s.Files[set].At, nil
		},
		Hurry: func(ctx context.Context, set string) (time.Time, error) {
			var ordered struct {
				At time.Time `json:"at"`
			}
			err := agent.Ask(ctx, "/copy", struct {
				Name string `json:"name"`
			}{set}, &ordered)
			return ordered.At, err
		},
		Start: func(name string, arguments []string, output string) (elsewhere.Child, error) {
			path, err := program.Beside(name)
			if err != nil {
				return nil, err
			}
			child, err := process.Start(slices.Concat([]string{path}, arguments), program.Root(), output)
			if err != nil {
				return nil, err
			}
			return child, nil
		},
	}
	server := &http.Server{Handler: host.Handler(ctx), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(socket) }()
	return func() {
		end()
		_ = server.Close()
		host.Wait()
		base.close()
	}, nil
}

// copied is this server's database, a copy, opened once it is first asked for.
type copied struct {
	log *slog.Logger
	mu  sync.Mutex
	db  *postgres.DB
}

func (c *copied) holds(ctx context.Context, written string) (bool, error) {
	db, err := c.open()
	if err != nil {
		return false, err
	}
	return db.Holds(ctx, written)
}

func (c *copied) unbroken(ctx context.Context) (string, error) {
	db, err := c.open()
	if err != nil {
		return "", err
	}
	return db.Unbroken(ctx)
}

func (c *copied) open() (*postgres.DB, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		config, err := program.Config()
		if config == nil {
			return nil, cmp.Or(err, errors.New("There is no configuration to read the database by."))
		}
		if c.db, err = postgres.ForLooking(config, 1, c.log); err != nil {
			return nil, err
		}
	}
	return c.db, nil
}

func (c *copied) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != nil {
		c.db.Close()
	}
}
