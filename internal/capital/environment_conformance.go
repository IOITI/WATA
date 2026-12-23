//go:build conformance

package capital

import (
	"cmp"
	"net/url"
	"os"
	"strings"
)

// StandIn is the variable that names the stand-in for Capital.com (conformance/fakes/capital.py) a program built for the
// tests talks to, as http://127.0.0.1:4000.
const StandIn = "WATA_CAPITAL_API"

// standingIn sends what is meant for Capital.com to the stand-in. Without one, to nowhere: a program built for the tests
// never reaches Capital.com.
func standingIn(address string) string {
	at, err := url.Parse(address)
	if err == nil && isHere(at) {
		return address // where the stand-in says that its stream is
	}
	there := strings.TrimSuffix(cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), "/")
	if strings.HasPrefix(address, "wss:") {
		return "ws" + strings.TrimPrefix(there, "http")
	}
	return there
}
