//go:build conformance

package fetch

import (
	"cmp"
	"os"
	"strings"
)

// StandIn is the variable that names the stand-in for Dukascopy a program built for the tests asks, as
// http://127.0.0.1:4000. Without one it asks nowhere: such a program never reaches Dukascopy.
const StandIn = "WATA_TEST_DUKASCOPY"

func address() string {
	return strings.TrimSuffix(cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), "/") + "/datafeed"
}

func scheme() string {
	there, _, _ := strings.Cut(address(), "://")
	return there
}
