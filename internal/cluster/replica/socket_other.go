//go:build !linux

package replica

import (
	"fmt"
	"io/fs"
	"os"
)

// heldAt only looks, for the tests on a Mac.
func heldAt(at string) (held, string, error) {
	if _, err := os.Lstat(at); err != nil {
		return nil, "", fmt.Errorf("%w: %s: %w", errNoSocket, at, err)
	}
	return looked{at}, at, nil
}

// looked is what stands at a path without following a link, where it cannot be held open.
type looked struct{ at string }

func (l looked) Stat() (fs.FileInfo, error) { return os.Lstat(l.at) }
func (l looked) Close() error               { return nil }
