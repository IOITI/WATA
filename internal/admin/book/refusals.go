package book

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

const (
	// apartFrom is how long after an attempt the next one is another run's, though it is for the same position.
	apartFrom = 5 * time.Minute
	// shownAttempts are those a run carries, the last ones. Its count and its answers are of all of them.
	shownAttempts = 50
	// Resting orders that are cancelled this soon before a sale are part of the attempt to sell.
	cancelledBefore = 30 * time.Second
)

// request is one to Saxo's orders, with what is read of its row.
type request struct {
	row                          *pyjson.Object
	at                           time.Time
	id                           string
	operation, purpose, outcome  string
	position, signal, order, who string
}

// inOrder reads requests in the order of their moments. One without a moment is left out.
func inOrder(rows []*pyjson.Object) []request {
	requests := make([]request, 0, len(rows))
	for _, row := range rows {
		if moment := at(row, "requested_at"); !moment.IsZero() {
			requests = append(requests, request{
				row: row, at: moment, id: text(row, "request_id"), operation: text(row, "operation"), purpose: text(row, "purpose"),
				outcome: text(row, "outcome"), position: text(row, "position_id"), signal: text(row, "signal_uuid"), order: text(row, "order_id"),
				who: text(row, "recorded_by"),
			})
		}
	}
	sortByMoment(requests)
	return requests
}

func sortByMoment(requests []request) {
	slices.SortStableFunc(requests, func(a, b request) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.id, b.id)) })
}

func rowsOf(requests []request) []*pyjson.Object {
	rows := make([]*pyjson.Object, len(requests))
	for i := range requests {
		rows[i] = requests[i].row
	}
	return rows
}

func (r *request) places() bool  { return r.operation == "place" }
func (r *request) cancels() bool { return r.operation == "cancel" }
func (r *request) taken() bool   { return r.outcome == "accepted" }

// intent is what a request was for: the sale of a position, or its stop; the purchase a signal asks for; or itself alone.
type intent struct{ purpose, of, id string }

func (r *request) intent() intent {
	switch {
	case r.position != "" && (r.purpose == "close" || r.purpose == "stop"):
		return intent{r.purpose, "position", r.position}
	case r.signal != "":
		return intent{r.purpose, "signal", r.signal}
	}
	return intent{"", "alone", r.id}
}

// run is some attempts with one intent that Saxo took none of.
type run struct {
	attempts []request
	followed any // the order Saxo took after them
}

// Refusals are the orders that Saxo did not take, in runs, the last one first. A run is the attempts made with one intent.
// It ends when Saxo takes one, which is then the order that went through after it, or after five minutes without any. Each
// is shaped as an order is, so that a page lists both alike.
func Refusals(rows []*pyjson.Object) []*pyjson.Object {
	requests := inOrder(rows)
	open := map[intent]*run{}
	var runs []*run
	var cancelled []request
	for _, r := range requests {
		if r.cancels() {
			cancelled = append(cancelled, r)
		}
		if !r.places() {
			continue
		}
		wanted := r.intent()
		current := open[wanted]
		if r.taken() {
			if current != nil {
				current.followed = pyjson.Obj("order_id", r.row.Get("order_id"), "requested_at", r.at)
				delete(open, wanted)
			}
			continue
		}
		if current == nil || r.at.Sub(current.attempts[len(current.attempts)-1].at) > apartFrom {
			current = &run{}
			open[wanted] = current
			runs = append(runs, current)
		}
		current.attempts = append(current.attempts, r)
	}
	slices.SortStableFunc(runs, func(a, b *run) int { return b.attempts[0].at.Compare(a.attempts[0].at) })
	shown := make([]*pyjson.Object, len(runs))
	for i, r := range runs {
		shown[i] = r.object(cancelled)
	}
	return shown
}

// sameForAll are the fields that every attempt of a run has alike. The last one that has it says it.
var sameForAll = []string{
	"purpose", "position_id", "signal_uuid", "action", "instrument_name", "instrument_symbol", "instrument_uic", "instrument_currency", "asset_type",
}

func (r *run) object(cancelled []request) *pyjson.Object {
	first, last := r.attempts[0], r.attempts[len(r.attempts)-1]
	// Named by its first attempt, which stays as the run grows.
	o := pyjson.Obj("run_id", first.row.Get("request_id"))
	for _, field := range sameForAll {
		o.Set(field, nil)
		for _, attempt := range slices.Backward(r.attempts) {
			if value := attempt.row.Get(field); value != nil {
				o.Set(field, value)
				break
			}
		}
	}
	for _, named := range [][2]string{{"buy_sell", "buy_sell"}, {"order_amount", "amount"}, {"order_type", "order_type"}, {"instrument_price", "price_seen"}} {
		o.Set(named[0], last.row.Get(named[1]))
	}
	var who []string
	refused, silent := false, false
	for _, attempt := range r.attempts {
		who = append(who, attempt.who)
		refused = refused || attempt.outcome == "refused"
		silent = silent || attempt.outcome == "no_answer"
	}
	outcome := "error"
	switch {
	case refused:
		outcome = "refused"
	case silent:
		outcome = "no_answer"
	}
	o.Set("reason", last.row.Get("reason")).Set("first_at", first.at).Set("last_at", last.at).Set("answered_at", last.row.Get("answered_at")).
		Set("count", len(r.attempts)).Set("outcome", outcome).
		// Saxo's latest answer, where the page looks for words and what it exports.
		Set("http_status", last.row.Get("http_status")).Set("error_code", last.row.Get("error_code")).Set("error_message", last.row.Get("error_message")).
		Set("recorded_by", distinct(who)).Set("answers", r.answers()).Set("followed_by", r.followed)

	shown := slices.Clone(r.attempts[max(0, len(r.attempts)-shownAttempts):])
	if position := text(o, "position_id"); position != "" && text(o, "purpose") == "close" {
		since := first.at.Add(-cancelledBefore)
		for _, c := range cancelled {
			if c.position == position && !c.at.Before(since) && !c.at.After(last.at) {
				shown = append(shown, c)
			}
		}
		sortByMoment(shown)
	}
	return o.Set("requests", rowsOf(shown)).Set("requests_total", len(r.attempts))
}

// answers are what Saxo said to a run's attempts, each answer once with how many times it came, the most common first.
func (r *run) answers() []*pyjson.Object {
	type answer struct{ outcome, status, code, message any }
	type given struct {
		answer
		count       int
		first, last time.Time
	}
	found := map[answer]*given{}
	var all []*given
	for _, attempt := range r.attempts {
		said := answer{attempt.row.Get("outcome"), attempt.row.Get("http_status"), attempt.row.Get("error_code"), attempt.row.Get("error_message")}
		one := found[said]
		if one == nil {
			one = &given{answer: said, first: attempt.at}
			found[said] = one
			all = append(all, one)
		}
		one.count++
		one.last = attempt.at
	}
	slices.SortStableFunc(all, func(a, b *given) int { return cmp.Or(cmp.Compare(b.count, a.count), a.first.Compare(b.first)) })
	rows := make([]*pyjson.Object, len(all))
	for i, one := range all {
		rows[i] = pyjson.Obj("outcome", one.outcome, "http_status", one.status, "error_code", one.code, "error_message", one.message,
			"count", one.count, "first_at", one.first, "last_at", one.last)
	}
	return rows
}

// attach gives each order the requests that are its own, the first one first: the one that placed it, the cancellations
// that name it, and the resting orders of the same position cancelled just before it, which are part of the same sale.
func attach(orders, rows []*pyjson.Object) {
	requests := inOrder(rows)
	wanted, found := map[string]bool{}, map[string][]request{}
	for _, order := range orders {
		wanted[text(order, "order_id")] = true
	}
	delete(wanted, "")
	var placed []request
	for _, r := range requests {
		if r.places() && r.taken() && wanted[r.order] {
			placed = append(placed, r)
			found[r.order] = append(found[r.order], r)
		}
	}
	for _, r := range requests {
		if !r.cancels() {
			continue
		}
		named := false
		for id := range strings.SplitSeq(r.order, ",") { // Saxo takes several at once
			if id = strings.TrimSpace(id); wanted[id] {
				found[id] = append(found[id], r)
				named = true
			}
		}
		if named || r.purpose != "close" || r.position == "" {
			continue
		}
		for _, sale := range placed {
			if sale.purpose == "close" && sale.position == r.position && !sale.at.Before(r.at) && !sale.at.After(r.at.Add(cancelledBefore)) {
				found[sale.order] = append(found[sale.order], r)
				break
			}
		}
	}
	for _, order := range orders {
		own := found[text(order, "order_id")]
		sortByMoment(own)
		order.Set("requests", rowsOf(own))
	}
}
