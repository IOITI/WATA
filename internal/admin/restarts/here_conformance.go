//go:build conformance

package restarts

import (
	"cmp"
	"os"
)

// A console built for the tests knows no control service but their stand-in: without one, nowhere.
const (
	// StandIn is the variable that names the stand-in's address, and StandInToken the one that names the file of its token.
	StandIn      = "WATA_TEST_CONTROL"
	StandInToken = "WATA_TEST_CONTROL_TOKEN"
)

func here() (address, token string) {
	return cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), cmp.Or(os.Getenv(StandInToken), "/nonexistent/token")
}
