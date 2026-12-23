package postgres

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// said is an error in other words than its own, which is still there under it.
type said struct {
	words string
	cause error
}

func (e *said) Error() string { return e.words }
func (e *said) Unwrap() error { return e.cause }

// inWords says a failure as the services' lines do: what the server refused in its own words, with its detail and its
// hint, and a failed connection on one line, where pgx writes one for each address it tried.
func inWords(err error) error {
	var refused *pgconn.PgError
	var failed *pgconn.ConnectError
	switch {
	case errors.As(err, &failed):
		return &said{strings.Join(strings.Fields(err.Error()), " "), err}
	case errors.As(err, &refused):
		words := refused.Message
		if refused.Detail != "" {
			words += "\nDETAIL:  " + refused.Detail
		}
		if refused.Hint != "" {
			words += "\nHINT:  " + refused.Hint
		}
		return &said{words, err}
	}
	return err
}

// What asyncpg names the server's refusals a service meets as it starts, by their SQLSTATE.
var refusals = map[string]string{
	"28000": "InvalidAuthorizationSpecificationError",
	"28P01": "InvalidPasswordError",
	"3D000": "InvalidCatalogNameError",
	"42501": "InsufficientPrivilegeError",
	"53300": "TooManyConnectionsError",
	"57P01": "AdminShutdownError",
	"57P03": "CannotConnectNowError",
}

// Kind is what went wrong with the database, in a word: the name Python gives it, by which the services' lines say it.
// It is the error itself, on one line, for what is not met in a normal day.
func Kind(err error) string {
	var refused *pgconn.PgError
	var name *net.DNSError
	var late net.Error
	switch {
	case errors.As(err, &refused):
		if kind, is := refusals[refused.Code]; is {
			return kind
		}
		return refused.Message
	case errors.Is(err, syscall.ECONNREFUSED):
		return "ConnectionRefusedError"
	case errors.Is(err, syscall.ECONNRESET):
		return "ConnectionResetError"
	case errors.As(err, &name):
		return "gaierror"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &late) && late.Timeout():
		return "TimeoutError"
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}
