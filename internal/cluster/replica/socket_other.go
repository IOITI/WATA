//go:build !linux

package replica

import (
	"fmt"
	"os"
)

// heldAt only looks, for the tests on a Mac.
func heldAt(at string) (held, string, error) {
	if _, err := os.Lstat(at); err != nil {
		return nil, "", fmt.Errorf("%w: %s: %w", errNoSocket, at, err)
	}
	return looked{at}, at, nil
}
