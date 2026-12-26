package saxo

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Whoever sends an order has to know which of four things happened: Saxo refused it (Refusal), Saxo's answer never came
// and nobody knows whether it was carried out (a Failure over an ask.Unanswered), its answer could not be read (a Failure
// over anything else), or it never left (NotSent). The journal of the requests, the logs and the messages say the same with the names Python's
// exceptions had, which Kind gives.

// The names of what goes wrong with a request to Saxo.
const (
	KindRefused      = "SaxoApiError"
	KindOrderRefused = "OrderPlacementError"
	KindFundsShort   = "InsufficientFundsException"
	KindLoginRefused = "TokenAuthenticationException"
	KindFailed       = "ApiRequestException"
	KindNotSent      = "OrderNotSentException"
)

// insufficientFunds is Saxo's code for an order the account's cash does not cover.
const insufficientFunds = "InsufficientFunds"

// Kind is the name of an error of this package or of the login, as WATA's journal and messages say it before its text:
// Python's exceptions'. It is "Exception" for any other error.
func Kind(err error) string {
	if named := (interface{ Kind() string })(nil); errors.As(err, &named) {
		return named.Kind()
	}
	if silence := (*ask.Unanswered)(nil); errors.As(err, &silence) {
		return silence.Kind
	}
	return "Exception"
}

// Made is what an error was made with, without what its words add to it: what Python's repr shows of an exception.
func Made(err error) string {
	if one := (interface{ made() string })(nil); errors.As(err, &one) {
		return one.made()
	}
	return wordsOf(err)
}

// wordsOf is the text of an error: httpx has none for some of the ways an answer does not come.
func wordsOf(err error) string {
	if silence := (*ask.Unanswered)(nil); errors.As(err, &silence) {
		return silence.Words
	}
	return err.Error()
}

// said is a text Saxo may leave out.
type said struct {
	text string
	is   bool
}

func say(value any) said {
	if value == nil {
		return said{}
	}
	return said{pytext.Str(value), true}
}

// String is the text, or None when there is none, as the logs write it.
func (s said) String() string {
	if !s.is {
		return "None"
	}
	return s.text
}

// Parts are Saxo's code and message in the body of an answer, "" for one it does not give.
//
// Saxo puts them under ErrorInfo when it refuses an order, at the top level for most other refusals, with the fields it did
// not accept in ModelState. A body that is not JSON, and is given as its text, is its own message.
func Parts(body any) (code, message string) {
	c, m := parts(body)
	return c.text, m.text
}

func parts(body any) (code, message said) {
	if text, is := body.(string); is {
		text = pytext.Strip(text)
		return said{}, said{text, text != ""}
	}
	object, is := body.(*pyjson.Object)
	if !is {
		return said{}, said{}
	}
	from, _ := object.Get("ErrorInfo").(*pyjson.Object)
	if !pyjson.Truthy(from.Get("ErrorCode")) && !pyjson.Truthy(from.Get("Message")) {
		from = object
	}
	code, message = say(from.Get("ErrorCode")), say(from.Get("Message"))
	if fields := refusedFields(object); fields != "" {
		if pyjson.Truthy(from.Get("Message")) {
			fields = message.text + " (" + fields + ")"
		}
		message = said{fields, true}
	}
	return code, message
}

// refusedFields are the fields of a request Saxo did not accept, each with what is wrong with it.
func refusedFields(body *pyjson.Object) string {
	state, _ := body.Get("ModelState").(*pyjson.Object)
	var fields []string
	for field, problems := range state.All() {
		list, is := problems.([]any)
		if !is {
			list = []any{problems}
		}
		for _, problem := range list {
			if pyjson.Truthy(problem) {
				fields = append(fields, field+": "+pytext.Str(problem))
			}
		}
	}
	return strings.Join(fields, "; ")
}

// ending is how the text of a refusal ends: with what Saxo answered.
func ending(body any) string {
	if !pyjson.Truthy(body) {
		return ""
	}
	if _, is := body.(*pyjson.Object); !is {
		return " (Saxo Details: " + pytext.Str(body) + ")"
	}
	code, message := parts(body)
	switch {
	case !code.is && !message.is:
		// A shape Saxo does not document: shown as it came.
		return " (Saxo: " + pytext.ReprOf(body) + ")"
	case code.text == "":
		return " (Saxo: " + cmp.Or(message.text, "no message") + ")"
	}
	return " (Saxo: " + cmp.Or(message.text, "no message") + " [" + code.text + "])"
}

func ofStatus(status int) string {
	if status == 0 {
		return ""
	}
	return fmt.Sprintf(" (Status: %d)", status)
}

// Refusal is Saxo's answer to a request it did not carry out: a status of 400 or more, and mostly why.
type Refusal struct {
	Status int
	Reason string // HTTP's words for the status, as the answer gave them
	Body   string // the answer

	read          any    // the same read: an object, or its text when it is none
	why           string // what Saxo says of it, or HTTP
	kind, message string
	token         string // the login's, which the request carried: said nowhere
}

// refuse reads the answer to a request Saxo did not carry out.
func refuse(status int, reason, body string) *Refusal {
	r := &Refusal{Status: status, Reason: reason, Body: body, read: body, why: body}
	object := (*pyjson.Object)(nil)
	if read, err := pyjson.UnmarshalString(body); err == nil {
		if object, _ = read.(*pyjson.Object); object != nil {
			r.read = object
			_, message := parts(object)
			r.why = cmp.Or(message.text, reason)
		}
	}
	switch {
	// Its code is looked for at the top level alone: an order is refused under ErrorInfo, which RefusedForFunds reads.
	case status == http.StatusBadRequest && object.Get("ErrorCode") == insufficientFunds:
		r.kind, r.message = KindFundsShort, cmp.Or(r.why, "Insufficient funds")
	case status == http.StatusUnauthorized:
		r.kind, r.message = KindLoginRefused, "API returned 401: "+r.why
	default:
		r.kind, r.message = KindRefused, fmt.Sprintf("Saxo API Error (%d): %s", status, r.why)
	}
	return r
}

// logged is the line that says it, with the name of the request refused.
func (r *Refusal) logged(request string) string {
	code, _ := parts(r.read)
	return fmt.Sprintf("Saxo API Error (async): Status=%d, Code=%s, Msg=%s, Endpoint=%s", r.Status, code, r.why, request)
}

// Kind says which of Python's exceptions it was: KindRefused, KindFundsShort or KindLoginRefused.
func (r *Refusal) Kind() string { return r.kind }

// made is what it says before what Saxo answered.
func (r *Refusal) made() string { return r.message }

func (r *Refusal) Error() string {
	switch r.kind {
	case KindFundsShort:
		return r.message + ending(r.read)
	case KindLoginRefused:
		if !pyjson.Truthy(r.read) {
			return r.message
		}
		return r.message + " (Saxo Details: " + pytext.Str(r.read) + ")"
	}
	return r.message + ofStatus(r.Status) + ending(r.read)
}

// Answer is what Saxo answered, read: an object, or the text of a body that is none.
func (r *Refusal) Answer() any { return r.read }

// Failure is a request that went wrong otherwise than by a refusal: an ask.Unanswered is under it, when its answer did not
// come or not whole, or what could not be read of the answer.
type Failure struct {
	Path  string // what was asked
	cause error
}

// Kind is KindFailed.
func (f *Failure) Kind() string  { return KindFailed }
func (f *Failure) Unwrap() error { return f.cause }
func (f *Failure) made() string  { return "Unexpected request error: " + wordsOf(f.cause) }
func (f *Failure) Error() string { return f.made() + ", Endpoint: " + f.Path }

// odd is an answer of another shape than Saxo documents, in the words Python had for reading it all the same. It is never
// taken for an empty answer: a position that is not among Saxo's is taken for sold.
type odd struct{ kind, message string }

func (o *odd) Kind() string  { return o.kind }
func (o *odd) Error() string { return o.message }

// noObject says that a value is none of JSON's objects, noList that it is no list, noParts that it is neither.
func noObject(value any) error {
	return &odd{"AttributeError", "'" + pyjson.TypeName(value) + "' object has no attribute 'get'"}
}

func noList(value any) error {
	return &odd{"TypeError", "'" + pyjson.TypeName(value) + "' object is not iterable"}
}

func noParts(value any) error {
	return &odd{"TypeError", "'" + pyjson.TypeName(value) + "' object is not subscriptable"}
}

// OrderRefusal is an order that Saxo did not take, with the order.
type OrderRefusal struct {
	Order  *pyjson.Object
	Status int // 0 when Saxo answered well, and gave no order's id

	message string
	answer  any
	cause   error
}

// OrderRefused says which order a refusal is of. An error that is not Saxo's plain refusal is given back as it is: cash that
// does not cover the order, a login refused and an answer that never came are each told apart by whoever sent the order.
func OrderRefused(order *pyjson.Object, err error) error {
	refusal := (*Refusal)(nil)
	if !errors.As(err, &refusal) || refusal.kind != KindRefused {
		return err
	}
	message := "API error placing order"
	if !pyjson.Truthy(refusal.read) {
		message += ": " + refusal.message // said by nothing else
	}
	return &OrderRefusal{Order: order, Status: refusal.Status, message: message, answer: refusal.read, cause: err}
}

// OrderUnnamed is an order Saxo answered well to, without giving its id: nothing can be made of it.
func OrderUnnamed(order *pyjson.Object, answer any) error {
	return &OrderRefusal{Order: order, message: "Response missing OrderId.", answer: answer}
}

// Kind is KindOrderRefused.
func (o *OrderRefusal) Kind() string { return KindOrderRefused }

// Answer is what Saxo answered, read.
func (o *OrderRefusal) Answer() any   { return o.answer }
func (o *OrderRefusal) Unwrap() error { return o.cause }

func (o *OrderRefusal) Error() string {
	text := o.message + ofStatus(o.Status) + ending(o.answer)
	if o.Order.Len() == 0 {
		return text
	}
	of := func(keys ...string) string {
		for _, key := range keys {
			if o.Order.Has(key) {
				return pytext.Str(o.Order.Get(key))
			}
		}
		return "Unknown"
	}
	return fmt.Sprintf("%s (Order: %s %s units of %s)", text, of("BuySell", "OrderType"), of("Amount"), of("Uic"))
}

// RefusedForFunds says whether Saxo refused a request because the account's cash does not cover it, wherever its answer says
// so. WATA's own refusal of an order it cannot pay for, made before any order is sent, is not one.
func RefusedForFunds(err error) bool {
	answered := (interface{ Answer() any })(nil)
	if !errors.As(err, &answered) {
		return false
	}
	code, _ := parts(answered.Answer())
	return code.is && code.text == insufficientFunds
}
