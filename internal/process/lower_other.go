//go:build !linux

package process

import "syscall"

// lowerAll gives this program that niceness, and says whether it could: elsewhere than on Linux it is the program's.
func lowerAll(nice int) bool { return syscall.Setpriority(syscall.PRIO_PROCESS, 0, nice) == nil }
