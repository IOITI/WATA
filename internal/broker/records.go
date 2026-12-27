package broker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// What was asked of Saxo's order endpoint, and what came of it.
const (
	place  = "place"
	cancel = "cancel"

	accepted = "accepted"
	refused  = "refused"   // Saxo answered that it did not
	noAnswer = "no_answer" // none came: Saxo may have done it all the same
)

// writeWithin is how long a row has to be written.
const writeWithin = 5 * time.Second

// writeAgain are the pauses before a purchase's row is tried again, some twenty minutes in all: by it the position monitor
// finds a position whose own row was lost with the database.
var writeAgain = []time.Duration{
	time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
}

// Rows are those that Records writes (postgres.DB).
type Rows interface {
	RecordOrder(ctx context.Context, o postgres.Order) error
	RecordExecution(ctx context.Context, e postgres.OrderExecution) error
	RecordRequest(ctx context.Context, r postgres.OrderRequest) error
}

// Records writes down every request made to Saxo's order endpoint, with Saxo's answer, and what became of each order. The
// console's pages say from it why an order was refused, or how long Saxo took.
//
// All of it is written in the background: nothing that trades waits for a row, nor is told that one failed. There is one
// exception, where WATA has several servers (Confirm).
type Records struct {
	// Confirm writes the row of a purchase about to leave, and gives no error only once the server that would take over has it
	// too (postgres.DB). The purchase waits for it, and does not leave without it: that server then knows of every purchase
	// that Saxo may still carry out, whatever became of this one, and finds its position. nil where WATA has one server.
	Confirm func(ctx context.Context, r postgres.OrderRequest) error

	rows    Rows
	by      string
	log     *slog.Logger
	writing program.Background
}

// NewRecords makes those of a service, by its name.
func NewRecords(rows Rows, by string, log *slog.Logger) *Records {
	return &Records{rows: rows, by: by, log: logging.Named(log, "src.trade.order_tracker")}
}

// Wait gives the rows being written a time to end in, at a stop.
func (r *Records) Wait() { r.writing.Wait(writeWithin) }

// Keep writes what is known of an order now, and the order itself when nothing else does: a sale, or a purchase that gave
// no position. One that Saxo never took is no order.
func (r *Records) Keep(t *Trace, order *postgres.Order) {
	execution := t.row
	if execution.OrderID == "" {
		return
	}
	execution.RecordedBy = r.by
	r.writing.Go(r.log, "Could not keep what became of order "+execution.OrderID, func() {
		// Two rows, each tried: one that fails does not lose the other.
		if order != nil {
			r.write("Could not record order "+order.ID, func(ctx context.Context) error { return r.rows.RecordOrder(ctx, *order) })
		}
		r.write("Could not keep what became of order "+execution.OrderID, func(ctx context.Context) error {
			return r.rows.RecordExecution(ctx, execution)
		})
	})
}

func (r *Records) write(otherwise string, row func(ctx context.Context) error) (written bool) {
	err := tried(row)
	if err != nil {
		r.log.Warn(otherwise + ": " + Repr(err))
	}
	return err == nil
}

// writeAtLast writes a row, again and again while it cannot.
func (r *Records) writeAtLast(otherwise string, row func(ctx context.Context) error) {
	if r.write(otherwise, row) {
		return
	}
	for _, long := range writeAgain {
		time.Sleep(long)
		if tried(row) == nil {
			return
		}
	}
}

func tried(row func(ctx context.Context) error) error {
	ctx, end := context.WithTimeout(context.Background(), writeWithin)
	defer end()
	return row(ctx)
}

// Why is what whoever asks something of the order endpoint knows of it, for the record.
type Why struct {
	Purpose    Purpose
	PositionID string // the one that is sold, or given a stop
	SignalUUID string // the signal behind a purchase
	Direction  string // long or short
	Reason     string // the exit's rule, "Explicit Close (...)"...
	Instrument saxo.Instrument
	PriceSeen  *float64 // the ask or the bid it is decided on
}

// request is one made to Saxo's order endpoint: described before it leaves, written down once it is answered.
type request struct {
	row     postgres.OrderRequest
	records *Records
}

// about describes a request. order is the order in its body, which is the body itself but for a stop.
func (r *Records) about(operation string, body, order *pyjson.Object, why Why) *request {
	uic, _ := pyjson.Whole(order.Get("Uic"))
	row := postgres.OrderRequest{
		ID: saxo.RequestID(), RequestedAt: time.Now().UTC(), RecordedBy: r.by, Operation: operation,
		Purpose: string(why.Purpose), PositionID: why.PositionID, SignalUUID: why.SignalUUID, Direction: why.Direction,
		Reason:     pytext.Head(why.Reason, longestDetail),
		Instrument: postgres.Instrument{Name: why.Instrument.Name, Symbol: why.Instrument.Symbol, Currency: why.Instrument.Currency},
		AssetType:  order.Text("AssetType"), Side: order.Text("BuySell"), OrderType: order.Text("OrderType"), PriceSeen: why.PriceSeen,
		Body: kept(withoutKeys(body)),
	}
	if order.Has("Uic") {
		number := int(uic)
		row.Instrument.UIC = &number
	}
	if amount, is := pyjson.Kept(order.Get("Amount")); is {
		size := amount.Float()
		row.Amount = &size
	}
	if row.PositionID == "" {
		row.PositionID = body.Text("PositionId")
	}
	return &request{row, r}
}

// leaves writes down a purchase as it leaves, as one without an answer yet: a service that ends before Saxo's answer is
// written would leave a position that nobody knows WATA bought. Its error, a saxo.NotSent, is why it may not leave.
func (r *request) leaves(ctx context.Context) error {
	leaving := r.row
	leaving.Outcome, leaving.ErrorMessage = noAnswer, "Sent: no answer was written down yet"
	if r.records.Confirm == nil {
		fault.Guard(r.records.log, r.unkept(), func() { (&request{leaving, r.records}).write() })
		return nil
	}
	err := fault.Try(func() error { return r.records.Confirm(ctx, leaving) })
	if err == nil {
		return nil
	}
	err = saxo.Unsent(&unconfirmed{err})
	r.failed(err, nil)
	return err
}

// unconfirmed is a purchase that the server that would take over may not know of.
type unconfirmed struct{ cause error }

func (u *unconfirmed) Unwrap() error { return u.cause }
func (u *unconfirmed) Error() string {
	why := Words(u.cause)
	if errors.Is(u.cause, context.DeadlineExceeded) { // which Python's name says without a word
		why = "it was not confirmed in time"
	}
	return "The server that would take over could not be told of it first (" + why + ")"
}

// done writes down that Saxo did what it was asked. orderID is the order it gave, "" for a cancellation. Like failed, it
// is said when it cannot, and nothing more: a fault here would read as an order that Saxo did not take.
func (r *request) done(answer *pyjson.Object, orderID string) {
	fault.Guard(r.records.log, r.unkept(), func() {
		r.row.AnsweredAt, r.row.Outcome, r.row.Answer = time.Now().UTC(), accepted, answerKept(answer)
		if orderID != "" {
			r.row.OrderID = orderID
		}
		r.write()
	})
}

func (r *request) unkept() string { return fmt.Sprintf("Could not keep request %s to Saxo", r.row.ID) }

// failed writes down that it did not, and why. answer is Saxo's when it answered well, and gave no order's id.
func (r *request) failed(err error, answer *pyjson.Object) {
	fault.Guard(r.records.log, r.unkept(), func() { r.refused(err, answer) })
}

func (r *request) refused(err error, answer *pyjson.Object) {
	r.row.AnsweredAt = time.Now().UTC()
	refusal, silence, unsent := (*saxo.Refusal)(nil), (*ask.Unanswered)(nil), (*saxo.NotSent)(nil)
	switch {
	case errors.As(err, &unsent):
		code := postgres.NotSent
		r.row.Outcome, r.row.ErrorCode, r.row.ErrorMessage = failed, &code, unsent.Error()
	case errors.As(err, &refusal):
		// Saxo's own answer is kept: what is raised of it says less.
		answered := any(refusal.Body)
		if read, err := pyjson.UnmarshalString(refusal.Body); err == nil {
			answered = read
		}
		code, message := saxo.Parts(answered)
		if message == "" {
			message = refusal.Reason
		}
		r.row.Outcome, r.row.HTTPStatus, r.row.ErrorMessage, r.row.Answer = refused, &refusal.Status, message, kept(refusal.Body)
		if code != "" {
			r.row.ErrorCode = &code
		}
	case errors.Is(err, context.Canceled):
		r.row.Outcome, r.row.ErrorMessage = noAnswer, "Stopped before Saxo answered: the service was stopping"
	case errors.As(err, &silence):
		r.row.Outcome, r.row.ErrorMessage = noAnswer, Words(err)
	default:
		r.row.Outcome, r.row.ErrorMessage = failed, Words(err)
	}
	if refusal == nil {
		r.row.ErrorMessage = pytext.Head(r.row.ErrorMessage, longestDetail)
		r.row.Answer = answerKept(answer)
	}
	r.write()
}

func (r *request) write() {
	row, unkept := r.row, r.unkept()
	r.records.writing.Go(r.records.log, unkept, func() {
		keep := func(ctx context.Context) error { return r.records.rows.RecordRequest(ctx, row) }
		if row.Purpose == string(ToOpen) && row.Operation == place && !row.AnsweredAt.IsZero() {
			r.records.writeAtLast(unkept, keep)
		} else {
			r.records.write(unkept, keep)
		}
	})
}

// Words say an error as the rows, the journal and the messages do: by the name Python gives it, then its text.
func Words(err error) string {
	kind, words := named(err)
	return kind + ": " + words
}

// named is an error by its name and its text, which is empty for a time that ran out.
func named(err error) (kind, words string) {
	if postgres.Failed(err) {
		return postgres.Words(err)
	}
	if silent, is := err.(*ask.Unanswered); is { //nolint:errorlint // the error itself
		return silent.Kind, silent.Words
	}
	return Kind(err), err.Error()
}

// Repr is an error as Python's repr writes an exception.
func Repr(err error) string {
	kind, words := Kind(err), saxo.Made(err)
	if postgres.Failed(err) {
		kind, words = postgres.Words(err)
	}
	if words == "" {
		return kind + "()"
	}
	if number, text, is := strings.Cut(strings.TrimPrefix(words, "[Errno "), "] "); is && strings.HasPrefix(words, "[Errno ") { // the system's: made of both
		return kind + "(" + number + ", " + pytext.Repr(text) + ")"
	}
	return kind + "(" + pytext.Repr(words) + ")"
}

// Kind is what an error of Saxo's or of the database's is called in WATA's logs, its journal and its messages: Python's
// exception.
func Kind(err error) string {
	if named, is := err.(interface{ Kind() string }); is { //nolint:errorlint // its own, whatever it comes from
		return named.Kind()
	}
	if postgres.Failed(err) {
		return postgres.Kind(err)
	}
	return saxo.Kind(err)
}

// kept is a body as it is kept: a text as it is, the rest as JSON, cut to what a row holds.
func kept(body any) *string {
	text, is := body.(string)
	if !is {
		text = string(pyjson.MustMarshal(body, pyjson.Style{Unicode: true}))
	}
	text = pytext.Head(text, longestDetail)
	return &text
}

func answerKept(answer *pyjson.Object) *string {
	if answer == nil {
		return nil
	}
	return kept(answer)
}

// withoutKeys is a body without the keys of the account, at any depth: they are never written down.
func withoutKeys(value any) any {
	switch value := value.(type) {
	case *pyjson.Object:
		shown := &pyjson.Object{}
		for key, one := range value.All() {
			if key != "AccountKey" && key != "ClientKey" {
				shown.Set(key, withoutKeys(one))
			}
		}
		return shown
	case []any:
		shown := make([]any, len(value))
		for i, one := range value {
			shown[i] = withoutKeys(one)
		}
		return shown
	}
	return value
}
