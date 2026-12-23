// Package refuse is how the admin's own code says no: in a sentence for whoever asked, the operator on a page, Claude
// through a tool, and of a kind, which its server answers with a status.
package refuse

import (
	"errors"
	"fmt"
)

// Kind is why something is refused.
type Kind int

const (
	Invalid     Kind = iota + 1 // what was asked makes no sense
	NotPossible                 // not in the state the request needs
	NotFound                    // nothing has that name
	Unavailable                 // another service of WATA could not be reached, or refused
	NoDatabase                  // PostgreSQL could not be reached, or refused the query
)

// Error is a refusal.
type Error struct {
	Kind  Kind
	Said  string
	Cause error // what it comes from, if anything
}

func (e *Error) Error() string { return e.Said }
func (e *Error) Unwrap() error { return e.Cause }

// Invalidf, NotPossiblef and NotFoundf make a refusal of their kind.
func Invalidf(said string, values ...any) error     { return of(Invalid, said, values) }
func NotPossiblef(said string, values ...any) error { return of(NotPossible, said, values) }
func NotFoundf(said string, values ...any) error    { return of(NotFound, said, values) }

// Unavailablef is the refusal of a service that could not be reached: "web_server: …".
func Unavailablef(said string, values ...any) error { return of(Unavailable, said, values) }

func of(kind Kind, said string, values []any) error {
	if len(values) == 0 {
		return &Error{Kind: kind, Said: said}
	}
	err := fmt.Errorf(said, values...)
	return &Error{Kind: kind, Said: err.Error(), Cause: errors.Unwrap(err)}
}

// Is says whether an error is a refusal of a kind.
func Is(err error, kind Kind) bool {
	refused, is := errors.AsType[*Error](err)
	return is && refused.Kind == kind
}
