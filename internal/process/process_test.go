package process

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestTheEndOfAProgramIsSaidInPythonsWords(t *testing.T) {
	type question struct {
		Code *int   `json:"code"`
		Said string `json:"said"`
	}
	reference.Each(t, "exits", func(c question) error {
		exit := NotEnded
		if c.Code != nil {
			exit = Exit(*c.Code)
		}
		if got := exit.Said(); got != c.Said {
			return reference.Different(fmt.Sprint(exit), got, c.Said)
		}
		return nil
	})
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := t.TempDir()
	for name, text := range files {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func TestTheMemoryOfAProgramIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Files map[string]string `json:"files"`
		Want  []reference.Float `json:"want"`
	}
	reference.Each(t, "memory", func(c question) error {
		memory, known := Kernel{Processes: write(t, c.Files)}.Memory(42)
		if known != (c.Want != nil) {
			return reference.Different(fmt.Sprint(c.Files), known, c.Want != nil)
		}
		if known && (!c.Want[0].Is(memory.Held) || !c.Want[1].Is(memory.Most)) {
			return reference.Different(fmt.Sprint(c.Files), memory, c.Want)
		}
		return nil
	})
}

func TestTheMemoryOfTheContainerIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Files  map[string]string `json:"files"`
		Memory []int64           `json:"memory"`
		Kills  *int              `json:"kills"`
	}
	reference.Each(t, "container", func(c question) error {
		kernel := Kernel{Container: write(t, c.Files)}
		usage, limited := kernel.ContainerMemory()
		if limited != (c.Memory != nil) || limited && !slices.Equal([]int64{usage.Used, usage.Limit}, c.Memory) {
			return reference.Different(fmt.Sprint(c.Files), usage, c.Memory)
		}
		if kills, known := kernel.Kills(); known != (c.Kills != nil) || known && kills != *c.Kills {
			return reference.Different(fmt.Sprint(c.Files), kills, c.Kills)
		}
		return nil
	})
}

func TestTheEndOfAProgramIsReadFromTheSystem(t *testing.T) {
	ended := func(script string) Exit {
		command := exec.Command("/bin/sh", "-c", script)
		_ = command.Run() // its code is what is looked at
		return ExitOf(command.ProcessState)
	}
	if got := ended("exit 3"); got != 3 {
		t.Errorf("a program that ended with code 3: %d", got)
	}
	if got := ended("kill -9 $$"); got != -9 {
		t.Errorf("a program that was killed: %d", got)
	}
	if got := ExitOf(nil); got != NotEnded {
		t.Errorf("a program that still runs: %d", got)
	}
}

// yielding is in the environment of the test that runs itself again to yield, and says which one it is.
const yielding = "WATA_TEST_YIELDS"

func TestAProgramThatYieldsGivesWayOnEveryThread(t *testing.T) {
	if os.Getenv(yielding) != "" {
		wait := make(chan struct{})
		for range 16 { // each goroutine that holds a thread of its own makes the runtime have more, as it yields
			go func() { runtime.LockOSThread(); <-wait }()
		}
		Yield(3)
		Yield(4)
		said := []string{"niceness"}
		for _, thread := range threads() {
			priority, err := syscall.Getpriority(syscall.PRIO_PROCESS, thread)
			if runtime.GOOS == "linux" {
				priority = 20 - priority
			}
			said = append(said, fmt.Sprint(priority, err))
		}
		fmt.Println(strings.Join(said, ","))
		close(wait)
		return
	}
	want := fmt.Sprint(min(niceness()+7, LowestPriority), nil)
	for range 20 { // a thread made at that very moment is missed once in a while only
		command := exec.Command(os.Args[0], "-test.run", "^"+t.Name()+"$")
		command.Env = append(os.Environ(), yielding+"=1", "GORACE=atexit_sleep_ms=0") // the race detector waits a second otherwise
		out, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		_, said, _ := strings.Cut(string(out), "niceness,")
		said, _, _ = strings.Cut(said, "\n")
		for thread := range strings.SplitSeq(said, ",") {
			if thread != want {
				t.Fatalf("a thread has %s, not %s: %s", thread, want, said)
			}
		}
	}
}

func TestAThreadThatWasBeingMadeIsLoweredOnceItIsListed(t *testing.T) {
	reads, lowered := 0, map[int]int{}
	listed := func() []int {
		if reads++; reads < 4 {
			return []int{1, 2} // the third is on its way, with the niceness that its maker had
		}
		return []int{1, 2, 3}
	}
	lowerListed(listed, func(thread int) { lowered[thread]++ })
	if want := map[int]int{1: 1, 2: 1, 3: 1}; !maps.Equal(lowered, want) {
		t.Errorf("lowered %v, not %v", lowered, want)
	}
}

func TestAProgramAsksToBeStoppedFirstWhenMemoryRunsOut(t *testing.T) {
	folder := write(t, map[string]string{"42/oom_score_adj": "0"})
	Kernel{Processes: folder}.StopFirst(42)
	if text, err := os.ReadFile(filepath.Join(folder, "42", "oom_score_adj")); err != nil || string(text) != "1000" {
		t.Errorf("it asked %q (%v)", text, err)
	}
	Kernel{Processes: folder}.StopFirst(43) // one that has ended: nothing to ask, and nothing fails
}
