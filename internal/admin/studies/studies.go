// Package studies starts the Pine studies Claude's tools ask and the rule checks' run tests: the program wata-study run as
// a child of the console, one at a time, with its own Node heap and time limit, so that a script that loops or a long run
// never holds the console's own answers.
//
// A study waits a little for the one before; it is refused when the container is short of memory (the backtest beside it,
// its runner) or when the hour's minutes of studies are spent (an agent that loops all night). The child gives way to the
// trading services and is the first the kernel stops when memory runs out.
package studies

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/elsewhere"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Modes are the studies there are.
var Modes = []string{"check", "run", "signals", "rule", "view"}

const (
	waitFor = 15 * time.Second // how long a study waits for the one before it
	// grace is beyond the study's own time limit: the program's and Node's start, reading the bars.
	grace   = 20 * time.Second
	farther = 40 * time.Second // Farther, much more than it takes
	// marginMB is the free memory a study needs beside its Node heap.
	marginMB = 128
	megabyte = 1024 * 1024
)

// Child is a study's program while it runs: *process.Child.
type Child interface {
	Ended() <-chan struct{}
	Exit() process.Exit
	Kill()
}

// Settings are where the studies work and what they may use.
type Settings struct {
	Folder      string // where a study's request and answer pass
	Scripts     string // the Technical Analysis folder
	Prices      string // the price history folder
	SignalCache string // the runner's answers kept, shared with the backtests
	MemoryMB    int
	Timeout     time.Duration
	PerHour     int    // minutes of studies an hour may take
	Node        string // "node" when empty
	// Data is where Capital.com's and Saxo's bars are read: the database of the configuration ("database", the usual), or
	// files:<folder>.
	Data string
	// Before is what stands before a study's program to have it run on another server, given the files that it reads and writes,
	// the one of its answer and the megabytes of memory that it needs: nothing when none is ready. It ends with the code
	// elsewhere.Here when the study is to run here after all. nil: always here.
	Before func(places []string, answer string, roomMB int) []string
}

// Service makes the studies. New makes one; a test replaces what it needs of its fields before the first study.
type Service struct {
	Settings
	Start  func(command []string, folder, output string) (Child, error)
	Memory func() (process.Usage, bool) // the container's
	Kills  func() (int, bool)           // of the container's programs, for memory
	Now    func() time.Time
	Wait   time.Duration // for the study before
	Grace  time.Duration
	// Farther is what a study may take on another server beside its own time: to be sent, to wait for the copy there, to be brought
	// back.
	Farther time.Duration

	one     chan struct{} // held while a study runs
	mu      sync.Mutex
	spent   []spent // the studies of the last hour
	running Child
}

type spent struct {
	ended time.Time
	took  time.Duration
}

// New is the studies' service.
func New(settings Settings) *Service {
	if settings.Node == "" {
		settings.Node = "node"
	}
	if settings.Data == "" {
		settings.Data = "database"
	}
	kernel := process.Kernel{}
	return &Service{
		Settings: settings,
		Start: func(command []string, folder, output string) (Child, error) {
			child, err := process.Start(command, folder, output)
			if err != nil {
				return nil, err
			}
			return child, nil
		},
		Memory: kernel.ContainerMemory, Kills: kernel.Kills, Now: time.Now, Wait: waitFor, Grace: grace, Farther: farther,
		one: make(chan struct{}, 1),
	}
}

// Busy says whether a study is running: a restart of the console would stop it.
func (s *Service) Busy() bool { return len(s.one) > 0 }

// Spent is how long the studies of the last hour took.
func (s *Service) Spent() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	hourAgo := s.Now().Add(-time.Hour)
	for len(s.spent) > 0 && !s.spent[0].ended.After(hourAgo) {
		s.spent = s.spent[1:]
	}
	var total time.Duration
	for _, one := range s.spent {
		total += one.took
	}
	return total
}

func (s *Service) time() error {
	if s.Spent() >= time.Duration(s.PerHour)*time.Minute {
		return refuse.NotPossiblef("The studies of the last hour took %d minutes, all they may "+
			"(admin.mcp.study_minutes_per_hour): wait, or read what was studied", s.PerHour)
	}
	return nil
}

// room is what a study that runs here needs.
func (s *Service) room() error {
	if found, known := s.Memory(); known {
		if free := float64(found.Limit-found.Used) / megabyte; free < float64(s.MemoryMB+marginMB) {
			return refuse.NotPossiblef("The admin has %s MB of memory free, a study needs %d: "+
				"a backtest is running, try again once it is done", pynum.Fixed(free, 0), s.MemoryMB+marginMB)
		}
	}
	return nil
}

// Study is the study's answer: ok and its findings, or ok false and where the script fails. One given up (ctx) stops.
func (s *Service) Study(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error) {
	if !slices.Contains(Modes, mode) {
		return nil, refuse.NotPossiblef("A study is one of %s", strings.Join(Modes, ", "))
	}
	wait := time.NewTimer(s.Wait)
	defer wait.Stop()
	select {
	case s.one <- struct{}{}:
	case <-wait.C:
		return nil, refuse.NotPossiblef("Another study is running: try again in a minute")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.one }()
	if err := s.time(); err != nil {
		return nil, err
	}
	return s.run(ctx, mode, request)
}

func (s *Service) run(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error) {
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		return nil, err
	}
	random := make([]byte, 4)
	rand.Read(random) //nolint:errcheck // it cannot fail
	name := filepath.Join(s.Folder, mode+"-"+hex.EncodeToString(random))
	requestPath, out, log := name+".request.json", name+".out.json", name+".log"
	var before []string
	if s.Before != nil && mode != "check" { // which reads nothing, and is over before it would be sent
		before = s.Before([]string{requestPath, out}, out, s.MemoryMB+marginMB)
	}
	if len(before) == 0 {
		if err := s.room(); err != nil {
			return nil, err
		}
	}
	text, err := pyjson.Marshal(request, pyjson.Style{})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(requestPath, text, 0o644); err != nil { //nolint:gosec // read by the child beside
		return nil, err
	}
	started := s.Now()
	defer func() {
		s.mu.Lock()
		s.running = nil
		ended := s.Now()
		s.spent = append(s.spent, spent{ended, ended.Sub(started)})
		s.mu.Unlock()
		for _, path := range []string{requestPath, out, log} {
			_ = os.Remove(path)
		}
	}()

	studyProgram, err := program.Beside("wata-study")
	if err != nil {
		return nil, err
	}
	command := []string{
		studyProgram, mode, "--request", requestPath, "--out", out,
		"--memory-mb", strconv.Itoa(s.MemoryMB), "--timeout", strconv.Itoa(int(s.Timeout / time.Second)), "--node", s.Node,
		"--root", s.Scripts, "--prices", s.Prices, "--signal-cache", s.SignalCache, "--data", s.Data,
	}
	if len(before) > 0 {
		answer, err := s.made(ctx, append(before, command...), out, log, s.Timeout+s.Grace+s.Farther)
		if !errors.Is(err, errHere) {
			return answer, err
		}
		if err := s.room(); err != nil {
			return nil, err
		}
	}
	return s.made(ctx, command, out, log, s.Timeout+s.Grace)
}

// errHere says that a study is to run on this server after all.
var errHere = errors.New("studies: run here")

// made runs a study's program to its end, for so long at most, and reads its answer.
func (s *Service) made(ctx context.Context, command []string, out, log string, most time.Duration) (*pyjson.Object, error) {
	killsBefore, known := s.Kills()
	child, err := s.Start(command, program.Root(), log)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.running = child
	s.mu.Unlock()
	limit := time.NewTimer(most)
	defer limit.Stop()
	select {
	case <-child.Ended():
	case <-limit.C:
		child.Kill()
		<-child.Ended()
		return nil, refuse.NotPossiblef("The study did not finish in %d s: fewer days, or longer bars", int(most/time.Second))
	case <-ctx.Done():
		child.Kill()
		return nil, ctx.Err()
	}
	if child.Exit() == elsewhere.Here {
		return nil, errHere
	}
	answer, err := read(out)
	if err != nil {
		said := strings.Join(tail(log, 3), " | ")
		if said == "" {
			said = "nothing"
		}
		return nil, refuse.NotPossiblef("The study gave no answer: %s (%s)", s.ending(child.Exit(), killsBefore, known), said)
	}
	return answer, nil
}

// ending is how the study's program ended, and the memory then: why a study gave no answer.
func (s *Service) ending(code process.Exit, killsBefore int, known bool) string {
	said := "it "
	if code < 0 && code != process.NotEnded {
		said = "it was "
	}
	parts := []string{said + code.Said()}
	if found, known := s.Memory(); known {
		parts = append(parts, "the admin used "+pynum.Grouped(float64(found.Used)/megabyte, 0)+" of its "+
			pynum.Grouped(float64(found.Limit)/megabyte, 0)+" MB then")
	}
	if after, still := s.Kills(); known && still && after > killsBefore {
		parts = append(parts, "the kernel's OOM killer stopped "+counted.Of(after-killsBefore, "process", "processes")+" meanwhile")
	}
	return strings.Join(parts, ", ")
}

func read(path string) (*pyjson.Object, error) {
	text, err := os.ReadFile(path) //nolint:gosec // its own child's answer
	if err != nil {
		return nil, err
	}
	value, err := pyjson.UnmarshalString(string(text))
	if err != nil {
		return nil, err
	}
	answer, is := value.(*pyjson.Object)
	if !is {
		return nil, errors.New("the answer is not an object")
	}
	return answer, nil
}

// tail are the last lines of a file of output.
func tail(path string, lines int) []string {
	text, err := os.ReadFile(path) //nolint:gosec // its own child's output
	if err != nil || len(text) == 0 {
		return nil
	}
	whole := strings.ReplaceAll(strings.ToValidUTF8(string(text), "�"), "\r\n", "\n")
	all := strings.Split(strings.TrimSuffix(whole, "\n"), "\n")
	return all[max(0, len(all)-lines):]
}

// Close stops a study that is running: the console is stopping.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil && s.running.Exit() == process.NotEnded {
		s.running.Kill()
	}
}
