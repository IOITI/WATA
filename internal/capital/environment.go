package capital

import (
	"net/url"
	"slices"
	"strings"
)

// The two kinds of accounts Capital.com has: that of made-up money and that of real money. Their prices are the same.
const (
	Demo = "demo"
	Live = "live"
)

// Environments are the two of them.
var Environments = []string{Demo, Live}

// Where Capital.com is. It is no setting: whoever could change it would be given the key.
const (
	demoAPI   = "https://demo-api-capital.backend-capital.com"
	liveAPI   = "https://api-capital.backend-capital.com"
	streaming = "wss://api-streaming-capital.backend-capital.com"
)

// Address is where the REST API is for a kind of account.
func Address(environment string) string {
	if environment == Live {
		return standingIn(liveAPI)
	}
	return standingIn(demoAPI)
}

// streamOf is where the stream of a session is: the host it names, when that is one of Capital.com's (wss), or of this
// machine in the tests. Any other would be given the tokens: it is the address of the documentation then. Python took any
// host, as long as it was wss.
func streamOf(host any) string {
	named, _ := host.(string)
	at, err := url.Parse(named)
	if err != nil || (at.Scheme != "wss" || !isCapitals(at)) && (at.Scheme != "ws" || !isHere(at)) {
		named = streaming
	}
	return standingIn(strings.TrimRight(named, "/")) + "/connect"
}

// isCapitals says whether an address is one of Capital.com's.
func isCapitals(at *url.URL) bool {
	return strings.HasSuffix("."+strings.ToLower(at.Hostname()), ".backend-capital.com")
}

// isHere says whether an address is one of this machine.
func isHere(at *url.URL) bool {
	return slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, strings.ToLower(at.Hostname()))
}
