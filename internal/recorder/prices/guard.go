package prices

import (
	"context"
	"regexp"
	"slices"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

// question is something that may be asked of Saxo.
type question struct {
	method string
	path   *regexp.Regexp
}

// questions are all that these commands, and the trader's search they go through, may ask of Saxo. None is an order, nor the
// check of one, nor a change of the session.
var questions = []question{
	{"GET", regexp.MustCompile(`^openapi/root/v1/sessions/capabilities/?$`)},
	{"GET", regexp.MustCompile(`^openapi/port/v1/accounts/me/?$`)},
	{"GET", regexp.MustCompile(`^openapi/ref/v1/instruments/?$`)},
	{"GET", regexp.MustCompile(`^openapi/ref/v1/instruments/details/?$`)},
	{"GET", regexp.MustCompile(`^openapi/trade/v1/infoprices/list/?$`)},
	{"POST", regexp.MustCompile(`^openapi/trade/v1/infoprices/subscriptions/?$`)},
	{"DELETE", regexp.MustCompile(`^openapi/trade/v1/infoprices/subscriptions/[\w-]+/[\w-]+/?$`)},
	{"POST", regexp.MustCompile(`^openapi/trade/v1/prices/subscriptions/?$`)},
	{"DELETE", regexp.MustCompile(`^openapi/trade/v1/prices/subscriptions/[\w-]+/[\w-]+/?$`)},
}

// notAllowed is a request that these commands never make, refused before it left.
type notAllowed struct{ method, path string }

func (n *notAllowed) Error() string {
	return "The probe does not ask Saxo for " + n.method + " " + n.path
}

// allowed lets the questions go, and nothing else.
func allowed(method, path string) error {
	if slices.ContainsFunc(questions, func(one question) bool { return one.method == method && one.path.MatchString(path) }) {
		return nil
	}
	return &notAllowed{method, path}
}

// enter logs in to Saxo as the recorder does, whose login it is. Nothing but questions leaves by it, whatever the code of
// these commands comes to ask.
func enter(ctx context.Context, reader *vault.Reader, credentials *vault.Credentials, rows login.Rows, log *logging.Log) (*access.Access, error) {
	return access.Open(ctx, access.Options{Reader: reader, Credentials: credentials, Rows: rows, Log: log, Allowed: allowed})
}
