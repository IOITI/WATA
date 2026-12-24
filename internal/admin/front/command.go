//go:build !conformance

package front

import (
	"path/filepath"

	"github.com/IOITI/wata/internal/program"
)

// python is the command of the Python console, as the start script runs it.
func python() []string {
	return []string{"python", "-u", filepath.Join(program.Root(), "src", "admin", "__init__.py")}
}
