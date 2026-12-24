package postgres

import (
	"cmp"
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// failure is what the database did not do: it could not be reached, was too long, or refused what it was asked. Its words
// are those of the services' lines, and the error itself is under it.
type failure struct {
	words string
	cause error
}

func (e *failure) Error() string { return e.words }
func (e *failure) Unwrap() error { return e.cause }

// Failed says whether an error is the database's, and no fault of who asked. One cut because whoever asked was told to stop
// is not: Python's CancelledError goes past every "except", and nothing is then put in the answer's place nor written down.
// One whose time ran out is.
func Failed(err error) bool {
	_, is := errors.AsType[*failure](err)
	return is && !errors.Is(err, context.Canceled)
}

// stopped is the SQLSTATE of a command that the server was asked to stop.
const stopped = "57014"

// inWords says a failure as the services' lines do: what the server refused in its own words, with its detail and its
// hint; a connection that could not be made, or that was lost, in Python's words, or on one line where it has none, pgx
// writing one for each address it tried. A command stopped once its context had ended failed for that, whatever the server
// says of it.
func inWords(ctx context.Context, err error) error {
	var refused *pgconn.PgError
	var failed *pgconn.ConnectError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refused) && refused.Code == stopped && ctx.Err() != nil:
		return &failure{ctx.Err().Error(), ctx.Err()}
	case errors.As(err, &failed), lost(err):
		kind, words := Words(err)
		return &failure{strings.Join(strings.Fields(cmp.Or(words, kind)), " "), err}
	case errors.As(err, &refused):
		words := refused.Message
		if refused.Detail != "" {
			words += "\nDETAIL:  " + refused.Detail
		}
		if refused.Hint != "" {
			words += "\nHINT:  " + refused.Hint
		}
		return &failure{words, err}
	}
	return &failure{err.Error(), err}
}

// What asyncpg names the server's refusals a service meets as it starts, by their SQLSTATE.
var refusals = map[string]string{
	"28000": "InvalidAuthorizationSpecificationError",
	"28P01": "InvalidPasswordError",
	"3D000": "InvalidCatalogNameError",
	"42P01": "UndefinedTableError",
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
