package studies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/elsewhere"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
)

// child stands for the study's program: it has ended, or runs until it is killed.
type child struct {
	ended  chan struct{}
	once   sync.Once
	exit   process.Exit
	killed bool
}

func (c *child) Ended() <-chan struct{} { return c.ended }
func (c *child) Exit() process.Exit {
	select {
	case <-c.ended:
		return c.exit
	default:
		return process.NotEnded
	}
}
func (c *child) end(exit process.Exit) { c.once.Do(func() { c.exit = exit; close(c.ended) }) }
func (c *child) Kill()                 { c.killed = true; c.end(-9) }

// started stands for the start of the study's command: it answers what it is told, or never ends.
type started struct {
	answer   string // "" for no answer
	runs     bool   // until killed
	exit     process.Exit
	delay    time.Duration
	commands [][]string
	requests []string
	children []*child
}

func (s *started) start(command []string, folder, output string) (Child, error) {
	s.commands = append(s.commands, command)
	request, _ := os.ReadFile(command[slices.Index(command, "--request")+1])
	s.requests = append(s.requests, string(request))
	if err := os.WriteFile(output, []byte("old\nstudying\nstill\r\nstudying\n"), 0o600); err != nil {
		return nil, err
	}
	time.Sleep(s.delay)
	if s.answer != "" {
		if err := os.WriteFile(command[slices.Index(command, "--out")+1], []byte(s.answer), 0o600); err != nil {
			return nil, err
		}
	}
	made := &child{ended: make(chan struct{})}
	if !s.runs {
		made.end(s.exit)
	}
	s.children = append(s.children, made)
	return made, nil
}

func service(t *testing.T, launched *started) *Service {
	root := t.TempDir()
	s := New(Settings{
		Folder: filepath.Join(root, "_studies"), Scripts: filepath.Join(root, "ta"), Prices: filepath.Join(root, "prices"),
		SignalCache: filepath.Join(root, "_signal_cache"), MemoryMB: 384, Timeout: 90 * time.Second, PerHour: 20,
	})
	s.Start = launched.start
	s.Memory = func() (process.Usage, bool) { return process.Usage{}, false }
	s.Kills = func() (int, bool) { return 0, false }
	return s
}

func refused(t *testing.T, err error, words ...string) {
	t.Helper()
	if !refuse.Is(err, refuse.NotPossible) {
		t.Fatalf("got %v, want a refusal", err)
	}
	for _, word := range words {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("%q lacks %q", err, word)
		}
	}
}

func option(command []string, name string) string { return command[slices.Index(command, name)+1] }

func study(s *Service, mode string) error {
	_, err := s.Study(context.Background(), mode, &pyjson.Object{})
	return err
}

func TestAStudyIsTheCommandWithItsLimitsAndLeavesNothing(t *testing.T) {
	launched := &started{answer: `{"ok": true, "plots": ["Mid"]}`}
	s := service(t, launched)
	answer, err := s.Study(context.Background(), "run", pyjson.Obj("asset", "capital/US100"))
	if err != nil || !pyjson.Truthy(answer.Get("ok")) {
		t.Fatal(answer, err)
	}
	command := launched.commands[0]
	if filepath.Base(command[0]) != "wata-study" || command[1] != "run" || option(command, "--memory-mb") != "384" ||
		option(command, "--timeout") != "90" || option(command, "--node") != "node" || option(command, "--data") != "database" ||
		!strings.HasSuffix(option(command, "--signal-cache"), "_signal_cache") {
		t.Errorf("command %v", command)
	}
	if launched.requests[0] != `{"asset": "capital/US100"}` {
		t.Errorf("request %q", launched.requests[0])
	}
	if left, _ := os.ReadDir(s.Folder); len(left) != 0 || s.Busy() {
		t.Errorf("left %v, busy %v", left, s.Busy())
	}
}

func TestEveryModeAndNoOther(t *testing.T) {
	s := service(t, &started{answer: `{"ok": true}`})
	for _, mode := range Modes {
		if err := study(s, mode); err != nil {
			t.Error(mode, err)
		}
	}
	refused(t, study(s, "trade"), "A study is one of check, run, signals, rule, view")
}

func TestRecordedDayFiles(t *testing.T) {
	launched := &started{answer: `{"ok": true}`}
	s := service(t, launched)
	s.Data = "files:/days"
	if err := study(s, "run"); err != nil || option(launched.commands[0], "--data") != "files:/days" {
		t.Error(launched.commands, err)
	}
}

// elsewhereFirst is a service whose studies are sent to another server, which ends as it is told.
func elsewhereFirst(t *testing.T, there, here func(out string) (after time.Duration, exit process.Exit)) (s *Service, commands *[][]string) {
	t.Helper()
	commands = new([][]string)
	s = service(t, &started{})
	s.Before = func(places []string, answer string, roomMB int) []string {
		if len(places) != 2 || answer != places[1] || roomMB != 384+128 {
			t.Errorf("sent with %v, %q and %d MB", places, answer, roomMB)
		}
		return []string{"wata-away", "--"}
	}
	s.Start = func(command []string, _, _ string) (Child, error) {
		*commands = append(*commands, command)
		made, does := &child{ended: make(chan struct{})}, here
		if command[0] == "wata-away" {
			does = there
		}
		after, exit := does(option(command, "--out"))
		time.AfterFunc(after, func() { made.end(exit) })
		return made, nil
	}
	return s, commands
}

func answers(t *testing.T, after time.Duration, exit process.Exit) func(out string) (time.Duration, process.Exit) {
	return func(out string) (time.Duration, process.Exit) {
		if err := os.WriteFile(out, []byte(`{"ok": true}`), 0o600); err != nil {
			t.Error(err)
		}
		return after, exit
	}
}

func fails(after time.Duration, exit process.Exit) func(string) (time.Duration, process.Exit) {
	return func(string) (time.Duration, process.Exit) { return after, exit }
}

func TestAStudyMadeOnAnotherServer(t *testing.T) {
	short := func() (process.Usage, bool) { return process.Usage{Used: 900 << 20, Limit: 1000 << 20}, true }

	// It takes none of the memory here, which is not asked for.
	s, commands := elsewhereFirst(t, answers(t, 0, 0), fails(0, 1))
	s.Memory = short
	if err := study(s, "run"); err != nil || len(*commands) != 1 || filepath.Base((*commands)[0][2]) != "wata-study" {
		t.Errorf("%v, by %v", err, *commands)
	}
	// One that comes back is made here, if there is room for it.
	s, commands = elsewhereFirst(t, fails(0, elsewhere.Here), answers(t, 0, 0))
	if err := study(s, "run"); err != nil || len(*commands) != 2 || filepath.Base((*commands)[1][0]) != "wata-study" {
		t.Errorf("%v, by %v", err, *commands)
	}
	s, commands = elsewhereFirst(t, fails(0, elsewhere.Here), answers(t, 0, 0))
	s.Memory = short
	refused(t, study(s, "run"), "The admin has 100 MB of memory free, a study needs 512")
	if len(*commands) != 1 {
		t.Errorf("made by %v", *commands)
	}
	// What was lost there is not taken from its time here, nor is what it waits for there.
	s, commands = elsewhereFirst(t, fails(400*time.Millisecond, elsewhere.Here), answers(t, 200*time.Millisecond, 0))
	s.Timeout, s.Grace, s.Farther = 0, 300*time.Millisecond, 300*time.Millisecond
	if err := study(s, "run"); err != nil || len(*commands) != 2 {
		t.Errorf("%v, by %v", err, *commands)
	}
	// A check is over before it would be sent.
	s, commands = elsewhereFirst(t, fails(0, 1), answers(t, 0, 0))
	if err := study(s, "check"); err != nil || len(*commands) != 1 || filepath.Base((*commands)[0][0]) != "wata-study" {
		t.Errorf("%v, by %v", err, *commands)
	}
}

func TestOneStudyAtATime(t *testing.T) {
	s := service(t, &started{answer: `{"ok": true}`, delay: 300 * time.Millisecond})
	s.Wait = 30 * time.Millisecond
	first := make(chan error)
	go func() { first <- study(s, "check") }()
	for !s.Busy() {
		time.Sleep(time.Millisecond)
	}
	refused(t, study(s, "check"), "Another study is running: try again in a minute")
	given, stop := context.WithCancel(context.Background())
	stop()
	if _, err := s.Study(given, "check", &pyjson.Object{}); !errors.Is(err, context.Canceled) {
		t.Error("given up while waiting:", err)
	}
	if err := <-first; err != nil {
		t.Error(err)
	}
}

func TestAStudyThatDoesNotEndIsStopped(t *testing.T) {
	launched := &started{runs: true}
	s := service(t, launched)
	s.Timeout, s.Grace = time.Second, 50*time.Millisecond
	refused(t, study(s, "run"), "The study did not finish in 1 s: fewer days, or longer bars")
	if !launched.children[0].killed {
		t.Error("not killed")
	}
}

func TestAStudyGivenUpIsStopped(t *testing.T) {
	launched := &started{runs: true}
	s := service(t, launched)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	_, err := s.Study(ctx, "run", &pyjson.Object{})
	if !errors.Is(err, context.DeadlineExceeded) || !launched.children[0].killed {
		t.Error(err, launched.children[0].killed)
	}
}

func TestCloseStopsWhatRuns(t *testing.T) {
	s := service(t, &started{runs: true})
	done := make(chan error)
	go func() { done <- study(s, "run") }()
	running := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.running != nil
	}
	for !running() {
		time.Sleep(time.Millisecond)
	}
	s.Close()
	refused(t, <-done, "The study gave no answer: it was stopped by the kernel (SIGKILL)")
}

func TestAStudyWithoutAnAnswerSaysHowItEndedAndWhatItsLogSaid(t *testing.T) {
	for _, one := range []struct {
		answer string
		exit   process.Exit
		said   string
	}{
		{"", 1, "The study gave no answer: it ended with code 1 (studying | still | studying)"},
		{"not json", -9, "it was stopped by the kernel (SIGKILL), most likely for memory"},
		{"[1]", 0, "it ended with code 0"},
	} {
		refused(t, study(service(t, &started{answer: one.answer, exit: one.exit}), "check"), one.said)
	}
}

func TestADeadStudySaysTheMemoryThen(t *testing.T) {
	s := service(t, &started{exit: -9})
	memory := []process.Usage{{Used: 500 * megabyte, Limit: 1536 * megabyte}, {Used: 1450 * megabyte, Limit: 1536 * megabyte}}
	kills := []int{3, 4}
	s.Memory = func() (process.Usage, bool) { found := memory[0]; memory = memory[1:]; return found, true }
	s.Kills = func() (int, bool) { found := kills[0]; kills = kills[1:]; return found, true }
	refused(t, study(s, "signals"), "the admin used 1,450 of its 1,536 MB then",
		"the kernel's OOM killer stopped 1 process(es) meanwhile", "(studying")
}

func TestShortOfMemory(t *testing.T) {
	s := service(t, &started{answer: `{"ok": true}`})
	s.Memory = func() (process.Usage, bool) { return process.Usage{Used: 900 * megabyte, Limit: 1024 * megabyte}, true }
	refused(t, study(s, "check"), "The admin has 124 MB of memory free, a study needs 512: a backtest is running, try again once it is done")
}

func TestTheHoursMinutes(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	launched := &started{answer: `{"ok": true}`}
	s := service(t, launched)
	s.PerHour, s.Now = 1, func() time.Time { return now }
	s.Start = func(command []string, folder, output string) (Child, error) {
		now = now.Add(61 * time.Second)
		return launched.start(command, folder, output)
	}
	if err := study(s, "check"); err != nil || s.Spent() != 61*time.Second {
		t.Fatal(err, s.Spent())
	}
	refused(t, study(s, "check"), "The studies of the last hour took 1 minutes, all they may (admin.mcp.study_minutes_per_hour)")
	now = now.Add(time.Hour)
	if err := study(s, "check"); err != nil {
		t.Error(err)
	}
}

func TestAProgramThatCannotStart(t *testing.T) {
	s := service(t, &started{})
	s.Start = New(Settings{}).Start
	if err := study(s, "check"); err == nil || refuse.Is(err, refuse.NotPossible) || s.Busy() {
		t.Error(err)
	}
}
