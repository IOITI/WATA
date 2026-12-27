package monitor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// askedWithin is how many seconds after it was asked a position is still sold: the queue outlives this service, and what
// waited there while it was down must not sell anything once it is back.
const askedWithin = 60

// operation does what a message of the queue asks: the report of the day, a position to sell. Whatever comes of it the
// message is done with, as one given again would ask for it again.
func (m *monitor) operation(ctx context.Context, body []byte) {
	text, err := pytext.DecodeStrict(body)
	var value any
	if err == nil {
		value, err = pyjson.UnmarshalString(text)
	}
	if err != nil {
		m.main.Error("Cannot decode message: " + err.Error())
		return
	}
	asked, is := value.(*pyjson.Object)
	if !is {
		m.main.Error("Cannot decode message: it is no object")
		return
	}
	action := pytext.Str(asked.Get("action"))
	err = fault.Try(func() error {
		switch asked.Get("action") {
		case "daily_stats":
			if when := pytext.Str(asked.Get("mqsend_timestamp")); m.settings.dayGone(when) {
				m.main.Warn("Ignoring a report asked on a day that is over: " + when)
				return nil
			}
			return m.report(ctx)
		case "close_position":
			return m.closeAsked(ctx, asked)
		case "check_positions_on_saxo_api":
			return m.lookAsked(ctx)
		}
		m.main.Warn("Unknown ops action: " + action)
		return nil
	})
	if err == nil || ctx.Err() != nil {
		return
	}
	m.main.Error(fmt.Sprintf("Error processing ops action %s: %s", action, fault.Told(err)))
	if err := m.say(ctx, fmt.Sprintf("Position Monitor ERROR (%s): %s", action, broker.Words(err))); err != nil {
		m.main.Error("The operator could not be told: " + err.Error())
	}
}

// closeAsked sells a position that the admin asks to be sold, or that the trader could not sell itself: it is then tried
// until Saxo no longer lists it.
func (m *monitor) closeAsked(ctx context.Context, asked *pyjson.Object) error {
	if !pyjson.Truthy(asked.Get("position_id")) {
		m.main.Error("Close request without a position_id: " + pytext.Str(asked))
		return nil
	}
	id, when := pytext.Str(asked.Get("position_id")), pytext.Str(asked.Get("requested_at"))
	if !freshlyAsked(when) {
		if m.wasLeft(id) { // the monitor before this one leaves a sale both ways: in the table, and here
			m.main.Info(fmt.Sprintf("The close of %s left at %s was taken up already.", id, when))
			return nil
		}
		m.main.Warn(fmt.Sprintf("Ignoring a close request for %s that is not fresh: %s", id, when))
		if m.isOver(ctx, id) { // asked as this server led before, some days ago: the position is long gone
			return nil
		}
		return m.say(ctx, fmt.Sprintf("Close of position %s requested from the admin was IGNORED: the request was not fresh (sent %s).", id, when))
	}
	reason, by := askedFor(id), "the admin"
	if pyjson.Truthy(asked.Get("reason")) {
		reason, by = pytext.Str(asked.Get("reason")), "the trader"
	}
	done, err := m.closeNow(ctx, id, reason)
	if err != nil {
		return err
	}
	m.main.Info(fmt.Sprintf("Close of position %s requested by %s: %s", id, by, done.said(id)))
	if done == (closing{}) {
		return m.say(ctx, fmt.Sprintf("Close of position %s requested by %s: nothing done, it is not open.", id, by))
	}
	return nil
}

// askedFor is the reason of a sale that the admin asks.
func askedFor(id string) string { return fmt.Sprintf("Explicit Close (position %s)", id) }

func (m *monitor) closeNow(ctx context.Context, id, reason string) (closing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requestClose(ctx, id, reason)
}

func (m *monitor) wasLeft(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	one := m.intents.of(id)
	return one != nil && one.left
}

// isOver says that WATA has no open position of that number. While its rows cannot be read, nobody knows.
func (m *monitor) isOver(ctx context.Context, id string) bool {
	open, err := m.rows.OpenPositions(ctx)
	return err == nil && !slices.ContainsFunc(open, func(one postgres.OpenPosition) bool { return one.ID == id })
}

func freshlyAsked(when string) bool {
	at, said := momentOf(when)
	age := pytime.Now().Sub(at).Seconds()
	return said && 0 <= age && age <= askedWithin
}

// dayGone says whether something was asked on a day before this one: a report made now would be of another day.
func (s *settings) dayGone(when string) bool {
	at, said := momentOf(when)
	return said && pytime.DateOf(at.In(s.trading)).Before(pytime.DateOf(pytime.Now().In(s.trading)))
}

// momentOf is when a message says that it was sent, if it does.
func momentOf(when string) (at time.Time, said bool) {
	at, aware, err := pytime.Parse(strings.ReplaceAll(when, "Z", "+00:00"))
	return at, err == nil && aware
}

// lookAsked judges the positions on what Saxo's REST API says of them. Nothing asks for it any more.
func (m *monitor) lookAsked(ctx context.Context) error {
	m.main.Info("Legacy check_positions_on_saxo_api received — running REST fallback.")
	done, err := m.lookNow(ctx)
	if err != nil {
		return err
	}
	m.main.Info("REST fallback completed: " + done.said())
	return nil
}

func (m *monitor) lookNow(ctx context.Context) (*looked, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lookAtSaxo(ctx)
}

// said is what the line of such a look says it did.
func (l *looked) said() string {
	tried, best := make([]any, len(l.tried)), make([]string, len(l.best))
	for i, one := range l.tried {
		done := pyjson.Obj("id", one.id, "status", one.status)
		if one.failed {
			done.Set("error", true)
		}
		tried[i] = done
	}
	for i, one := range l.best {
		best[i] = fmt.Sprintf("(%s, %s)", pytext.Repr(one.id), pytext.ReprOf(pyjson.Obj("position_max_performance_percent", one.percent)))
	}
	return fmt.Sprintf("{'closed_positions_processed': %s, 'db_updates': [%s], 'errors': %d}", pytext.ReprOf(tried), strings.Join(best, ", "), l.wrong)
}
