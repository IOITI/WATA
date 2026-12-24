package monitor

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

const (
	flatEvery  = time.Second
	watchEvery = 5 * time.Second
	// silentFor is how many seconds the stream may bring nothing, with positions held in the hours of the market, before
	// Saxo is asked for them instead; and silentSaid from how many the operator hears of it.
	silentFor  = 15
	silentSaid = 60
	// valuesWithin is how long the prices shown by the admin have to be written.
	valuesWithin = 5 * time.Second
)

// positionsTold takes what the stream tells: every position the account holds, once one of them changed.
func (m *monitor) positionsTold(ctx context.Context, held []saxo.Position) {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := positions(held)
	listed := idsOf(at)
	for id := range m.listed {
		if !listed[id] { // sold, by WATA or by anyone else
			select {
			case m.left <- struct{}{}:
			default: // one is to be looked at already, and this one with it
			}
			break
		}
	}
	m.told, m.latest, m.listed, m.updatedAt = true, at, listed, now()
	for id, one := range m.watched {
		if !listed[id] {
			one.live = nil
		}
	}
	if len(at) == 0 {
		return
	}
	var done *looked
	err := fault.Try(func() (err error) { done, err = m.look(ctx, at); return err })
	switch {
	case ctx.Err() != nil:
	case err != nil:
		m.main.Error("Error in streaming position callback: " + fault.Told(err))
	case done.wrong > 0:
		m.main.Warn(fmt.Sprintf("Stream position check: closed=%d, errors=%d", len(done.tried), done.wrong))
	}
}

// every does something again and again, a pause before each time, until ctx ends.
func (m *monitor) every(ctx context.Context, long time.Duration, failed string, do func(ctx context.Context)) {
	for pause.For(ctx, long) == nil {
		m.turn(failed, func() { do(ctx) })
	}
}

// turn does something alone with what is known of the positions. A fault in it is logged, after the words of what failed: it
// costs this turn, and the next one comes.
func (m *monitor) turn(failed string, do func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fault.Guard(m.main, failed, do)
}

// flatten is what keepFlat does once the stream told what is held.
func (m *monitor) flatten(ctx context.Context) {
	if m.told || len(m.latest) > 0 {
		m.keepFlat(ctx)
	}
}

// watchStream has the positions judged on what Saxo's REST API says of them while the stream brings nothing: a connection
// that stays open and silent would leave them without their exits.
func (m *monitor) watchStream(ctx context.Context) {
	if err := m.askInstead(ctx); err != nil && ctx.Err() == nil {
		m.main.Error("Watching the position stream failed: " + err.Error())
	}
}

func (m *monitor) askInstead(ctx context.Context) error {
	now := now()
	silent, err := m.silentAt(ctx, now)
	if err != nil {
		return err
	}
	if silent < silentFor {
		if m.silenceSaid {
			if err := m.tell(ctx, "The position stream brings prices again: the REST checks stop."); err != nil {
				return err
			}
		}
		m.silentSince, m.silenceSaid = 0, false
		return nil
	}
	if m.silentSince == 0 {
		m.silentSince = now
		m.main.Warn(fmt.Sprintf("Position stream silent for %.0f s: checking the positions through REST.", silent))
	}
	if _, err := m.lookAtSaxo(ctx); err != nil {
		return err
	}
	if m.silenceSaid || silent < silentSaid {
		return nil
	}
	m.silenceSaid = true
	connected := "NOT connected"
	if m.stream.Connected() {
		connected = "connected"
	}
	return m.tell(ctx, fmt.Sprintf("The position stream (%s) has brought nothing for %d s while positions are open: "+
		"WATA checks their exits through Saxo's REST API every %d s.", connected, int(silent), int(watchEvery.Seconds())))
}

// silentAt is for how many seconds the stream has brought nothing while something is held in the hours of the market: since the
// last list it told or, for a position it never told of, since that was seen to be held.
func (m *monitor) silentAt(ctx context.Context, now float64) (float64, error) {
	if now-m.updatedAt < silentFor || !m.settings.hours.Open(time.Now()) {
		m.heldSince = 0
		return 0, nil
	}
	managed, _, err := m.readManaged(ctx)
	if err != nil {
		return 0, err
	}
	held := func(one postgres.OpenPosition) bool { return !m.sales.Ended(one.ID) }
	switch {
	case slices.ContainsFunc(managed, func(one postgres.OpenPosition) bool { return m.listed[one.ID] && held(one) }):
		return now - m.updatedAt, nil
	case !slices.ContainsFunc(managed, held):
		m.heldSince = 0
		return 0, nil
	case m.heldSince == 0:
		m.heldSince = now
	}
	return now - m.heldSince, nil
}

// publishValues copies the last price and the result of each position held for the admin's pages, beside the looks and
// never inside one: a slow database only makes them old.
func (m *monitor) publishValues(ctx context.Context, long time.Duration) {
	var published []postgres.LiveValue // nil before the first: what was left by the service of before goes with it
	for pause.For(ctx, long) == nil {
		values := m.liveValues()
		if published != nil && slices.Equal(values, published) {
			continue
		}
		writing, cancel := context.WithTimeout(ctx, valuesWithin)
		err := fault.Try(func() error { return m.rows.ReplaceLiveValues(writing, values) })
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.main.Warn(fmt.Sprintf("Could not publish the live position values: %s", broker.Repr(err)))
			continue
		}
		published = values
	}
}

func (m *monitor) liveValues() []postgres.LiveValue {
	m.mu.Lock()
	defer m.mu.Unlock()
	values := make([]postgres.LiveValue, 0, len(m.watched))
	for _, one := range m.watched {
		if one.live != nil {
			values = append(values, *one.live)
		}
	}
	slices.SortFunc(values, func(a, b postgres.LiveValue) int { return cmp.Compare(a.PositionID, b.PositionID) })
	return values
}

// figures are what the monitor sees, for its heartbeat: read by the admin's health and by a deploy.
func (m *monitor) figures() *pyjson.Object {
	m.mu.Lock()
	defer m.mu.Unlock()
	decided := make([]any, 0, len(m.intents))
	for _, one := range m.intents {
		var last any
		if one.attempts > 0 {
			last = one.lastError
		}
		decided = append(decided, pyjson.Obj("position_id", one.id, "reason", one.reason, "since", shown(one.since),
			"attempts", one.attempts, "last_error", last))
	}
	var heard any
	if last := m.stream.LastHeard(); !last.IsZero() {
		heard = shown(pytime.Timestamp(last))
	}
	return pyjson.Obj(
		"stream_connected", m.stream.Connected(), "last_message_at", heard, "last_update_at", shown(m.updatedAt),
		"positions_listed", len(m.latest), "rest_fallback_since", shown(m.silentSince), "close_intents", decided,
		"index_between_quotes", m.indexFigures(),
	)
}

// indexFigures say which index the positions are judged on between Saxo's quotes and when its last quote came, nil while
// they are not.
func (m *monitor) indexFigures() any {
	if !m.settings.between {
		return nil
	}
	_, at, _ := m.index.latest()
	var epic any
	if m.settings.epic != "" {
		epic = m.settings.epic
	}
	return pyjson.Obj("epic", epic, "quote_at", shown(at), "in_trading_hours", m.settings.hours.Open(time.Now()), "received", m.index.count())
}

// shown is a moment as the figures give it, nil for none.
func shown(moment float64) any {
	if moment == 0 {
		return nil
	}
	return pytime.ISO(pytime.FromTimestamp(moment, time.UTC))
}
