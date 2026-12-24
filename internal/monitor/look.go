package monitor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

// indexFresh is how many seconds a quote of the index is worth something for.
const indexFresh = 2

// looked is what a look at the positions did.
type looked struct {
	tried []outcome // the sales it tried
	best  []result  // the best results it wrote down
	wrong int       // what failed: a sale, a row
}

// look judges each position held on the quote Saxo gave with it, sells what is to be sold, then writes down the best and
// the worst results reached. A sale never waits for these, nor for its own bookkeeping.
func (m *monitor) look(ctx context.Context, at positions) (*looked, error) {
	now := now()
	at = at.but(m.sales.Ended)
	m.endSold(ctx, at)
	managed, today, err := m.readManaged(ctx)
	if err != nil {
		return nil, err
	}
	m.forgetOthers(managed)
	if len(managed) == 0 {
		m.log.Info("No open positions to check.")
		return &looked{}, nil
	}
	for _, one := range managed {
		if p := at.of(one.ID); p != nil && !m.sales.UnderWay(one.ID) {
			m.judge(ctx, one, p, today, now)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	done := &looked{}
	done.tried, done.wrong = m.sellDue(ctx, at, now)
	best, failed := m.save(ctx)
	done.best = best
	done.wrong += failed
	return done, ctx.Err()
}

// lookAtSaxo is a look at the positions as Saxo's REST API gives them, while its stream says nothing. What it holds then
// stands for the stream's list, which is of before.
func (m *monitor) lookAtSaxo(ctx context.Context) (*looked, error) {
	m.log.Info("--- Checking performance of open positions ---")
	var managed []postgres.OpenPosition
	var at []saxo.Position
	var err error
	m.aside(func() { managed, err = m.rows.OpenPositions(ctx) })
	if err != nil {
		return nil, err
	}
	if len(managed) == 0 {
		m.log.Info("No open positions to check.")
		return &looked{}, nil
	}
	m.aside(func() { at, err = m.broker.Positions(ctx) })
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		m.log.Error("Failed to get API positions: " + err.Error())
		return &looked{wrong: 1}, nil //nolint:nilerr // said, and counted in what is told of the look
	}
	if m.silentSince != 0 {
		m.latest = positions(at).but(func(id string) bool { return positions(at).of(id).Sold() })
	}
	return m.look(ctx, at)
}

// judge decides whether a position is to be sold, from the quote that came with it. today is the result of the day, now
// the moment of the look.
func (m *monitor) judge(ctx context.Context, one postgres.OpenPosition, p *saxo.Position, today *float64, now float64) {
	w := m.watching(one.ID)
	opened, bid := p.OpenPrice.Float(), p.Bid.Float()
	if opened == 0 || bid == 0 {
		m.sayUnpriced(ctx, one.ID, w, now)
		return
	}
	w.unpriced, w.unpricedSaid = 0, false
	reached := rules.Result(opened, bid)
	m.log.Info(fmt.Sprintf("Pos %s: Open=%.4f, Bid=%.4f, Perf=%.2f%%", one.ID, opened, bid, reached))
	w.live = &postgres.LiveValue{PositionID: one.ID, Bid: bid, Percent: reached, SeenAt: pytime.Now()}
	m.writeDown(p, reached)

	if !m.newerThanItsPurchase(one.ID, w, p, now) {
		// Not judged on it, its best not raised. What comes with time still sells.
		if decided := m.intents.of(one.ID); decided != nil {
			decided.quoted(bid, now)
		} else if why := m.settings.flat(now); why != "" {
			m.intents.want(intent{id: one.ID, direction: one.Direction, reason: ofPerformance(why), urgent: true}, now)
		}
		return
	}

	best := m.bestOf(ctx, one.ID)
	if ctx.Err() != nil {
		return // cut by the stop: a loss noted now would be one of a sale that never leaves
	}
	w = m.watching(one.ID)
	if best != nil && reached > *best {
		w.best = &reached
		m.best.put(one.ID, reached)
	}
	if reached < w.worst {
		w.worst = reached
		m.worst.put(one.ID, reached)
	}
	m.anchor(w, one, p, now)

	if decided := m.intents.of(one.ID); decided != nil {
		decided.quoted(bid, now) // it is to be sold already, for its own reason
		return
	}
	why := ""
	if exit, is := m.settings.exits.Decide(reached, best, today); is {
		why = exit.Reason
		m.noteLoss(ctx, exit)
	} else {
		why = m.settings.flat(now)
	}
	if why != "" {
		m.intents.want(intent{id: one.ID, direction: one.Direction, reason: ofPerformance(why), urgent: true}, now)
	}
}

// ofPerformance is the reason of a sale the monitor decides, as the rows keep it.
func ofPerformance(why string) string { return "Performance (" + why + ")" }

// noteLoss notes that a position is sold at a loss once its stop-loss is hit: beside the sale, which must not wait for it.
func (m *monitor) noteLoss(ctx context.Context, exit rules.Exit) {
	if exit.Kind == rules.StopLoss {
		ctx = context.WithoutCancel(ctx)
		m.sales.Beside("Could not record the loss", func() { m.sales.Lost(ctx) })
	}
}

// newerThanItsPurchase says whether a position may be judged on its quote.
func (m *monitor) newerThanItsPurchase(id string, w *watched, p *saxo.Position, now float64) bool {
	waited := w.fresh.Waiting()
	if m.settings.waits && !w.fresh.Judged(p.Bid.Float(), boughtAt(p), now) {
		if !waited {
			w.waiting = now
			m.log.Info(fmt.Sprintf("Pos %s: bid %.4f may be older than the purchase at %.4f: its exits wait for Saxo's next quote.",
				id, p.Bid.Float(), p.OpenPrice.Float()))
		}
		return false
	}
	if waited {
		m.log.Info(fmt.Sprintf("Pos %s: Saxo's first quote after the purchase, %.0f s after the position was seen: bid %.4f.",
			id, now-w.waiting, p.Bid.Float()))
	}
	return true
}

// boughtAt is when a position was opened, 0 when Saxo does not say it.
func boughtAt(p *saxo.Position) float64 {
	at, _, err := pytime.Parse(p.OpenedAt)
	if err != nil {
		return 0
	}
	return pytime.Timestamp(at)
}

// sayUnpriced has the operator told of a position that stays without a price: nothing can be decided for it.
func (m *monitor) sayUnpriced(ctx context.Context, id string, w *watched, now float64) {
	if w.unpriced == 0 {
		w.unpriced = now
	}
	if now-w.unpriced < unpricedFor || w.unpricedSaid {
		return
	}
	w.unpricedSaid = true
	m.tellBeside(ctx, fmt.Sprintf("No price for position %s since %s: no exit can be decided until Saxo quotes it again.",
		id, m.settings.clock(w.unpriced, time.TimeOnly)))
}

// writeDown keeps each result seen in the day's file.
func (m *monitor) writeDown(p *saxo.Position, reached float64) {
	now := time.Now().In(m.settings.trading)
	line := pyjson.MustMarshal(pyjson.Obj(
		"position_id", p.ID, "performance", reached,
		"open_price", p.Raw.In("PositionBase").Get("OpenPrice"), "bid", p.Raw.In("PositionView").Get("Bid"),
		"time", now.Format(time.DateTime), "current_hour", now.Hour(), "current_minute", now.Minute(),
	), pyjson.Style{})
	err := os.MkdirAll(m.results, 0o777)
	if err == nil {
		err = appended(filepath.Join(m.results, "performance_"+now.Format(time.DateOnly)+".jsonl"), append(line, '\n'))
	}
	if err != nil {
		m.log.Error("Failed to write perf log: " + pytext.OSError(err))
	}
}

func appended(path string, line []byte) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	_, err = file.Write(line)
	if closed := file.Close(); err == nil {
		err = closed
	}
	return err
}

// anchor keeps Saxo's new quote of a position it may be judged on, with the index at that moment: where its estimates
// between two quotes start from.
func (m *monitor) anchor(w *watched, one postgres.OpenPosition, p *saxo.Position, now float64) {
	direction := turbo.Direction(one.Direction)
	if !m.settings.between || !direction.Known() {
		return
	}
	came := quote{p.Bid.Float(), p.Ask.Float(), p.Ask.Known}
	if w.quote == came {
		return
	}
	w.quote = came
	price, at, known := m.index.latest()
	w.between.Quoted(turbo.Quote{Bid: came.bid, At: now, Index: price, IndexKnown: known && now-at <= indexFresh}, direction)
}

// judgeBetween judges each position again on its bid estimated from the index, between two quotes of Saxo's. Nothing is
// waited for: the positions held, their best and the day's result are those known already. The best and the worst stay
// Saxo's.
func (m *monitor) judgeBetween(ctx context.Context, at positions, now float64) {
	if !m.settings.between || m.index == nil {
		return
	}
	price, seen, known := m.index.latest()
	if !known {
		return
	}
	for _, one := range m.managed {
		p := at.of(one.ID)
		if p == nil || p.OpenPrice.Float() == 0 || m.sales.UnderWay(one.ID) || m.intents.of(one.ID) != nil {
			continue
		}
		w := m.watching(one.ID)
		if w.fresh.Waiting() {
			continue
		}
		if w.level == nil {
			level := levelOf(p)
			w.level = &level
		}
		estimate, why := w.between.Estimate(price, seen, now, *w.level)
		if why != "" {
			continue
		}
		exit, is := m.settings.exits.Decide(rules.Result(p.OpenPrice.Float(), estimate.Bid), w.best, m.today)
		if !is {
			continue
		}
		m.noteLoss(ctx, exit)
		said := estimate.Reason(exit.Reason, m.settings.epic, now)
		m.log.Info(fmt.Sprintf("Pos %s: %s (index %.2f)", one.ID, said, price))
		m.intents.want(intent{id: one.ID, direction: one.Direction, reason: ofPerformance(said), urgent: true}, now)
	}
}

// levelOf is where the turbo of a position is knocked out, as its name says it, 0 when it does not.
func levelOf(p *saxo.Position) float64 {
	name, is := message.ReadTurboName(p.Raw.In("DisplayAndFormat").Text("Description"))
	if !is {
		return 0
	}
	level, _ := strconv.ParseFloat(name.Level, 64) // digits, and a point at most
	return level
}
