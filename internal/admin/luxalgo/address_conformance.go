//go:build conformance

package luxalgo

import (
	"cmp"
	"net/url"
	"os"
	"strings"
)

// StandIn is the variable that names the stand-in for LuxAlgo (conformance/fakes/luxalgo.py) a program built for the
// tests talks to, as http://127.0.0.1:4000: its MCP server and its sign-in.
const StandIn = "WATA_LUXALGO_API"

// standingIn sends what is meant for LuxAlgo to the stand-in, the address's path kept. Without one, to nowhere: a
// program built for the tests never reaches LuxAlgo.
func standingIn(address string) string {
	at, err := url.Parse(address)
	if err != nil {
		return "http://127.0.0.1:9"
	}
	return strings.TrimSuffix(cmp.Or(os.Getenv(StandIn), "http://127.0.0.1:9"), "/") + at.EscapedPath()
}
