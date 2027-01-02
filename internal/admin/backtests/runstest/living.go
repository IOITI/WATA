package runstest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/nightly"
	"github.com/IOITI/wata/internal/admin/paper"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// Living is a life lived in Go: the service, over a folder of its own.
type Living struct {
	*backtests.Runs

	paper   *paper.Trading
	nightly *nightly.Backtests

	root  string // it holds config.json, and the folders of the scripts, of the prices and of the backtests
	told  *Life
	code  string
	stop  func()
	holds *database // WATA's, for what asks for runs by itself

	mu       sync.Mutex
	now      time.Time
	fails    string
	heard    []string
	programs map[string]*standIn
	numbered uint32
	mute     string   // why nothing can be said on Telegram
	judged   []string // the runs the AI agent gave a verdict on, nil when they cannot be read
}

// Begin is where a life starts from: its folder holds the scripts and its configuration.
func Begin(t *testing.T, of *World, told *Life) (*Living, error) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		return nil, err
	}
	for path, content := range of.Scripts {
		if err := write(filepath.Join(root, "ta", path), content); err != nil {
			return nil, err
		}
	}
	if config, is := of.Configs[told.Config]; is {
		if err := write(filepath.Join(root, "config.json"), config); err != nil {
			return nil, err
		}
	}
	l := &Living{
		root: root, told: told, code: "today", programs: map[string]*standIn{}, judged: []string{},
		now: time.Date(2026, 10, 19, 20, 0, 0, 0, time.UTC),
	}
	l.holds = &database{life: l, of: &pyjson.Object{}}
	return l, nil
}

// born makes the service, and what asks it for runs by itself.
func (l *Living) born() {
	log := slog.New(hearing{l})
	l.Runs = backtests.New(backtests.Options{
		Folder: filepath.Join(l.root, "backtests"), Prices: filepath.Join(l.root, "prices"), Config: filepath.Join(l.root, "config.json"),
		Data: l.told.Data, Code: l.code, Scripts: pine.NewScripts(filepath.Join(l.root, "ta")),
		Workers: l.told.Workers, Queued: l.told.Queued, Longest: l.told.Longest, AnswersKept: l.told.Kept, Log: log,
		Publish: func(kind string, data *pyjson.Object) { l.hear("published " + kind + " " + Text(data)) },
		Start:   l.start,
		Now: func() time.Time {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.now
		},
		Random: l,
		Kernel: process.Kernel{Container: filepath.Join(l.root, "cgroup")},
	})
	l.Queued = l.told.Queued // none at all is a limit too
	l.OnFinished(func(id string, state backtests.State, request *pyjson.Object) error {
		name := request.Get("name")
		if name == nil {
			name = "None"
		}
		l.hear(fmt.Sprintf("told %s %s %s", id, state, name))
		if l.told.Deaf {
			return errors.New("nobody listens")
		}
		return nil
	})
	if l.told.Kinds != nil {
		digest := ""
		if known := l.told.Kinds["digest"]; known != nil {
			digest = *known
		}
		l.TypeDays(func(_ context.Context, first, last pytime.Date) (*pyjson.Object, error) {
			if why := l.told.Kinds["fails"]; why != nil {
				return nil, errors.New(*why)
			}
			return pyjson.Obj("thresholds", pyjson.TextOrNull(digest), "first", first.String(), "last", last.String()), nil
		}, func() string { return digest })
	}
	if l.told.Evening {
		l.evenings(log)
	}
}

// Work makes the service, when it is not yet, and has it at work until Stop.
func (l *Living) Work() {
	if l.Runs == nil {
		l.born()
	}
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() {
		defer close(over)
		l.Runs.Work(ctx)
	}()
	l.stop = func() {
		cancel()
		<-over
	}
}

// Stop stops it, as the admin does.
func (l *Living) Stop() { l.stop() }

// Busy says how many programs run.
func (l *Living) Busy() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.programs)
}

// ── what the service is given ──

// Read gives the runs their numbers, in turn.
func (l *Living) Read(id []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.numbered++
	return copy(id, binary.BigEndian.AppendUint32(nil, l.numbered)[1:]), nil
}

// standIn stands for a program: it ends when a step says so, or when the service stops it.
type standIn struct {
	life  *Living
	name  string
	ended chan struct{}
	exit  process.Exit
}

func (p *standIn) Ended() <-chan struct{} { return p.ended }
func (p *standIn) Exit() process.Exit     { return p.exit }
func (p *standIn) Kill()                  { p.end(-9) }
func (p *standIn) Terminate() {
	p.life.hear("asked " + p.name + " to stop")
	p.end(-15)
}

func (p *standIn) end(exit process.Exit) {
	p.life.mu.Lock()
	defer p.life.mu.Unlock()
	delete(p.life.programs, p.name)
	p.exit = exit
	close(p.ended)
}

// modules are what Python runs for each of WATA's programs.
var modules = map[string]string{"wata-backtest": "src.backtest.run", "wata-turbo-model": "src.backtest.turbo_model"}

func (l *Living) start(name string, arguments []string, output string) (backtests.Child, error) {
	folder := "measure"
	said := []string{modules[name]}
	for i := 0; i < len(arguments); i++ {
		switch arguments[i] {
		case "--run":
			folder = filepath.Base(arguments[i+1])
		case "--code": // the digest, which a Python program works out by itself
			i++
			continue
		}
		said = append(said, l.there(arguments[i]))
	}
	l.hear("started " + Text(said))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails != "" {
		return nil, errors.New(l.fails)
	}
	file, err := os.OpenFile(output, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	program := &standIn{life: l, name: folder, ended: make(chan struct{})}
	l.programs[folder] = program
	_, err = file.WriteString("started\n")
	return program, err
}

// ── what is heard of it, and what it leaves ──

// hear adds a line to what is heard of a step.
func (l *Living) hear(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard = append(l.heard, line)
}

// hearing is a log heard among the rest.
type hearing struct{ life *Living }

func (h hearing) Handle(_ context.Context, record slog.Record) error {
	level := record.Level.String()
	if record.Level == slog.LevelWarn {
		level = "WARNING"
	}
	h.life.hear(level + " " + record.Message)
	return nil
}
func (h hearing) Enabled(context.Context, slog.Level) bool { return true }
func (h hearing) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h hearing) WithGroup(string) slog.Handler            { return h }

// there is a text without the folder of this life.
func (l *Living) there(of string) string {
	return reference.Uncounted(strings.ReplaceAll(of, l.root, "<root>"))
}

func (l *Living) folders() []string {
	var names []string
	entries, _ := os.ReadDir(filepath.Join(l.root, "backtests", "runs"))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// tree is every file of the backtests.
func (l *Living) tree() map[string]string {
	files := map[string]string{}
	base := filepath.Join(l.root, "backtests")
	_ = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, _ := filepath.Rel(base, path)
		if strings.Contains(name, "_signal_cache") { // told by its size: read here, it would be the one read last, on Linux
			about, err := entry.Info()
			if err == nil {
				files[name] = fmt.Sprintf("%d bytes", about.Size())
			}
			return err
		}
		content, err := os.ReadFile(path)
		files[name] = reference.Uncounted(string(content))
		return err
	})
	return files
}

func write(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
