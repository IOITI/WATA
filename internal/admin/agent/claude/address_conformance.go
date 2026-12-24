//go:build conformance

package claude

import (
	"cmp"
	"os"
	"strings"
)

// StandIn is the variable that names the made-up API (conformance/fakes/anthropic.py) a program built for the tests
// asks, as http://127.0.0.1:4000.
const StandIn = "WATA_ANTHROPIC_API"

// endpoint is the stand-in; without one, an address nothing answers at: a program built for the tests never reaches
// Anthropic.
func endpoint() string {
	return strings.TrimSuffix(cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), "/") + "/"
}
