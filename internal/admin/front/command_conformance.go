//go:build conformance

package front

import (
	"os"
	"strings"
)

// python is the command a test names, one word a line, "{port}" the port: the Python console as the tests run it, which
// reaches nothing beyond this machine.
func python() []string { return strings.Split(os.Getenv("WATA_TEST_ADMIN_PYTHON"), "\n") }
