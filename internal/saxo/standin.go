package saxo

import "github.com/IOITI/wata/internal/pyjson"

// What stands in for Saxo, in the tests of those who trade through it, makes its answers with these.

// Refused is the error of an answer that says no: its status, HTTP's words for it, and its body.
func Refused(status int, reason, body string) error { return refuse(status, reason, body) }

// Unread is the error of a request whose answer did not come (an ask.Unanswered), or could not be read.
func Unread(path string, cause error) error { return &Failure{path, cause} }

// ClosedPositionOf reads a position Saxo closed.
func ClosedPositionOf(raw *pyjson.Object) ClosedPosition { return closedPositionOf(raw) }

// OpenOrderOf reads an order that works at Saxo.
func OpenOrderOf(raw *pyjson.Object) OpenOrder { return openOrderOf(raw) }

// BalanceOf reads a balance.
func BalanceOf(raw *pyjson.Object) Balance { return balanceOf(raw) }
