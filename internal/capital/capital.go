// Package capital is Capital.com as WATA uses it: a session over REST, its markets and their past prices, the stream of
// its quotes; and what the feed that records them shares with the rest of WATA: its settings, and where its files are.
//
// Only what a feed of prices needs can be asked for (allowed). The key that streams prices can also open positions, and
// nothing here may ever do so: any other address is refused before anything is sent.
//
// Neither the key, the password nor the tokens of a session are ever written to a log or put in an error. An error holds
// Capital.com's own code (error.invalid.details) and the HTTP status, nothing of what was sent.
package capital

import (
	"errors"
	"regexp"
)

const (
	sessionPath = "/api/v1/session"
	pingPath    = "/api/v1/ping"
	marketsPath = "/api/v1/markets"
	pricesPath  = "/api/v1/prices"

	anEpic = `[A-Z0-9][A-Z0-9_.]{0,63}`
)

// allowed is what may be asked of Capital.com: a session, keeping it alive, the description and the state of markets, and
// their past prices. No address of an order, of a position or of an account.
var allowed = []struct {
	method string
	path   *regexp.Regexp
}{
	{"POST", whole(sessionPath)},
	{"DELETE", whole(sessionPath)},
	{"GET", whole(pingPath)},
	{"GET", whole(marketsPath)},
	{"GET", whole(marketsPath + "/" + anEpic)},
	{"GET", whole(pricesPath + "/" + anEpic)},
}

// whole is what a whole text must be. A line that ends it is let through, as Python's own $ does.
func whole(pattern string) *regexp.Regexp { return regexp.MustCompile(`^` + pattern + `\n?$`) }

// check refuses what may not be asked.
func check(method, path string) error {
	for _, one := range allowed {
		if method == one.method && one.path.MatchString(path) {
			return nil
		}
	}
	return &Error{kind: ErrNotAllowed, text: "The Capital.com feed does not ask for " + method + " " + path}
}

// The failures a caller tells apart.
var (
	// ErrNotAllowed is an address the feed has no business asking for: refused before anything is sent.
	ErrNotAllowed = errors.New("an address that is not allowed")
	// ErrLoginRefused is a login Capital.com refused: the key, the email or the key's password.
	ErrLoginRefused = errors.New("a login refused")
	// ErrSlowDown is Capital.com asking to slow down (HTTP 429).
	ErrSlowDown = errors.New("too many requests")
)

// Error is Capital.com not giving what was asked of it, or not being reached.
type Error struct {
	// Code is Capital.com's own word for it, as the lines of the log say it: None when it gave none.
	Code string
	kind error // one of the above, or nil
	text string
}

func (e *Error) Error() string { return e.text }

func (e *Error) Unwrap() error { return e.kind }
