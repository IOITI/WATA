package postgres_test

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

func TestAPositionIsKeptFromItsPurchaseToItsSale(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx := t.Context()
	bought := time.Date(2026, 11, 18, 14, 10, 0, 250_000_000, time.UTC)
	first := postgres.Position{
		ID: "5001", Direction: "long", Amount: new(40), OpenPrice: new(5.05), OpenTotal: new(202.0), OpenedAt: bought, OrderID: "9001", Related: []string{"77", `é, "78"`},
		Instrument: postgres.Instrument{Name: new(`“Turbo” 'x'`), Symbol: new("AB12C:xmil"), Currency: new("EUR"), UIC: new(41)},
	}
	again := first
	again.Amount, again.Status = new(1), "Closed"
	done(t, db.RecordPosition(ctx, first), db.RecordPosition(ctx, again), db.RecordPosition(ctx, postgres.Position{ID: "5002"}),
		db.RecordPosition(ctx, postgres.Position{ID: "5003", Direction: "short", Status: "Closing"}))
	open := func(want string) {
		t.Helper()
		held, err := db.OpenPositions(ctx)
		gives(t, "the open positions", held, err, want)
	}
	open(`[{"ID":"5001","Direction":"long"},{"ID":"5002","Direction":""}]`)
	const whole = `{"action": "long", "order_id": "9001", "position_id": "5001", "position_kind": "main", "instrument_uic": 41, "instrument_name": "“Turbo” 'x'", ` +
		`"position_amount": 40, "position_status": "Open", "related_order_id": ["77", "é, \"78\""], "instrument_symbol": "AB12C:xmil", "execution_time_open": "2026-11-18T14:10:00.25Z", ` +
		`"instrument_currency": "EUR", "position_open_price": 5.05, "position_total_open_price": 202}`
	const (
		bare    = `{"position_id": "5002", "position_kind": "main", "position_status": "Open", "related_order_id": []}`
		selling = `{"action": "short", "position_id": "5003", "position_kind": "main", "position_status": "Closing", "related_order_id": []}`
	)
	holds(t, rows, "turbo_data_position", whole, bare, selling)

	// The best only rises, the worst only falls, and never stands over 0.
	best := func(want string) {
		t.Helper()
		reached, err := db.BestOf(ctx, "5001")
		gives(t, "the best of a position", reached, err, want)
	}
	best("0")
	done(t, db.KeepBest(ctx, "5001", -2))
	best("-2")
	done(t, db.KeepBest(ctx, "5001", 3.5), db.KeepBest(ctx, "5001", 1.25))
	best("3.5")
	done(t, db.KeepWorst(ctx, "5001", 2))
	holds(t, rows, "position_worst", `{"updated_at": "now", "position_id": "5001", "worst_percent": 0}`)
	write(t, rows, "UPDATE position_worst SET updated_at = '2026-01-05T10:00:00Z'")
	done(t, db.KeepWorst(ctx, "5001", -4.5), db.KeepWorst(ctx, "5001", -1))
	holds(t, rows, "position_worst", `{"updated_at": "now", "position_id": "5001", "worst_percent": -4.5}`)

	done(t, db.KeepStop(ctx, "5001", "79"), db.RecordClosure(ctx, "5001", postgres.Closure{
		Price: new(4.7), Total: new(188.0), Profit: new(-14.0), Percent: new(-6.93), Reason: "Performance (Stoploss (-7%) hit at -6.93%)", At: bought.Add(time.Hour),
	}), db.RecordClosure(ctx, "5004", postgres.Closure{Percent: new(1.0), At: bought})) // which has no row
	open(`[{"ID":"5002","Direction":""}]`)
	holds(t, rows, "turbo_data_position", bare, selling,
		`{"action": "long", "order_id": "9001", "position_id": "5001", "position_kind": "main", "instrument_uic": 41, "instrument_name": "“Turbo” 'x'", `+
			`"position_amount": 40, "position_status": "Closed", "related_order_id": ["79"], "instrument_symbol": "AB12C:xmil", "execution_time_open": "2026-11-18T14:10:00.25Z", `+
			`"instrument_currency": "EUR", "position_open_price": 5.05, "execution_time_close": "2026-11-18T15:10:00.25Z", "position_close_price": 4.7, "position_profit_loss": -14, `+
			`"position_close_reason": "Performance (Stoploss (-7%) hit at -6.93%)", "position_total_open_price": 202, "position_total_close_price": 188, `+
			`"position_max_performance_percent": 3.5, "position_total_performance_percent": -6.93}`)
}

// A day counts the positions closed on it, in the order in which they closed, whatever the order of their rows.
func TestADayIsWhatItsTradesCameTo(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx, today := t.Context(), aDay()
	reads := func(trades, percent, results, together, byDirection string) {
		t.Helper()
		count, err := db.TradesToday(ctx)
		gives(t, "the trades opened today", count, err, trades)
		result, err := db.PercentToday(ctx)
		gives(t, "the day's result", result, err, percent)
		each, err := db.ResultsToday(ctx)
		gives(t, "the day's results", each, err, results)
		all, parts, err := db.FiguresToday(ctx)
		gives(t, "the day's figures", all, err, together)
		gives(t, "the day's figures by direction", parts, err, byDirection)
	}
	reads("0", "0", "[]", "[]", "[]")

	at := func(days, hour, minute int) time.Time { return today.Add(days).At(hour, minute, 0, time.UTC) }
	for _, p := range []struct {
		id, direction, status string
		opened, closed        time.Time
		percent, best, profit any
	}{
		{"4", "short", "Closed", at(0, 14, 0), at(0, 15, 0), nil, nil, nil}, // whose result is not known
		{"3", "long", "Closed", at(0, 14, 0), at(0, 15, 0), 2.0, 3.0, 4.5},
		{"2", "short", "Closed", at(0, 0, 0), at(0, 14, 30), -5.0, 1.0, -11.25},
		{"1", "long", "Closed", at(-1, 23, 0), at(0, 0, 0), 10.0, 12.0, 20.0},
		{"0", "long", "Closed", at(-1, 14, 0), at(0, 0, 0).Add(-time.Microsecond), -10.0, 5.0, -8.0},
		{"00", "long", "Closed", at(-1, 14, 0), at(-1, 15, 0), -20.0, 0.0, -30.0},
		{"longer ago", "short", "Closed", at(-9, 14, 0), at(-9, 15, 0), 50.0, 60.0, 99.0},
		{"being sold", "long", "Closing", at(0, 14, 0), at(0, 16, 0), 70.0, 70.0, 70.0},
		{"held", "long", "Open", at(0, 14, 0), time.Time{}, nil, 8.0, nil},
	} {
		var closed any
		if !p.closed.IsZero() {
			closed = p.closed
		}
		write(t, rows, `INSERT INTO turbo_data_position (position_id, action, position_status, execution_time_open, execution_time_close, position_total_performance_percent,
			position_max_performance_percent, position_profit_loss) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, p.id, p.direction, p.status, p.opened, closed, p.percent, p.best, p.profit)
	}
	// 1.10 x 0.95 x 1.02, and one that counts for nothing.
	day := today.Format("2006/01/02")
	reads("5", "6.59", "[10,-5,2,0]",
		`[{"Day":"`+day+`","Direction":"","Trades":4,"Average":2.3333333333333335,"Highest":10,"Lowest":-5,"Profit":13.25}]`,
		`[{"Day":"`+day+`","Direction":"long","Trades":2,"Average":6,"Highest":10,"Lowest":2,"Profit":24.5},`+
			`{"Day":"`+day+`","Direction":"short","Trades":2,"Average":-5,"Highest":-5,"Lowest":-5,"Profit":-11.25}]`)

	last, err := db.LastDays(ctx, 3)
	if err != nil || len(last) != 3 {
		t.Fatalf("the last days: %+v, %v", last, err)
	}
	for i, want := range []postgres.DayPercents{
		{Day: today, Real: 6.59, Best: 10, AtBest: 16.51},     // 1.12 x 1.01 x 1.03
		{Day: today.Add(-1), Real: -28, Best: -20, AtBest: 5}, // which never rose above its first sale
		{Day: today.Add(-2)},
	} {
		if last[i] != want {
			t.Errorf("%d days ago: %+v, and not %+v", i, last[i], want)
		}
	}

	closed, err := db.ClosedTrades(ctx, today.Add(-1), today)
	order := ""
	for _, one := range closed {
		order += one.PositionID + " "
	}
	if err != nil || order != "00 0 1 2 3 4 " {
		t.Errorf("closed from yesterday on: %s, %v", order, err)
	}
	closed, err = db.ClosedTrades(ctx, today.Add(-9), today.Add(-2))
	gives(t, "closed longer ago", closed, err, `[{"PositionID":"longer ago","Direction":"short","Percent":50,"Best":60,"Profit":99,"ClosedAt":"`+at(-9, 15, 0).Format(time.RFC3339)+`"}]`)
	profits, err := db.DailyProfits(ctx, today.Add(-1))
	if err != nil || len(profits) != 2 || profits[0].Day != today.Add(-9) || *profits[0].Profit != 99 || profits[1].Day != today.Add(-1) || *profits[1].Profit != -38 || profits[1].Trades != 2 {
		t.Errorf("the days' profits until yesterday: %+v, %v", profits, err)
	}
	if profits, err = db.DailyProfits(ctx, today); err != nil || len(profits) != 3 || profits[2].Day != today || *profits[2].Profit != 13.25 || profits[2].Trades != 4 {
		t.Errorf("the days' profits until today: %+v, %v", profits, err)
	}

	// What the day came to is written once, for good.
	done(t, db.KeepToday(ctx))
	write(t, rows, "UPDATE turbo_data_position SET position_status = 'Closed' WHERE position_id = 'being sold'")
	done(t, db.KeepToday(ctx))
	holds(t, rows, "trade_performance", `{"date_day": "`+today.String()+`", "perf_day_real": 6.59, "money_made_real": 13.25, "trade_number_real": 4}`)
}

func TestEntriesArePausedOnceAndResumed(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 0, 0, 0, time.UTC)
	state := func(want string) {
		t.Helper()
		kept, err := db.RiskState(ctx)
		gives(t, "what the services share", kept, err, want)
	}
	const never = `"0001-01-01T00:00:00Z"`
	edge := func(judged time.Time, want bool) {
		t.Helper()
		if paused, err := db.PauseByEdgeGuard(ctx, at.Add(time.Hour), judged); err != nil || paused != want {
			t.Errorf("the edge guard paused: %t, and not %t (%v)", paused, want, err)
		}
	}
	state(`{"LastLoss":` + never + `,"PausedSince":` + never + `,"PausedByAccountGuard":` + never + `,"PausedByEdgeGuard":` + never + `,"ResumedAt":` + never + `}`)

	// The operator's pause keeps the moment it began, and is never taken for the edge guard's; the last loss replaces the one before.
	done(t, db.RecordLoss(ctx, at), db.RecordLoss(ctx, at.Add(-time.Minute)), db.PauseEntries(ctx, at), db.PauseEntries(ctx, at.Add(time.Minute)))
	edge(at.Add(9*time.Hour), false)
	state(`{"LastLoss":"2026-11-18T13:59:00Z","PausedSince":"2026-11-18T14:00:00Z","PausedByAccountGuard":` + never + `,"PausedByEdgeGuard":` + never + `,"ResumedAt":` + never + `}`)
	done(t, db.ResumeEntries(ctx))
	state(`{"LastLoss":"2026-11-18T13:59:00Z","PausedSince":` + never + `,"PausedByAccountGuard":` + never + `,"PausedByEdgeGuard":` + never + `,"ResumedAt":"now"}`)

	done(t, db.PauseByAccountGuard(ctx, at), db.PauseByAccountGuard(ctx, at.Add(time.Minute)))
	state(`{"LastLoss":"2026-11-18T13:59:00Z","PausedSince":"2026-11-18T14:00:00Z","PausedByAccountGuard":"2026-11-18T14:00:00Z","PausedByEdgeGuard":` + never + `,"ResumedAt":"now"}`)
	done(t, db.ResumeEntries(ctx))

	// A judgement that began before the operator resumed does not pause again.
	edge(time.Now().Add(-time.Minute), false)
	write(t, rows, "UPDATE trade_risk_state SET value_time = $1 WHERE key = 'entries_resumed_at'", at)
	edge(at.Add(-time.Microsecond), false)
	edge(at, true)
	edge(at, false)
	state(`{"LastLoss":"2026-11-18T13:59:00Z","PausedSince":"2026-11-18T15:00:00Z","PausedByAccountGuard":` + never + `,"PausedByEdgeGuard":"2026-11-18T15:00:00Z","ResumedAt":"2026-11-18T14:00:00Z"}`)
	done(t, db.ResumeEntries(ctx))
	state(`{"LastLoss":"2026-11-18T13:59:00Z","PausedSince":` + never + `,"PausedByAccountGuard":` + never + `,"PausedByEdgeGuard":` + never + `,"ResumedAt":"now"}`)
}

func TestAnOrderIsKeptWithWhatBecameOfIt(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx, sent := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	o := postgres.Order{
		ID: "9001", Direction: "short", Side: "Buy", Kind: "main", Type: "Market", Amount: new(40), SentAt: sent, PositionID: "5001", Price: new(5.05), Cost: new(1.5),
		Instrument: postgres.Instrument{Name: new("A turbo"), Symbol: new("AB12C:xmil"), Currency: new("EUR"), UIC: new(41)},
	}
	again := o
	again.Amount = new(1)
	done(t, db.RecordOrder(ctx, o), db.RecordOrder(ctx, again), db.RecordOrder(ctx, postgres.Order{ID: "9002"}))
	holds(t, rows, "turbo_data_order", `{"order_id": "9002", "related_order_id": []}`,
		`{"action": "short", "buy_sell": "Buy", "order_id": "9001", "order_cost": 1.5, "order_kind": "main", "order_time": "2026-11-18T14:10:00Z", "order_type": "Market", "position_id": "5001", `+
			`"order_amount": 40, "instrument_uic": 41, "instrument_name": "A turbo", "instrument_price": 5.05, "related_order_id": [], "instrument_symbol": "AB12C:xmil", "instrument_currency": "EUR"}`)

	// Written once Saxo has it, then with its outcome, whichever comes first: an outcome is never written over.
	accepted := postgres.OrderExecution{OrderID: "9001", Purpose: "open", SentAt: sent, AcceptedAt: sent.Add(260 * time.Millisecond), RecordedBy: "trader"}
	ended := accepted
	ended.PositionID, ended.ConfirmedAt, ended.Lookups, ended.Outcome = "5001", sent.Add(time.Second), 2, "confirmed"
	gaveUp := postgres.OrderExecution{OrderID: "9002", Purpose: "close", GaveUpAt: sent.Add(time.Minute), Lookups: 9, Outcome: "gave_up", CancelAccepted: new(false), Detail: "Not among Saxo’s", RecordedBy: "position_monitor"}
	late := postgres.OrderExecution{OrderID: "9002", Purpose: "close", SentAt: sent, RecordedBy: "position_monitor"}
	cancelled := postgres.OrderExecution{OrderID: "9003", Purpose: "open", SentAt: sent, AcceptedAt: sent.Add(time.Second), RecordedBy: "trader"}
	done(t, db.RecordExecution(ctx, accepted), db.RecordExecution(ctx, ended), db.RecordExecution(ctx, accepted), db.RecordExecution(ctx, gaveUp), db.RecordExecution(ctx, late), db.RecordExecution(ctx, cancelled))
	cancelled.GaveUpAt, cancelled.Lookups, cancelled.Outcome, cancelled.CancelAccepted, cancelled.Detail = sent.Add(11*time.Second), 5, "gave_up", new(true), "Cancelled"
	done(t, db.RecordExecution(ctx, cancelled))
	holds(t, rows, "order_execution",
		`{"lookups": 2, "outcome": "confirmed", "purpose": "open", "sent_at": "2026-11-18T14:10:00Z", "order_id": "9001", "accepted_at": "2026-11-18T14:10:00.26Z", "position_id": "5001", `+
			`"recorded_by": "trader", "confirmed_at": "2026-11-18T14:10:01Z"}`,
		`{"detail": "Not among Saxo’s", "lookups": 9, "outcome": "gave_up", "purpose": "close", "order_id": "9002", "gave_up_at": "2026-11-18T14:11:00Z", "recorded_by": "position_monitor", "cancel_accepted": false}`,
		`{"detail": "Cancelled", "lookups": 5, "outcome": "gave_up", "purpose": "open", "sent_at": "2026-11-18T14:10:00Z", "order_id": "9003", "gave_up_at": "2026-11-18T14:10:11Z", `+
			`"accepted_at": "2026-11-18T14:10:01Z", "recorded_by": "trader", "cancel_accepted": true}`)

	request := func(id, purpose, outcome, order, position, reason string, later time.Duration) {
		t.Helper()
		done(t, db.RecordRequest(ctx, postgres.OrderRequest{ID: id, RequestedAt: sent.Add(later), AnsweredAt: sent.Add(later), Operation: "place", Purpose: purpose, Outcome: outcome, OrderID: order,
			PositionID: position, SignalUUID: "of " + id, Direction: "long", Reason: reason}))
	}
	request("a", "close", "accepted", "1", "5001", "Take-profit", 0)
	request("b", "close", "accepted", "2", "5001", "Stop-loss", time.Second) // written before one that was asked before it
	request("c", "close", "accepted", "3", "5001", "Trailing stop", time.Millisecond)
	request("d", "close", "refused", "", "5001", "End of day", time.Minute)
	request("e", "stop", "accepted", "4", "5001", "Protective", time.Minute)
	request("f", "close", "accepted", "5", "5002", "", 0)
	request("g", "close", "accepted", "6", "5003", "Not asked for", 0)
	request("h", "open", "accepted", "7", "", "A signal", 0)
	request("i", "open", "refused", "8", "", "A signal", 0)
	// A purchase is written as it leaves, then with its answer, which nothing changes.
	leaves := postgres.OrderRequest{ID: "j", RequestedAt: sent.Add(-time.Hour), Operation: "place", Purpose: "close", PositionID: "5004", Side: "Buy", Outcome: "no_answer", Body: new("{}"),
		RecordedBy: "trader", SignalUUID: "one", Direction: "long", Reason: "A signal", AssetType: "MiniFuture", Amount: new(40.0), OrderType: "Market", PriceSeen: new(5.05), Instrument: o.Instrument}
	answered := leaves
	answered.AnsweredAt, answered.Outcome, answered.OrderID, answered.Answer = sent, "refused", "9", new(`{"é": 1}`)
	answered.HTTPStatus, answered.ErrorCode, answered.ErrorMessage, answered.Side = new(400), new("InsufficientFunds"), "Not enough", "Sell"
	done(t, db.RecordRequest(ctx, leaves), db.RecordRequest(ctx, answered), db.RecordRequest(ctx, leaves))
	if kept := texts(t, rows, "SELECT jsonb_strip_nulls(to_jsonb(r))::text FROM order_request r WHERE request_id = 'j'"); timeless(kept[0]) != `{"action": "long", "amount": 40, "reason": "A signal", "outcome": "refused", "purpose": "close", `+
		`"buy_sell": "Buy", "order_id": "9", "operation": "place", "asset_type": "MiniFuture", "error_code": "InsufficientFunds", "order_type": "Market", "price_seen": 5.05, "request_id": "j", `+
		`"answered_at": "2026-11-18T14:10:00Z", "http_status": 400, "position_id": "5004", "recorded_by": "trader", "signal_uuid": "one", "request_body": "{}", "requested_at": "2026-11-18T13:10:00Z", `+
		`"error_message": "Not enough", "response_body": "{\"é\": 1}", "instrument_uic": 41, "instrument_name": "A turbo", "instrument_symbol": "AB12C:xmil", "instrument_currency": "EUR"}` {
		t.Errorf("the request answered: %s", kept)
	}
	reasons, err := db.SaleReasons(ctx, []string{"5001", "5002", "5009"})
	gives(t, "why the positions were sold", reasons, err, `{"5001":"Stop-loss"}`)
	bought, err := db.Purchases(ctx, []string{"1", "7", "8", "99"})
	gives(t, "what the orders bought", bought, err, `{"7":{"Direction":"long","SignalUUID":"of h","RequestedAt":"2026-11-18T14:10:00Z"}}`)
	reasons, err = db.SaleReasons(ctx, nil)
	gives(t, "why no position was sold", reasons, err, `{}`)
	bought, err = db.Purchases(ctx, nil)
	gives(t, "what no order bought", bought, err, `{}`)
}

func TestWhatTheTraderDecidedIsKeptOnce(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	taken := postgres.Decision{
		SignalUUID: "one", Action: "long", Index: "us100", Confidence: new(0.75), SignalAt: at.Add(-time.Second), ReceivedAt: at, AlertAt: at.Add(-500 * time.Millisecond), DecidedAt: at.Add(time.Second),
		Outcome: "executed", PositionID: "5001", OrderID: "9001",
	}
	again := taken
	again.Outcome, again.AlertAt = "refused", at
	done(t, db.RecordDecision(ctx, taken), db.RecordDecision(ctx, again),
		db.RecordDecision(ctx, postgres.Decision{SignalUUID: "two", Action: "close-position", DecidedAt: at.Add(time.Minute), Outcome: "refused", Reason: "Breaking trading rule: é"}),
		db.RecordDecision(ctx, postgres.Decision{SignalUUID: "three", DecidedAt: at, Outcome: "ignored"}), db.RecordDecision(ctx, postgres.Decision{SignalUUID: "never decided"}))
	holds(t, rows, "signal_alert_time", `{"signal_uuid": "one", "alert_timestamp": "2026-11-18T14:09:59.5Z"}`)
	holds(t, rows, "signal_journal", `{"signal_uuid": "never decided"}`, `{"outcome": "ignored", "decided_at": "2026-11-18T14:10:00Z", "signal_uuid": "three"}`,
		`{"action": "close-position", "reason": "Breaking trading rule: é", "outcome": "refused", "decided_at": "2026-11-18T14:11:00Z", "signal_uuid": "two"}`,
		`{"action": "long", "indice": "us100", "outcome": "executed", "order_id": "9001", "confidence": 0.75, "decided_at": "2026-11-18T14:10:01Z", "position_id": "5001", "signal_uuid": "one", `+
			`"signal_timestamp": "2026-11-18T14:09:59Z", "received_timestamp": "2026-11-18T14:10:00Z"}`)

	last, err := db.LastDecisions(ctx, 2)
	const none = `"0001-01-01T00:00:00Z"`
	gives(t, "the last signals", last, err, `[{"SignalUUID":"","Action":"close-position","Index":"","Confidence":null,"SignalAt":`+none+`,"ReceivedAt":`+none+`,"AlertAt":`+none+
		`,"DecidedAt":"2026-11-18T14:11:00Z","Outcome":"refused","Reason":"Breaking trading rule: é","PositionID":"","OrderID":""},`+
		`{"SignalUUID":"","Action":"long","Index":"us100","Confidence":0.75,"SignalAt":`+none+`,"ReceivedAt":"2026-11-18T14:10:00Z","AlertAt":`+none+
		`,"DecidedAt":"2026-11-18T14:10:01Z","Outcome":"executed","Reason":"","PositionID":"","OrderID":""}]`)
}

func TestTheHighestBalanceIsCountedFromAMoment(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx, day := t.Context(), pytime.NewDate(2026, 11, 18)
	highest := func(since time.Time, want string) {
		t.Helper()
		value, err := db.HighestBalance(ctx, since)
		gives(t, "the highest balance", value, err, want)
	}
	highest(time.Time{}, "null")
	db.RecordBalance(ctx, day.Add(-1), 1200.5)
	write(t, rows, "UPDATE account_balance_history SET recorded_at = '2026-11-17T21:00:00Z'")
	db.RecordBalance(ctx, day, 1300)
	write(t, rows, "UPDATE account_balance_history SET recorded_at = '2026-11-18T09:00:00Z' WHERE date_day = '2026-11-18'")
	db.RecordBalance(ctx, day, 1100) // later that day
	holds(t, rows, "account_balance_history", `{"date_day": "2026-11-17", "recorded_at": "2026-11-17T21:00:00Z", "total_value": 1200.5}`, `{"date_day": "2026-11-18", "recorded_at": "now", "total_value": 1100}`)
	highest(time.Time{}, "1200.5")
	highest(time.Date(2026, 11, 17, 21, 0, 0, 0, time.UTC), "1200.5")
	highest(time.Date(2026, 11, 17, 21, 0, 0, 1000, time.UTC), "1100")
	highest(time.Now().Add(time.Hour), "null")
}
