package broker

import (
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
)

// Purpose is what an order is for.
type Purpose string

// The purposes.
const (
	ToOpen    Purpose = "open"  // a purchase, meant to give a position
	ToClose   Purpose = "close" // a sale, meant to end one
	ToProtect Purpose = "stop"  // the stop that rests at Saxo under a position
)

// How an order Saxo took ended.
const (
	confirmed = "confirmed" // Saxo showed the position open, or closed
	gaveUp    = "gave_up"   // it was looked for, and never shown
	failed    = "error"     // something else stopped what follows it
)

// longestDetail is how much of a text is kept in a row.
const longestDetail = 2000

// Trace are the moments of one order, by the clock of the service that sends it, and how it ended: the first ending
// marked is the one that counts. One goroutine at a time marks it.
type Trace struct{ row postgres.OrderExecution }

// NewTrace begins the trace of an order, for a position when there is one already.
func NewTrace(purpose Purpose, positionID string) *Trace {
	return &Trace{postgres.OrderExecution{Purpose: string(purpose), PositionID: positionID}}
}

// OrderID is the order's, "" until Saxo has taken it.
func (t *Trace) OrderID() string { return t.row.OrderID }

// SentAt is when the order left, the last time it did.
func (t *Trace) SentAt() time.Time { return t.row.SentAt }

// Sent marks that the order leaves.
func (t *Trace) Sent() { t.row.SentAt = time.Now().UTC() }

// Accepted marks that Saxo has taken it, under an id.
func (t *Trace) Accepted(orderID string) {
	t.row.AcceptedAt, t.row.OrderID = time.Now().UTC(), orderID
}

// Looked marks that Saxo was asked once more whether the position is open, or closed.
func (t *Trace) Looked() { t.row.Lookups++ }

// Confirmed marks that Saxo showed it so.
func (t *Trace) Confirmed(positionID string) {
	if t.row.Outcome != "" {
		return
	}
	t.row.ConfirmedAt, t.row.Outcome = time.Now().UTC(), confirmed
	if positionID != "" {
		t.row.PositionID = positionID
	}
}

// GaveUp marks that every look was made and Saxo never showed it. cancelled is whether Saxo took the order back, nil when it
// was not asked to.
func (t *Trace) GaveUp(detail string, cancelled *bool) { t.ended(gaveUp, detail, cancelled) }

// Failed marks that something else stopped what follows an order that Saxo has.
func (t *Trace) Failed(detail string, cancelled *bool) { t.ended(failed, detail, cancelled) }

func (t *Trace) ended(outcome, detail string, cancelled *bool) {
	if t.row.Outcome != "" {
		return
	}
	t.row.GaveUpAt, t.row.Outcome, t.row.CancelAccepted = time.Now().UTC(), outcome, cancelled
	t.row.Detail = pytext.Head(detail, longestDetail)
}
