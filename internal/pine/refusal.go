package pine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// Why what is asked of the scripts and the rules is refused. The words of an error that is one of them are for the
// operator.
var (
	ErrNotFound = errors.New("there is no such script or rule") // a script, a version, a library or a rule
	ErrInvalid  = errors.New("it cannot be kept, or run")
	ErrConflict = errors.New("something else stands in its way") // another change came first, a name taken, a script in use
)

// refusal is one of them, said in words of its own.
type refusal struct {
	kind error
	said string
}

func (r *refusal) Error() string { return r.said }
func (r *refusal) Unwrap() error { return r.kind }

func notFound(format string, arguments ...any) error {
	return &refusal{ErrNotFound, fmt.Sprintf(format, arguments...)}
}

func invalid(format string, arguments ...any) error {
	return &refusal{ErrInvalid, fmt.Sprintf(format, arguments...)}
}

func conflict(format string, arguments ...any) error {
	return &refusal{ErrConflict, fmt.Sprintf(format, arguments...)}
}

// oneOf refuses a value that is none of the choices. what is what it is said to be.
func oneOf[T ~string](value any, what string, choices ...T) (T, error) {
	names := make([]string, len(choices))
	for i, choice := range choices {
		if value == string(choice) {
			return choice, nil
		}
		names[i] = string(choice)
	}
	return "", invalid("%s must be one of %s", what, strings.Join(names, ", "))
}

// words is a text written on one line, one space between its words. What is no text, or an empty one, is missing.
func words(value any, what string, most int) (string, error) {
	text, _ := value.(string)
	text = strings.Join(pytext.Fields(text), " ")
	if text == "" {
		return "", invalid("%s is missing", what)
	}
	if pytext.Len(text) > most {
		return "", invalid("%s is %d characters at most", what, most)
	}
	return text, nil
}
