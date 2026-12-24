//go:build conformance

package releases

import (
	"cmp"
	"os"
)

// StandIn is the variable that names the folder which stands for the one WATA's server and containers have in common. A
// console built for the tests knows no other: without it, nowhere.
const StandIn = "WATA_TEST_RELEASES"

func shared() string { return cmp.Or(os.Getenv(StandIn), "/nonexistent") }
