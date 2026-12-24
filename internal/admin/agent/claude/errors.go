package claude

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
)

// ErrNoKey is a call without a Claude API key set (Credentials).
var ErrNoKey = errors.New("no Claude API key is set")

// StatusError is what the API answered instead of an answer.
type StatusError struct {
	Status int
	// Message is the whole of what was answered, as Python's SDK words it.
	Message string
}

func (e *StatusError) Error() string { return e.Message }

// ConnectionError is an API that could not be reached, or that did not answer in time.
type ConnectionError struct{ Cause error }

func (e *ConnectionError) Error() string { return "Connection error: " + e.Cause.Error() }
func (e *ConnectionError) Unwrap() error { return e.Cause }

// UnreadableError is an answer that could not be read: a tool's input or an event that is no JSON. Asked again, the
// model writes another one.
type UnreadableError struct{ Said string }

func (e *UnreadableError) Error() string { return e.Said }

// namedError is a failure told by the name Python's exception for it has.
type namedError struct {
	name  string
	cause error
}

func (e *namedError) Error() string {
	if e.cause == nil {
		return e.name
	}
	return e.name + ": " + e.cause.Error()
}
func (e *namedError) Unwrap() error { return e.cause }

var statusNames = map[int]string{
	400: "BadRequestError", 401: "AuthenticationError", 403: "PermissionDeniedError", 404: "NotFoundError",
	409: "ConflictError", 413: "RequestTooLargeError", 422: "UnprocessableEntityError", 429: "RateLimitError",
	529: "OverloadedError",
}

// NameOf is the name Python's exception for an error has, for a line of the log.
func NameOf(err error) string {
	switch {
	case errors.Is(err, ErrNoKey):
		return "NoKey"
	case refuse.Is(err, refuse.NotPossible):
		return "NotPossible"
	case postgres.Failed(err):
		return "DatabaseUnavailable"
	}
	if status, is := errors.AsType[*StatusError](err); is {
		if name := statusNames[status.Status]; name != "" {
			return name
		}
		if status.Status >= 500 {
			return "InternalServerError"
		}
		return "APIStatusError"
	}
	if _, is := errors.AsType[*ConnectionError](err); is {
		return "APIConnectionError"
	}
	if _, is := errors.AsType[*UnreadableError](err); is {
		return "ValueError"
	}
	if named, is := errors.AsType[*namedError](err); is {
		return named.name
	}
	if _, is := errors.AsType[*fs.PathError](err); is {
		return "OSError"
	}
	return "Exception"
}

// Repr is an error as a line of Python's log writes it: Name('what it says').
func Repr(err error) string {
	if errors.Is(err, ErrNoKey) {
		return "NoKey()"
	}
	said := err.Error()
	if named, is := errors.AsType[*namedError](err); is && named.cause != nil {
		said = named.cause.Error()
	}
	return NameOf(err) + "(" + pytext.Repr(said) + ")"
}

// FailureOf is what an error of the API is said as, and whether the request may be asked again (retry).
func FailureOf(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrNoKey):
		return "No Claude API key is set: set it in Configuration › AI agent", false
	case refuse.Is(err, refuse.NotPossible):
		return err.Error(), false
	case postgres.Failed(err):
		return "The database is unavailable, and the Claude API key with it: retry in a while", true
	}
	if status, is := errors.AsType[*StatusError](err); is {
		switch status.Status {
		case 401:
			return "The Claude API refused the key: set another in Configuration › AI agent", false
		case 403:
			return "The Claude API refused this key the model or a feature asked for", false
		case 404:
			return "The Claude API does not know the model set (admin.ai_agent.model)", false
		case 429:
			return "The Claude API's limits were reached: retry in a while", true
		case 400:
			return pytext.Head("The Claude API refused the request: "+status.Message, 600), false
		}
		return fmt.Sprintf("The Claude API answered %d: retry in a while", status.Status), true
	}
	if _, is := errors.AsType[*ConnectionError](err); is {
		return "The Claude API could not be reached: retry in a while", true
	}
	return fmt.Sprintf("Unexpected error (%s): the admin's log has the details", NameOf(err)), true
}
