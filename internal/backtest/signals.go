package backtest

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// everywhere is the index the scheduler's own close names: none.
const everywhere = "n/a"

// Received are the signals WATA received in a stretch of time, from its journal, as the trader got them: each with what
// the live trader did of it. The scheduler's closes are left out, since a run closes each day at its own hour, and so are
// the entries for another index.
func Received(journal []any, indice string, delay float64, start, end int64) []simulated.Event {
	rows := objects(journal)
	slices.SortStableFunc(rows, func(a, b *pyjson.Object) int { return cmp.Compare(when(a), when(b)) })
	var events []simulated.Event
	for _, row := range rows {
		action, _ := row.Get("action").(string)
		enters := simulated.Enters(action)
		if !enters && !simulated.Closes(action) {
			continue
		}
		of, named := row.Get("indice").(string)
		if !named || of == "" || of == everywhere {
			if action == simulated.ClosePosition {
				continue
			}
			of = everywhere
		}
		if enters && of != indice {
			continue
		}
		received, known := first(row, "received_timestamp", "signal_timestamp", "decided_at")
		if !known || received < float64(start) || received >= float64(end) {
			continue
		}
		if of == everywhere {
			of = indice
		}
		events = append(events, simulated.Event{
			ID: len(events) + 1, Source: simulated.FromJournal, Action: action, ArrivedAt: received + delay, AlertAt: received,
			Indice: of, Confidence: number(row.Get("confidence")),
			Detail: pyjson.Obj(
				"signal_uuid", row.Get("signal_uuid"), "signal_time", utc(moment(row.Get("signal_timestamp"))),
				"received_at", recorded.UTC(received), "live_outcome", row.Get("outcome"), "live_reason", row.Get("reason"),
			),
		})
	}
	return events
}

// when is what the journal's rows are read in order of.
func when(row *pyjson.Object) float64 {
	for _, name := range []string{"received_timestamp", "decided_at"} {
		if at, known := moment(row.Get(name)); known && at != 0 {
			return at
		}
	}
	return 0
}

// first is the first of a row's moments that is there. The one of 1970 itself is passed over, as Python passes it.
func first(row *pyjson.Object, names ...string) (at float64, known bool) {
	for _, name := range names {
		if at, known = moment(row.Get(name)); known && at != 0 {
			break
		}
	}
	return at, known
}

// Raised are the signals a rule raised live in a stretch of time, as the trader would have got them, from the moment the
// engine raised each: what a rule would have made of its own days, its script not run again.
func Raised(signals []any, indice string, delay float64, start, end int64) []simulated.Event {
	rows := objects(signals)
	raisedAt := func(row *pyjson.Object) float64 {
		at, _ := moment(row.Get("raised_at"))
		return at
	}
	id := func(row *pyjson.Object) float64 {
		id, _ := pyjson.Real(row.Get("id"))
		return id
	}
	slices.SortStableFunc(rows, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(raisedAt(a), raisedAt(b)), cmp.Compare(id(a), id(b)))
	})
	var events []simulated.Event
	for _, row := range rows {
		action, _ := row.Get("action").(string)
		raised, known := moment(row.Get("raised_at"))
		if !simulated.Enters(action) && !simulated.Closes(action) || !known || raised < float64(start) || raised >= float64(end) {
			continue
		}
		closed, barKnown := moment(row.Get("bar_closed_at"))
		alert := closed
		if !barKnown {
			alert = raised
		}
		events = append(events, simulated.Event{
			ID: len(events) + 1, Source: simulated.FromPine, Action: action, ArrivedAt: raised + delay, AlertAt: alert,
			Indice: indice, Confidence: number(row.Get("confidence")),
			Detail: pyjson.Obj(
				"bar_time", utc(moment(row.Get("bar_time"))), "bar_closed_at", utc(closed, barKnown), "raised_at", recorded.UTC(raised),
				"alert", pyjson.Obj("type", "raised", "title", row.Get("alert_title"), "message", row.Get("alert_message")),
				"live_mode", row.Get("mode"),
			),
		})
	}
	return events
}

// closes are the scheduler's closes of each day, a moment after their minute begins on the clocks of the trading hours:
// earlier on a day the US market closes early.
func closes(days []pytime.Date, s *settings.Settings, firstID int) ([]simulated.Event, error) {
	zone, err := pytime.Zone(s.MarketZone())
	if err != nil {
		return nil, err
	}
	sale, err := market.ParseClock(s.CloseAt)
	if err != nil {
		return nil, err
	}
	events := make([]simulated.Event, len(days))
	for i, day := range days {
		at := market.Days().SaleMoment(day, sale, zone, int(s.EndHour.Float())) + 0.5
		events[i] = simulated.Event{
			ID: firstID + i, Source: simulated.FromSchedule, Action: simulated.ClosePosition, ArrivedAt: at, AlertAt: at, Indice: everywhere,
		}
	}
	return events, nil
}

// byDay shares signals between the days they reach the trader on.
func byDay(events []simulated.Event, zone *time.Location) map[pytime.Date][]simulated.Event {
	days := map[pytime.Date][]simulated.Event{}
	for _, event := range events {
		day := dayOf(event.ArrivedAt, zone)
		days[day] = append(days[day], event)
	}
	return days
}

func dayOf(moment float64, zone *time.Location) pytime.Date {
	return pytime.DateOf(pytime.FromTimestamp(moment, zone))
}

// moment reads a time of a row: a number of seconds, or a date and hour written in any way, UTC's when it names no zone.
func moment(value any) (at float64, known bool) {
	if seconds, is := pyjson.Real(value); is {
		return seconds, true
	}
	if whole, is := value.(*big.Int); is {
		at, _ := new(big.Float).SetInt(whole).Float64()
		return at, true
	}
	if value == nil {
		return 0, false
	}
	parsed, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(parsed), true
}

func utc(moment float64, known bool) any {
	if !known {
		return nil
	}
	return recorded.UTC(moment)
}

func number(value any) *float64 {
	if x, is := pyjson.Number(value); is {
		return &x
	}
	return nil
}

func objects(rows []any) []*pyjson.Object {
	read := make([]*pyjson.Object, 0, len(rows))
	for _, row := range rows {
		if one, is := row.(*pyjson.Object); is {
			read = append(read, one)
		}
	}
	return read
}
