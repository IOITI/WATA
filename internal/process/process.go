// Package process is about the programs WATA starts beside its services (a backtest, a study, the Pine runner): how they
// give way to everything else, what their end means, and the memory they and their container hold.
package process

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

// LowestPriority is the niceness that gives way the most.
const LowestPriority = 19

// Exit is how a program ended: the code it gave or, as a negative number, the signal that stopped it. WATA's files keep
// it so.
type Exit int

// NotEnded is the Exit of a program that still runs.
const NotEnded Exit = math.MinInt32

// ExitOf is how a program ended, from what waiting for it gave. Nil is one that has not.
func ExitOf(state *os.ProcessState) Exit {
	if state == nil {
		return NotEnded
	}
	if status, is := state.Sys().(syscall.WaitStatus); is && status.Signaled() {
		return Exit(-int(status.Signal()))
	}
	return Exit(state.ExitCode())
}

// Said is what that end means.
func (e Exit) Said() string {
	switch {
	case e == NotEnded:
		return "it had not ended"
	case e == -Exit(syscall.SIGKILL):
		return "stopped by the kernel (SIGKILL), most likely for memory: the admin's children are the first it stops"
	case e == -Exit(syscall.SIGABRT):
		return "aborted (SIGABRT): Node does so when its heap is full"
	case e == -Exit(syscall.SIGTERM):
		return "stopped (SIGTERM): cancelled, or the admin stopping"
	case e < 0:
		return fmt.Sprintf("stopped by signal %d", -e)
	}
	return fmt.Sprintf("ended with code %d", int(e))
}

// Yield makes this program give way to every other on the machine, by so much more niceness, and be the first the kernel
// stops when memory runs out. What the system refuses is left as it was. The programs it starts afterwards do the same.
func Yield(by int) {
	nice := min(niceness()+by, LowestPriority)
	if !lowerAll(nice) {
		lowerListed(threads, func(thread int) { _ = syscall.Setpriority(syscall.PRIO_PROCESS, thread, nice) })
	}
	Kernel{}.StopFirst(os.Getpid())
}

// lowerListed lowers one thread after the other, the list read again until it has held no new one for a while: a thread
// that is being made has the niceness of the one that makes it, and is listed only once it is there.
func lowerListed(listed func() []int, lower func(thread int)) {
	lowered := map[int]bool{}
	for quiet := 0; quiet < 5; quiet++ {
		for _, thread := range listed() {
			if !lowered[thread] {
				lower(thread)
				lowered[thread], quiet = true, 0
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// niceness is this program's own: that of the thread asking, which is every thread's until one is changed.
func niceness() int {
	priority, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	if err != nil {
		return 0
	}
	if runtime.GOOS == "linux" {
		return 20 - priority // Linux gives it from 40 to 1, for the C library to turn over
	}
	return priority
}

// threads are those of this program where each has its own niceness, and 0, the whole of it, elsewhere.
func threads() []int {
	listed, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return []int{0}
	}
	var found []int
	for _, one := range listed {
		if thread, err := strconv.Atoi(one.Name()); err == nil {
			found = append(found, thread)
		}
	}
	return found
}

// StopFirst asks the kernel to stop a program before any other of the container when memory runs out: the admin holds
// the operator's console and the pause of new entries, a child of it nothing that cannot be asked again.
func (k Kernel) StopFirst(pid int) {
	const most = "1000"
	_ = os.WriteFile(filepath.Join(k.processes(), strconv.Itoa(pid), "oom_score_adj"), []byte(most), 0o666)
}
