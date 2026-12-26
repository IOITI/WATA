package lease

import (
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Clock is how long the machine has been on, the time it slept included: what a lead is counted by. Nobody can set it, and
// every container of a machine reads the same one.
func Clock() (time.Duration, error) {
	var at unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &at); err != nil {
		return 0, err
	}
	return time.Duration(at.Nano()), nil
}

// Boot names the start of the machine that Clock counts from.
func Boot() (string, error) {
	text, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(text)), err
}
