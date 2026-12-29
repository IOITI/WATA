package simulated

import (
	"cmp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/turbo"
)

// What a signal asks for.
const (
	EnterLong     = string(turbo.Long)
	EnterShort    = string(turbo.Short)
	ClosePosition = "close-position"
	CloseLong     = "close-long"
	CloseShort    = "close-short"
)

// Where a signal of a run comes from.
const (
	FromPine     = "pine"
	FromJournal  = "journal"
	FromSchedule = "schedule"
	FromRandom   = "random"
)

// Event is a signal on its way to the trader.
type Event struct {
	ID         int
	Source     string
	Action     string
	ArrivedAt  float64 // when the trader can see it
	AlertAt    float64 // the signal's own time, which its age is counted from
	Indice     string
	Confidence *float64
	Detail     *pyjson.Object // what its record keeps beside: the bar, the alert, the journal's row
}

// Enters says whether an action asks for a new position.
func Enters(action string) bool { return action == EnterLong || action == EnterShort }

// closes is the side an action closes, "" for both; false when it closes nothing.
func closes(action string) (side turbo.Direction, is bool) {
	switch action {
	case ClosePosition:
		return "", true
	case CloseLong:
		return turbo.Long, true
	case CloseShort:
		return turbo.Short, true
	}
	return "", false
}

// Closes says whether an action asks for a sale.
func Closes(action string) bool {
	_, is := closes(action)
	return is
}

// byArrival is the order the signals reach the trader in.
func byArrival(a, b Event) int {
	return cmp.Or(cmp.Compare(a.ArrivedAt, b.ArrivedAt), cmp.Compare(a.ID, b.ID))
}

// kept is what a busy trader reads of the signals that came while it was busy: the web server's store keeps the newest of
// each index by the signal's own time, a "close-position" never replacing an entry of the same moment. In the order they
// came.
func kept(waiting []Event) []Event {
	var store []Event
	for _, event := range waiting {
		i := slices.IndexFunc(store, func(one Event) bool { return one.Indice == event.Indice })
		if i < 0 {
			store = append(store, event)
			continue
		}
		if there := store[i]; event.AlertAt < there.AlertAt ||
			event.AlertAt == there.AlertAt && event.Action == ClosePosition && Enters(there.Action) {
			continue
		}
		store[i] = event
	}
	slices.SortStableFunc(store, byArrival)
	return store
}

// What became of a signal.
const (
	Executed = "executed"
	Refused  = "refused"
	Failed   = "failed"
	Unpriced = "unpriced" // nothing was recorded to trade it on
	Closed   = "closed"
	Ignored  = "ignored"
	// NotASignal is an alert of a script that its rule reads as none: it never reaches an account.
	NotASignal = "not_a_signal"
)

// Fates are those of the signals that reach an account, in the order a day counts them.
var Fates = []string{Executed, Refused, Failed, Unpriced, Closed, Ignored}

// The names of what a signal failed on, beside those of the rules that refuse one.
const (
	InsufficientFunds = "insufficient_funds"
	OrderRejected     = "order_rejected"
	// Saxo refuses an order the account's cash does not cover at the price it fills at.
	FundsRefused = "funds_refused"
	// The web server keeps the newest signal of an index: one replaced while the trader was busy never reaches it.
	Superseded      = "superseded"
	UnknownAction   = "unknown_action"
	NoRecordedTurbo = "no_recorded_turbo"
	RecordingGap    = "recording_gap"
	NoMarket        = "no_market"
	NoTurboInRange  = "no_turbo_in_range"
	NoTurboInSpread = "no_turbo_within_spread"
	NoAsk           = "no_ask"
)

// Signal is what a run keeps of a signal. An empty text is a null of its file.
type Signal struct {
	ID         int
	Day        string
	Source     string
	Action     string
	Indice     string
	Confidence *float64
	ArrivedAt  string
	DecidedAt  string
	Fate       string
	Rule       string // what refused it, or made it fail
	Reason     string
	TradeID    int   // the trade it opened, 0 for none
	Sold       []int // the trades it closed
	Looked     *Looked
	Detail     *pyjson.Object
	Selection  []Candidate // what the trader looked at, when it bought nothing; nil when it did not look
	Refusals   []RefusedOrder
	Limit      *Limit // of its order, nil for one at the market
}

// Looked counts the turbos the trader looked at for an entry.
type Looked struct{ At, Quoted, InRange int }

// Candidate is a turbo the trader looked at.
type Candidate struct {
	ID       int64
	Symbol   *string
	Issuer   *string
	Level    float64
	Bid, Ask *float64
	InRange  bool
	Chosen   bool
}

// RefusedOrder is an order Saxo refused for funds before the last one: how many turbos, at what price, for how much.
type RefusedOrder struct {
	Units int
	Price float64
	Cost  float64
}

// Object is the signal as signals.json has it.
func (s *Signal) Object() *pyjson.Object {
	var looked *pyjson.Object
	if s.Looked != nil {
		looked = pyjson.Obj("looked_at", s.Looked.At, "quoted", s.Looked.Quoted, "in_range", s.Looked.InRange)
	}
	said := pyjson.Obj(
		"id", s.ID, "day", s.Day, "source", s.Source, "action", textOrNull(s.Action), "indice", s.Indice,
		"confidence", pyjson.OrNull(s.Confidence), "arrived_at", textOrNull(s.ArrivedAt), "decided_at", textOrNull(s.DecidedAt),
		"fate", s.Fate, "rule", textOrNull(s.Rule), "reason", textOrNull(s.Reason), "trade_id", idOrNull(s.TradeID),
		"closed_trade_ids", s.Sold, "candidates", looked,
	)
	for key, value := range s.Detail.All() {
		said.Set(key, value)
	}
	if s.Selection != nil {
		said.Set("selection", candidates(s.Selection))
	}
	if len(s.Refusals) > 0 {
		said.Set("refused_for_funds", refusals(s.Refusals))
	}
	if s.Limit != nil {
		said.Set("limit", s.Limit.Object())
	}
	return said
}

func candidates(looked []Candidate) []*pyjson.Object {
	said := make([]*pyjson.Object, len(looked))
	for i, one := range looked {
		said[i] = pyjson.Obj(
			"instrument_id", one.ID, "symbol", pyjson.OrNull(one.Symbol), "issuer", pyjson.OrNull(one.Issuer), "barrier", one.Level,
			"bid", pyjson.OrNull(one.Bid), "ask", pyjson.OrNull(one.Ask), "in_range", one.InRange, "chosen", one.Chosen,
		)
	}
	return said
}

func refusals(orders []RefusedOrder) []*pyjson.Object {
	said := make([]*pyjson.Object, len(orders))
	for i, one := range orders {
		said[i] = pyjson.Obj("units", one.Units, "price", one.Price, "cost", cents(one.Cost))
	}
	return said
}

func textOrNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func idOrNull(id int) any {
	if id == 0 {
		return nil
	}
	return id
}
