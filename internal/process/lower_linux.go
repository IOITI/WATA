package process

import "syscall"

// lowerAll gives this program that niceness, and says whether it could. Each thread has its own on Linux: the runtime,
// which makes them, holds back new ones meanwhile and waits for those it is making, which no list holds yet. It cannot
// where C code is linked in, as the race detector's is; none of the server's programs has any.
func lowerAll(nice int) bool {
	_, _, refused := syscall.AllThreadsSyscall(syscall.SYS_SETPRIORITY, syscall.PRIO_PROCESS, 0, uintptr(nice))
	return refused == 0
}
