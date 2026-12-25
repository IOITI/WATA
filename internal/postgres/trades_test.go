package postgres_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

func TestTheTradesTablesBesidePython(t *testing.T) {
	setBeside(t, postgrestest.New, (*postgres.DB).CreateTables, func(b *beside) {
		b.readPositions()
		b.readDay()
		b.readDays()
		b.readRisk()
		b.readRequests()
		b.readBalances()
		b.shown()
	}, func(b *beside) {
		oneOf(b,
			b.recordPosition, b.recordPosition, b.recordPosition, b.recordPosition, b.recordPosition, b.recordPosition, b.recordPosition,
			b.closePosition, b.closePosition, b.closePosition, b.closePosition, b.closedTogether,
			b.keepStop, b.keepBest, b.keepBest, b.keepWorst, b.keepWorst, b.keepWorst, b.readPositions, b.readDay, b.readDays, b.keepToday,
			b.recordLoss, b.pause, b.pause, b.pause, b.halfPaused, b.resume, b.readRisk,
			b.recordOrder, b.recordExecution, b.recordExecution, b.recordRequest, b.recordRequest, b.triedAgain, b.triedAgain, b.readRequests,
			b.recordDecision, b.recordDecision, b.replaceLiveValues, b.recordBalance, b.readBalances, b.beat, b.shown, b.shown, b.grownOld, b.endedOtherwise,
		)()
	})
}

// grownOld makes what is written on both sides an old one's, so that a moment written again is seen to be.
func (b *beside) grownOld() {
	b.both("UPDATE position_worst SET updated_at = '2026-01-05T10:00:00Z'")
	b.both("UPDATE account_balance_history SET recorded_at = '2026-01-05T10:00:00Z'")
	b.both("UPDATE trade_risk_state SET value_time = '2026-01-05T10:00:00Z' WHERE key = 'entries_resumed_at'")
}

// endedOtherwise leaves some of the positions that have ended with another status than Closed, which no call does, and
// reads all that counts the closed ones.
func (b *beside) endedOtherwise() {
	b.both("UPDATE turbo_data_position SET position_status = 'Closing' WHERE position_status = 'Closed' AND position_id ~ '[37]$'")
	b.readDay()
	b.readDays()
	b.both("DELETE FROM trade_performance")
	b.keepToday()
	b.showsAll()
}

// laid makes the positions lie the same on both sides, in an order that no statement asks for. What a statement does not
// order comes as its table lies, and a server puts a row that is written again in a hole it finds, at its own time: a sum of
// profits would differ in its last bit, and the best that a day stood at by more.
func (b *beside) laid() {
	b.t.Helper()
	b.both("CREATE INDEX IF NOT EXISTS laid ON turbo_data_position (md5(position_id))")
	b.both("CLUSTER turbo_data_position USING laid")
}

const positions = "AsyncDbPositionManager."

func (b *beside) recordPosition() {
	p := postgres.Position{
		ID: b.id("position"), Direction: oneOf(b, "long", "short", ""), Amount: orNone(b, 9, b.IntN(300)),
		OpenPrice: orNone(b, 9, b.price()), OpenTotal: orNone(b, 9, b.price()*float64(b.IntN(300))),
		Status: oneOf(b, "Open", "Open", "", "Closing"), OrderID: oneOf(b, b.id("order"), ""),
		Related: oneOf(b, nil, []string{}, []string{"77", `é, "78"`}), Instrument: b.instrument(),
	}
	opened := b.written(b.recently())
	row := named(p.Instrument).Set("action", null(p.Direction)).Set("position_id", p.ID).Set("position_amount", p.Amount).Set(
		"position_open_price", p.OpenPrice).Set("position_total_open_price", p.OpenTotal).Set("position_kind", "main").Set(
		"execution_time_open", opened).Set("order_id", null(p.OrderID))
	if p.Status != "" {
		row.Set("position_status", p.Status)
	}
	if p.Related != nil {
		row.Set("related_order_id", p.Related)
	}
	python := b.asked(positions+"insert_turbo_open_position_data", row)
	var err error
	if p.OpenedAt, err = read(opened, "execution_time_open"); err == nil {
		err = b.db.RecordPosition(b.t.Context(), p)
	}
	b.same("a position's row", b.done(err), python)
}

func (b *beside) closePosition() { b.closePositionAt(b.id("position"), b.written(b.recently())) }

// closedTogether closes some of the positions there are at one moment of today, then reads all that has an order of theirs.
func (b *beside) closedTogether() {
	held := texts(b.t, b.rows[0], "SELECT position_id FROM turbo_data_position ORDER BY 1")
	if len(held) == 0 {
		return
	}
	at := new(pytime.ISO(pytime.DateOf(time.Now().UTC()).At(13, b.IntN(60), 0, time.UTC)))
	for range 4 {
		b.closePositionAt(oneOf(b, held...), at)
	}
	b.readDay()
	b.readDays()
	b.showsAll()
}

func (b *beside) closePositionAt(id string, closed *string) {
	c := postgres.Closure{
		Price: orNone(b, 12, b.price()), Total: orNone(b, 12, b.price()*31), Profit: orNone(b, 12, b.percent()*3),
		Percent: orNone(b, 8, b.percent()), Reason: oneOf(b, "Stop-loss hit at -8.47 %", "SaxoAPI", "", strings.Repeat("é", 128)),
	}
	if b.IntN(8) == 0 && len(texts(b.t, b.rows[0], "SELECT position_id FROM turbo_data_position WHERE position_id = $1", id)) > 0 {
		// Of a position without a row, the server refuses it or not by the plan it chose.
		c.Reason = strings.Repeat("é", 129)
	}
	python := b.asked(positions+"update_turbo_position_data", id, pyjson.Obj(
		"position_close_price", c.Price, "position_profit_loss", c.Profit, "position_total_close_price", c.Total, "position_status", "Closed",
		"position_total_performance_percent", c.Percent, "position_close_reason", null(c.Reason), "execution_time_close", closed))
	var err error
	if c.At, err = read(closed, "execution_time_close"); err == nil {
		err = b.db.RecordClosure(b.t.Context(), id, c)
	}
	b.same("a closure", b.done(err), python)
}

func (b *beside) keepStop() {
	id, order := b.id("position"), b.id("order")
	python := b.asked(positions+"update_turbo_position_data", id, pyjson.Obj("related_order_id", []string{order}))
	b.same("a protective stop", b.done(b.db.KeepStop(b.t.Context(), id, order)), python)
}

func (b *beside) keepBest() {
	id := b.id("position")
	before, err := b.db.BestOf(b.t.Context(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	percent := before + math.Abs(b.percent()) // the monitor writes none but a better one
	python := b.asked(positions+"update_turbo_position_data", id, pyjson.Obj("position_max_performance_percent", percent))
	b.same("the best result", b.done(b.db.KeepBest(b.t.Context(), id, percent)), python)
	b.same("an older one that comes late", b.done(b.db.KeepBest(b.t.Context(), id, percent-1)), python)
}

func (b *beside) keepWorst() {
	id, percent := b.id("position"), b.percent()
	python := b.asked(positions+"lower_min_performance", id, percent)
	b.same("the worst result", b.done(b.db.KeepWorst(b.t.Context(), id, percent)), python)
}

func (b *beside) readPositions() {
	b.laid()
	ctx := b.t.Context()
	open, err := b.db.OpenPositions(ctx)
	ids, both := []any{}, []any{}
	for _, one := range open {
		ids = append(ids, one.ID)
		both = append(both, pyjson.Obj("position_id", one.ID, "action", null(one.Direction)))
	}
	b.same("the open positions", b.gave(both, err), b.asked(positions+"get_open_positions_ids_actions"))
	b.same("the open positions' ids", b.gave(ids, err), b.asked(positions+"get_open_positions_ids"))
	id := b.id("position")
	best, err := b.db.BestOf(ctx, id)
	b.same("the best of a position", b.gave(best, err), b.asked(positions+"get_max_position_percent", id))
}

func (b *beside) readDay() {
	b.laid()
	ctx := b.t.Context()
	trades, err := b.db.TradesToday(ctx)
	b.same("the trades of the day", b.gave(trades, err), b.asked(positions+"get_today_trade_count"))
	percent, err := b.db.PercentToday(ctx)
	b.same("the day's result", b.gave(percent, err), b.asked(positions+"get_percent_of_the_day"))
	results, err := b.db.ResultsToday(ctx)
	b.same("the day's results", b.gave(results, err), b.asked(positions+"get_today_closed_results"))

	together, byDirection, err := b.db.FiguresToday(ctx)
	general, detail := []any{}, []any{}
	figures := func(o *pyjson.Object, f postgres.DayFigures) *pyjson.Object {
		return o.Set("position_count", f.Trades).Set("avg_percent", f.Average).Set("max_percent", f.Highest).Set("min_percent", f.Lowest).Set("sum_profit", f.Profit)
	}
	for _, f := range together {
		general = append(general, figures(pyjson.Obj("day_date", f.Day), f))
	}
	for _, f := range byDirection {
		detail = append(detail, figures(pyjson.Obj("day_date", f.Day, "action", null(f.Direction)), f))
	}
	b.same("the day's figures", b.gave(pyjson.Obj("general", general, "detail_stats", detail), err), b.asked(positions+"get_stats_of_the_day"))
}

func (b *beside) readDays() {
	b.laid()
	ctx := b.t.Context()
	days := 1 + b.IntN(9)
	last, err := b.db.LastDays(ctx, days)
	real, best, atBest := pyjson.Obj(), pyjson.Obj(), pyjson.Obj()
	for _, one := range last {
		day := one.Day.Format("2006/01/02")
		real.Set(day, one.Real)
		best.Set(day, one.Best)
		atBest.Set(day, one.AtBest)
	}
	b.same("the last days", b.gave(real, err), b.asked(positions+"get_percent_of_last_n_days", days))
	b.same("the last days, each sold at its best", b.gave(atBest, err), b.asked(positions+"get_theoretical_percent_of_last_n_days_on_max", days))
	// Python has the best of a day in the order in which its table gives the trades: it is right once they are laid as they closed.
	b.both("CREATE INDEX IF NOT EXISTS closed ON turbo_data_position (execution_time_close, position_id)")
	b.both("CLUSTER turbo_data_position USING closed")
	b.same("the last days at their best", b.gave(best, err), b.asked(positions+"get_best_percent_of_last_n_days", days))

	from, to := pytime.DateOf(b.recently()), pytime.DateOf(b.recently())
	closed, err := b.db.ClosedTrades(ctx, from, to)
	trades := []any{}
	for _, one := range closed {
		trades = append(trades, pyjson.Obj("action", null(one.Direction), "position_id", one.PositionID, "performance_percent", one.Percent,
			"max_performance_percent", one.Best, "profit_loss", one.Profit, "execution_time_close", one.ClosedAt))
	}
	b.same("the closed trades", b.gave(trades, err), b.asked(positions+"get_closed_trade_history", from, to))
	profits, err := b.db.DailyProfits(ctx, to)
	days2 := []any{}
	for _, one := range profits {
		days2 = append(days2, pyjson.Obj("day_date", one.Day, "sum_profit", one.Profit, "trade_count", one.Trades))
	}
	b.same("the days' profits", b.gave(days2, err), b.asked(positions+"get_daily_profit_history", to))
}

func (b *beside) keepToday() {
	if b.IntN(4) == 0 { // so that the day is written again, once more is closed
		b.both("DELETE FROM trade_performance")
	}
	b.laid()
	python := b.asked("AsyncDbTradePerformanceManager.create_last_day_trade_performance_data")
	b.same("the day kept", b.done(b.db.KeepToday(b.t.Context())), python)
}

const risk = "AsyncDbRiskStateManager."

func (b *beside) recordLoss() {
	at := b.recently()
	b.same("a loss", b.done(b.db.RecordLoss(b.t.Context(), at)), b.asked(risk+"record_loss_timestamp", at))
}

func (b *beside) pause() {
	ctx, at := b.t.Context(), b.recently()
	switch b.IntN(4) {
	case 0:
		b.same("a pause", b.done(b.db.PauseEntries(ctx, at)), b.asked(risk+"pause_entries", at))
	case 1:
		b.same("the account guard's pause", b.done(b.db.PauseByAccountGuard(ctx, at)), b.asked(risk+"pause_entries_by_guard", at))
	case 2:
		b.pauseByEdge(b.recently())
	default:
		b.pauseByEdge(afterAnyResume())
	}
	b.readRisk()
}

func afterAnyResume() time.Time { return time.Now().Add(time.Minute) }

func (b *beside) pauseByEdge(judged time.Time) {
	at := b.recently()
	paused, err := b.db.PauseByEdgeGuard(b.t.Context(), at, judged)
	b.same("the edge guard's pause", b.gave(paused, err), b.asked(risk+"pause_entries_by_edge_guard", at, judged))
}

// halfPaused leaves who paused without the pause, which no call does, and has the edge guard pause again: when it had paused
// before, the pause alone is written, and its name is there already.
func (b *beside) halfPaused() {
	if b.IntN(2) == 0 {
		b.resume()
		b.pauseByEdge(afterAnyResume())
	}
	b.both("DELETE FROM trade_risk_state WHERE key = 'entries_paused_since'")
	b.pauseByEdge(afterAnyResume())
	b.readRisk()
}

func (b *beside) resume() {
	b.same("a resume", b.done(b.db.ResumeEntries(b.t.Context())), b.asked(risk+"resume_entries"))
	b.readRisk()
}

func (b *beside) readRisk() {
	state, err := b.db.RiskState(b.t.Context())
	for call, at := range map[string]time.Time{
		"get_last_loss_timestamp": state.LastLoss, "get_entries_paused_since": state.PausedSince, "get_entries_paused_by_guard": state.PausedByAccountGuard,
		"get_entries_paused_by_edge_guard": state.PausedByEdgeGuard, "get_entries_resumed_at": state.ResumedAt,
	} {
		b.same(call, b.gave(at, err), b.asked(risk+call))
	}
}

func (b *beside) recordOrder() {
	o := postgres.Order{
		ID: b.id("order"), Direction: oneOf(b, "long", "short", ""), Side: oneOf(b, "Buy", "Sell"), Kind: oneOf(b, "main", "close"), Type: "Market",
		Amount: orNone(b, 9, b.IntN(300)), PositionID: oneOf(b, b.id("position"), ""), Instrument: b.instrument(),
		Price: orNone(b, 5, b.price()), Cost: orNone(b, 3, b.price()/10),
	}
	python := named(o.Instrument).Set("action", null(o.Direction)).Set("buy_sell", o.Side).Set("order_id", o.ID).Set("order_amount", o.Amount).Set(
		"order_type", o.Type).Set("order_kind", o.Kind).Set("related_order_id", []string{}).Set("position_id", null(o.PositionID)).Set("instrument_price", o.Price)
	if o.Cost != nil || b.IntN(2) == 0 {
		python.Set("order_cost", o.Cost)
	}
	var err error
	if at := b.recently(); b.IntN(2) == 0 { // a sale's: the moment itself
		o.SentAt = at
		python.Set("order_submit_time", at)
	} else {
		sent := b.written(at)
		python.Set("order_submit_time", sent)
		o.SentAt, err = read(sent, "order_submit_time")
	}
	theirs := b.asked("AsyncDbOrderManager.insert_turbo_order_data", python)
	if err == nil {
		err = b.db.RecordOrder(b.t.Context(), o)
	}
	b.same("an order", b.done(err), theirs)
}

// perhaps is a moment, or none.
func (b *beside) perhaps() time.Time {
	if b.IntN(3) == 0 {
		return time.Time{}
	}
	return b.recently()
}

// recordExecution writes what is known of an order twice, as its service does, and in either order: with its outcome or
// before it.
func (b *beside) recordExecution() {
	order := b.id("order")
	b.recordExecutionOf(order)
	b.recordExecutionOf(order)
}

func (b *beside) recordExecutionOf(order string) {
	e := postgres.OrderExecution{
		OrderID: order, Purpose: oneOf(b, "open", "close", "stop", ""), PositionID: oneOf(b, b.id("position"), ""),
		SentAt: b.perhaps(), AcceptedAt: b.perhaps(), ConfirmedAt: b.perhaps(), GaveUpAt: b.perhaps(), Lookups: b.IntN(9),
		Outcome: oneOf(b, "", "", "confirmed", "gave_up", "error"), CancelAccepted: orNone(b, 2, b.IntN(2) == 0),
		Detail: oneOf(b, "", "Not among Saxo's closed positions", "é"), RecordedBy: oneOf(b, "trader", "position_monitor", ""),
	}
	python := b.asked("AsyncDbOrderExecutionManager.record", pyjson.Obj(
		"order_id", e.OrderID, "purpose", null(e.Purpose), "position_id", null(e.PositionID), "sent_at", e.SentAt, "accepted_at", e.AcceptedAt,
		"confirmed_at", e.ConfirmedAt, "gave_up_at", e.GaveUpAt, "lookups", e.Lookups, "outcome", null(e.Outcome), "cancel_accepted", e.CancelAccepted,
		"detail", null(e.Detail), "recorded_by", null(e.RecordedBy)))
	b.same("what became of an order", b.done(b.db.RecordExecution(b.t.Context(), e)), python)
}

func (b *beside) recordRequest() { b.recordThisRequest(b.request()) }

// triedAgain makes a sale's requests, or a purchase's, one after the other, and asks what became of it: the last one made is
// not the last one written.
func (b *beside) triedAgain() {
	position, order, purpose := b.id("position"), b.id("order"), oneOf(b, "open", "close")
	for range 3 {
		r := b.request()
		r.PositionID, r.OrderID, r.Purpose, r.Outcome = position, order, purpose, oneOf(b, "accepted", "accepted", "refused")
		b.recordThisRequest(r)
	}
	b.whyAndWhat([]string{position}, []string{order})
}

// request is one with its answer, the only ones that Python writes: Go writes a purchase as it leaves too
// (TestAPurchaseIsKnownWithoutItsAnswer).
func (b *beside) request() postgres.OrderRequest {
	r := postgres.OrderRequest{
		ID: oneOf(b, b.id("request"), b.id("request")+b.id("")), RequestedAt: b.perhaps(), AnsweredAt: b.recently(), RecordedBy: oneOf(b, "trader", ""), Operation: oneOf(b, "place", "cancel"),
		Purpose: oneOf(b, "open", "close", "close", "stop", ""), PositionID: oneOf(b, "position 1", "position 2", b.id("position"), ""), SignalUUID: oneOf(b, b.id("signal"), ""),
		Direction: oneOf(b, "long", "short", ""), Reason: oneOf(b, "", "Take-profit hit", "Explicit Close (All)", "é"), Instrument: b.instrument(),
		AssetType: oneOf(b, "MiniFuture", ""), Side: oneOf(b, "Buy", "Sell", ""), Amount: orNone(b, 5, float64(b.IntN(300))), OrderType: oneOf(b, "Market", ""),
		PriceSeen: orNone(b, 5, b.price()), Outcome: oneOf(b, "accepted", "accepted", "refused", "no_answer", "error"), OrderID: oneOf(b, b.id("order"), ""),
		HTTPStatus: orNone(b, 2, 400), ErrorCode: orNone(b, 2, oneOf(b, "InsufficientFunds", "")), ErrorMessage: oneOf(b, "Not owned", ""),
		Body: orNone(b, 3, `{"Uic": 1}`), Answer: orNone(b, 3, oneOf(b, "", `{"OrderId": "5"}`)),
	}
	if b.IntN(40) == 0 {
		r.Reason = "a \x00 PostgreSQL takes in no text"
	}
	return r
}

func (b *beside) recordThisRequest(r postgres.OrderRequest) {
	python := b.asked("AsyncDbOrderRequestManager.record", named(r.Instrument).Set("request_id", r.ID).Set("requested_at", r.RequestedAt).Set(
		"answered_at", r.AnsweredAt).Set("recorded_by", null(r.RecordedBy)).Set("operation", null(r.Operation)).Set("purpose", null(r.Purpose)).Set(
		"position_id", null(r.PositionID)).Set("signal_uuid", null(r.SignalUUID)).Set("action", null(r.Direction)).Set("reason", null(r.Reason)).Set(
		"asset_type", null(r.AssetType)).Set("buy_sell", null(r.Side)).Set("amount", r.Amount).Set("order_type", null(r.OrderType)).Set(
		"price_seen", r.PriceSeen).Set("outcome", null(r.Outcome)).Set("order_id", null(r.OrderID)).Set("http_status", r.HTTPStatus).Set(
		"error_code", r.ErrorCode).Set("error_message", null(r.ErrorMessage)).Set("request_body", r.Body).Set("response_body", r.Answer))
	b.same("a request to Saxo", b.done(b.db.RecordRequest(b.t.Context(), r)), python)
}

// ids are several of them, or all there are.
func (b *beside) ids(kind string) []string {
	if b.IntN(2) == 0 {
		ids := make([]string, pool(kind))
		for i := range ids {
			ids[i] = fmt.Sprintf("%s %d", kind, i)
		}
		return ids
	}
	ids := make([]string, b.IntN(12))
	for i := range ids {
		ids[i] = b.id(kind)
	}
	return ids
}

func (b *beside) readRequests() { b.whyAndWhat(b.ids("position"), b.ids("order")) }

// whyAndWhat reads why positions were sold, and what orders bought.
func (b *beside) whyAndWhat(sold, bought []string) {
	ctx := b.t.Context()
	reasons, err := b.db.SaleReasons(ctx, sold)
	sameKeys(b, "why positions were sold", reasons, err, b.asked("AsyncDbOrderRequestManager.sale_reasons", sold), func(_, reason string) any { return reason })
	purchases, err := b.db.Purchases(ctx, bought)
	sameKeys(b, "what orders bought", purchases, err, b.asked("AsyncDbOrderRequestManager.purchases", bought), func(order string, p postgres.Purchase) any {
		return pyjson.Obj("order_id", order, "action", null(p.Direction), "signal_uuid", null(p.SignalUUID), "requested_at", p.RequestedAt)
	})
}

func (b *beside) recordDecision() {
	d := postgres.Decision{
		SignalUUID: b.id("signal"), Action: oneOf(b, "long", "short", "close-position", ""), Index: oneOf(b, "us100", ""), Confidence: orNone(b, 3, b.Float64()),
		DecidedAt: b.perhaps(), Outcome: oneOf(b, "executed", "refused", "ignored"), Reason: oneOf(b, "", "Breaking trading rule: é"),
		PositionID: oneOf(b, b.id("position"), ""), OrderID: oneOf(b, b.id("order"), ""),
	}
	signalAt, receivedAt, alertAt := b.written(b.recently()), b.written(b.recently()), b.written(b.recently())
	python := b.asked("AsyncDbSignalJournalManager.record_decision", pyjson.Obj(
		"signal_uuid", d.SignalUUID, "action", null(d.Action), "indice", null(d.Index), "confidence", d.Confidence, "signal_timestamp", signalAt,
		"received_timestamp", receivedAt, "alert_timestamp", alertAt, "decided_at", d.DecidedAt, "outcome", d.Outcome, "reason", null(d.Reason),
		"position_id", null(d.PositionID), "order_id", null(d.OrderID)))
	var err, unread error
	if d.SignalAt, err = read(signalAt, "signal_timestamp"); err == nil {
		d.ReceivedAt, err = read(receivedAt, "received_timestamp")
	}
	if err == nil {
		// As the trader gives it: the row is written, and what is wrong with the alert's moment is said after.
		d.AlertAt, unread = read(alertAt, "alert_timestamp")
		err = b.db.RecordDecision(b.t.Context(), d)
	}
	if err == nil {
		err = unread
	}
	if err != nil && python.refused != "" && strings.HasPrefix(python.refused, "Unsupported datetime value for ") {
		return // of two that cannot be read, the Python names the one its set gives first
	}
	b.same("what became of a signal", b.done(err), python)
}

func (b *beside) replaceLiveValues() {
	values, python := []postgres.LiveValue{}, pyjson.Obj()
	for _, id := range b.ids("position") {
		if python.Has(id) {
			continue
		}
		v := postgres.LiveValue{PositionID: id, Bid: b.price(), Percent: b.percent(), SeenAt: b.recently()}
		values = append(values, v)
		python.Set(id, []any{v.Bid, v.Percent, v.SeenAt})
	}
	b.same("the live values", b.done(b.db.ReplaceLiveValues(b.t.Context(), values)), b.asked("AsyncDbLiveValueManager.replace_live_values", python))
}

const balances = "AsyncDbBalanceHistoryManager."

func (b *beside) recordBalance() {
	day, value := pytime.DateOf(b.recently()), pynum.Round(1000+b.NormFloat64()*200, 2)
	b.db.RecordBalance(b.t.Context(), day, value)
	b.same("a balance", b.done(nil), b.asked(balances+"record_balance_safely", day, value))
}

func (b *beside) readBalances() {
	since := b.perhaps()
	if b.IntN(3) == 0 {
		since = time.Now().Add(-time.Hour) // those of this run
	}
	highest, err := b.db.HighestBalance(b.t.Context(), since)
	b.same("the highest balance", b.gave(highest, err), b.asked(balances+"highest_since", since))
}
