//go:build conformance

package saxo

import (
	"cmp"
	"os"
	"strings"
)

// StandIn is the variable that names the stand-in for Saxo (conformance/fakes/saxo.py) a program built for the tests talks
// to, as http://127.0.0.1:4000.
const StandIn = "WATA_TEST_SAXO"

// standingIn sends an environment to the stand-in, under the same paths. Without one, to nowhere: a program built for the
// tests never reaches Saxo.
func standingIn(e Environment) Environment {
	there := strings.TrimSuffix(cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), "/")
	for _, address := range []*string{&e.API, &e.Stream, &e.Authorize, &e.Token} {
		_, rest, _ := strings.Cut(strings.TrimPrefix(*address, "https://"), "/")
		*address = there + "/" + rest
	}
	return e
}
