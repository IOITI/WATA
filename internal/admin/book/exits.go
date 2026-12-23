package book

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/trades"
)

// sold is a trade that ended, with what is known of its signal and of the worst it reached.
type sold struct {
	ID            string
	Reason        *string
	Percent, Best *float64
	Euros, Paid   *float64
	Hour, Weekday *int // of its opening, in the trading timezone; Monday is 1
	Seconds       *float64
	signal        *itsSignal
	rule          string // the one whose signal opened it, "" for none
	worst         *float64
}

// itsSignal is what the trader's journal says of the signal that opened a position.
type itsSignal struct {
	Position   string
	Confidence *float64
	ID         *string
	Delay      *float64 // in seconds, from the signal's own moment to the trader's decision
}

// Exits says how the trades closed on some days ended: by what sold them, by when they were bought, by how long they were
// held, and by what there was to know of their signals.
func (b *Book) Exits(ctx context.Context, days Days) (*pyjson.Object, error) {
	which := clauses{given: []any{b.Zone.String()}, all: []string{"position_status = 'Closed'", "execution_time_close IS NOT NULL"}}
	const day = "(execution_time_close AT TIME ZONE $1)::date"
	if days.From != nil {
		which.add("%s >= %s::date", day, which.give(days.From.String()))
	}
	if days.To != nil {
		which.add("%s <= %s::date", day, which.give(days.To.String()))
	}
	type row struct {
		ID                         string
		Reason                     *string
		Percent, Best, Euros, Paid *float64
		Hour, Weekday              *int
		Seconds                    *float64
	}
	found, err := postgres.Rows[row](ctx, b.DB, `
            SELECT position_id, position_close_reason, position_total_performance_percent, position_max_performance_percent,
                   position_profit_loss, position_open_price,
                   EXTRACT(HOUR FROM execution_time_open AT TIME ZONE $1)::int,
                   EXTRACT(ISODOW FROM execution_time_open AT TIME ZONE $1)::int,
                   EXTRACT(EPOCH FROM (execution_time_close - execution_time_open))::float8
            FROM turbo_data_position `+which.where()+`
            ORDER BY execution_time_close ASC, position_id ASC`, which.given...)
	if err != nil {
		return nil, err
	}
	all := make([]sold, len(found))
	for i, r := range found {
		all[i] = sold{ID: r.ID, Reason: r.Reason, Percent: finite(r.Percent), Best: finite(r.Best), Euros: finite(r.Euros), Paid: finite(r.Paid),
			Hour: r.Hour, Weekday: r.Weekday, Seconds: finite(r.Seconds)}
	}
	if err := b.withSignals(ctx, all); err != nil {
		return nil, err
	}
	return exitsOf(all), nil
}

func finite(x *float64) *float64 {
	if x == nil || math.IsNaN(*x) || math.IsInf(*x, 0) {
		return nil
	}
	return x
}

// withSignals adds to trades what is in tables of their own, each read only once a service has made it.
func (b *Book) withSignals(ctx context.Context, all []sold) error {
	if len(all) == 0 {
		return nil
	}
	ids := make([]string, len(all))
	for i := range all {
		ids[i] = all[i].ID
	}
	journal, err := postgres.IfMade(postgres.Rows[itsSignal](ctx, b.DB, `
            SELECT DISTINCT ON (position_id) position_id, confidence, signal_uuid,
                   EXTRACT(EPOCH FROM (decided_at - signal_timestamp))::float8
            FROM signal_journal WHERE position_id = ANY($1::text[])
            ORDER BY position_id, decided_at ASC NULLS LAST`, ids))
	if err != nil {
		return err
	}
	signals, uuids := map[string]*itsSignal{}, []string(nil)
	for i := range journal {
		signals[journal[i].Position] = &journal[i]
		if journal[i].ID != nil {
			uuids = append(uuids, *journal[i].ID)
		}
	}
	type raisedBy struct {
		Signal string
		Rule   *string
	}
	var raised []raisedBy
	if uuids = distinct(uuids); len(uuids) > 0 {
		if raised, err = postgres.IfMade(postgres.Rows[raisedBy](ctx, b.DB,
			"SELECT signal_uuid, rule_name FROM ta_signal WHERE signal_uuid = ANY($1::text[])", uuids)); err != nil {
			return err
		}
	}
	rules := map[string]string{}
	for _, one := range raised {
		delete(rules, one.Signal)
		if one.Rule != nil {
			rules[one.Signal] = *one.Rule
		}
	}
	type lowest struct {
		Position string
		Percent  *float64
	}
	worsts, err := postgres.IfMade(postgres.Rows[lowest](ctx, b.DB,
		"SELECT position_id, worst_percent FROM position_worst WHERE position_id = ANY($1::text[])", ids))
	if err != nil {
		return err
	}
	reached := map[string]*float64{}
	for _, one := range worsts {
		reached[one.Position] = one.Percent
	}
	for i := range all {
		all[i].worst = reached[all[i].ID]
		if signal := signals[all[i].ID]; signal != nil {
			all[i].signal = signal
			if signal.ID != nil {
				all[i].rule = rules[*signal.ID]
			}
		}
	}
	return nil
}

const (
	notJournaled = "Not journaled"
	notKnown     = "Not known"
	notRecorded  = "Not recorded"
	neverUnder   = "Never under its open"
	onSaxosQuote = "Saxo's quote"
	onTheIndex   = "The index, between Saxo's quotes"
	notOnAPrice  = "Not a price exit"
)

var (
	delays = []string{"Under 5 s", "5 to 15 s", "15 to 30 s", "30 s and more"}
	worsts = []string{"Under −10 %", "−10 to −5 %", "−5 to −2 %", "−2 to 0 %"}
	// byPrice are the exits that the position monitor decides on a price.
	byPrice = []string{"Stop-loss", "Take-profit", "Trailing stop", "Daily profit target"}
)

// among is the label of the first limit a value is under; the last one's when it is under none.
func among(labels []string, limits []float64, value float64) string {
	for i, limit := range limits {
		if value < limit {
			return labels[i]
		}
	}
	return labels[len(labels)-1]
}

func (s *sold) source() string {
	switch {
	case s.signal == nil:
		return notJournaled
	case s.rule != "":
		return "Rule: " + s.rule
	}
	return Received
}

func (s *sold) delay() string {
	if s.signal == nil || s.signal.Delay == nil {
		return notKnown
	}
	return among(delays, []float64{5, 15, 30}, *s.signal.Delay)
}

func (s *sold) lowest() string {
	switch {
	case s.worst == nil:
		return notRecorded
	case *s.worst >= 0:
		return neverUnder
	}
	return among(worsts, []float64{-10, -5, -2}, *s.worst)
}

// decidedOn is what a price exit was decided on: the index when its reason says so.
func (s *sold) decidedOn() string {
	if s.Reason == nil || !slices.Contains(byPrice, trades.ExitGroup(*s.Reason)) {
		return notOnAPrice
	}
	if strings.Contains(*s.Reason, "between quotes") {
		return onTheIndex
	}
	return onSaxosQuote
}

func exitsOf(all []sold) *pyjson.Object {
	closed := make([]trades.Closed, len(all))
	for i := range all {
		s := &all[i]
		closed[i] = trades.Closed{Result: known(s.Percent), Best: s.Best, Profit: known(s.Euros), Held: s.Seconds}
		if s.Reason != nil {
			closed[i].Reason = *s.Reason
		}
		if s.Hour != nil && s.Weekday != nil {
			closed[i].Opened = &trades.Hour{Weekday: *s.Weekday, Hour: *s.Hour}
		}
	}
	// Each group is read as the page's others are.
	grouped := func(order []string, of func(s *sold) string) []*pyjson.Object {
		return trades.Rows("group", trades.Among(closed, order, func(i int) (string, bool) { return of(&all[i]), true }))
	}
	exits := trades.ExitsOf(closed)
	return exits.Object().Set("by_weekday_hour", trades.HourRows(trades.ByHour(closed))).Set("breakdowns", pyjson.Obj(
		"by_confidence", grouped(trades.Confidences(), func(s *sold) string {
			if s.signal == nil {
				return trades.Confidence(nil)
			}
			return trades.Confidence(s.signal.Confidence)
		}),
		"by_source", trades.Rows("group", trades.By(closed, func(i int) (string, bool) { return all[i].source(), true })),
		"by_open_price", trades.Rows("group", trades.Among(closed, trades.Prices(), func(i int) (string, bool) { return trades.Price(all[i].Paid) })),
		"by_signal_delay", grouped(append(slices.Clone(delays), notKnown), (*sold).delay),
		"by_worst", grouped(append(slices.Clone(worsts), neverUnder, notRecorded), (*sold).lowest),
		"by_decided_on", grouped([]string{onSaxosQuote, onTheIndex, notOnAPrice}, (*sold).decidedOn),
	))
}
