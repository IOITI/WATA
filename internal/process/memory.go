package process

import (
	"cmp"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pynum"
)

// Kernel is where Linux tells of its programs and of a container's memory, in files. Its zero value reads them where they
// are. There are none on another system, and nothing is known there.
type Kernel struct {
	Processes string // /proc
	Container string // /sys/fs/cgroup, of cgroup v2
}

func (k Kernel) processes() string { return cmp.Or(k.Processes, "/proc") }

func (k Kernel) container(name string) string {
	return filepath.Join(cmp.Or(k.Container, "/sys/fs/cgroup"), name)
}

// Memory is what a program holds of the machine's, in MB with one decimal.
type Memory struct {
	Held float64 // now
	Most float64 // since it started
}

// Memory reads a program's, both figures at the same moment. It is not known of one that has ended.
func (k Kernel) Memory(pid int) (Memory, bool) {
	status, err := os.ReadFile(filepath.Join(k.processes(), strconv.Itoa(pid), "status"))
	if err != nil {
		return Memory{}, false
	}
	held, known := megabytes(string(status), "VmRSS:")
	most, both := megabytes(string(status), "VmHWM:")
	return Memory{Held: held, Most: most}, known && both
}

// megabytes reads a line of a program's status, in kB.
func megabytes(status, name string) (float64, bool) {
	kilobytes, found := figure(status, name)
	return pynum.Round(float64(kilobytes)/1024, 1), found
}

// Usage is how much of its memory a container uses, in bytes.
type Usage struct{ Used, Limit int64 }

// ContainerMemory is this container's. What the kernel takes back as soon as memory is asked for, the files it keeps in
// case they are read again, is not counted as used: the prices and the runner's kept answers that the admin reads fill
// the container with it. A container without a limit has none to say.
func (k Kernel) ContainerMemory() (Usage, bool) {
	limit, limited := k.whole("memory.max")
	current, known := k.whole("memory.current")
	if !limited || !known {
		return Usage{}, false
	}
	var kept int64
	if stat, err := os.ReadFile(k.container("memory.stat")); err == nil {
		kept, _ = figure(string(stat), "inactive_file")
	}
	return Usage{Used: max(0, current-kept), Limit: limit}, true
}

// Kills is how many programs of this container the kernel has stopped for memory.
func (k Kernel) Kills() (int, bool) {
	events, err := os.ReadFile(k.container("memory.events"))
	if err != nil {
		return 0, false
	}
	kills, found := figure(string(events), "oom_kill")
	return int(kills), found
}

// whole reads a file that holds one number; "max", for no limit, is none.
func (k Kernel) whole(name string) (int64, bool) {
	text, err := os.ReadFile(k.container(name))
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(text)), 10, 64)
	return n, err == nil
}

// figure reads the number of the line that begins with a name.
func figure(lines, name string) (int64, bool) {
	for line := range strings.Lines(lines) {
		if words := strings.Fields(line); len(words) > 1 && words[0] == name {
			n, err := strconv.ParseInt(words[1], 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}
