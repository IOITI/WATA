//go:build !linux

package lease

import (
	"time"

	"golang.org/x/sys/unix"
)

// Clock is how long the machine has been on, the time it slept included: what a lead is counted by. A Mac's counts so.
func Clock() (time.Duration, error) {
	var at unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &at); err != nil {
		return 0, err
	}
	return time.Duration(at.Nano()), nil
}

// Boot names the start of the machine that Clock counts from.
func Boot() (string, error) { return unix.Sysctl("kern.bootsessionuuid") }
