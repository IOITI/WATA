package replica

import (
	"fmt"
	"os"
	"syscall"
)

// oPath opens a place, whatever stands there, without reading it.
const oPath = 0x200000

// heldAt holds what stands at a path: whatever is put there afterwards, the path it gives leads to the very same.
func heldAt(at string) (held, string, error) {
	fd, err := syscall.Open(at, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %s: %w", errNoSocket, at, err)
	}
	return os.NewFile(uintptr(fd), at), fmt.Sprintf("/proc/self/fd/%d", fd), nil
}
