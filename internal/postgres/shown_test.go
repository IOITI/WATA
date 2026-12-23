package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// bot runs one of the statements of the bot's commands, by its name in Python.
func (b *beside) bot(statement string, arguments ...any) answer {
	b.t.Helper()
	return b.asked("src.mq_telegram.commands:Reader.rows", append([]any{pyjson.Obj("$constant", "src.mq_telegram.commands:"+statement)}, arguments...)...)
}

func (b *beside) beat() {
	service, started, figures := oneOf(b, "trader", "position_monitor"), b.recently(), b.figures()
	if figures == nil { // which no service gives
		figures = pyjson.Obj("polls", b.IntN(9), "ratio", 1e-05)
	}
	python := b.asked("AsyncDbHeartbeatManager.beat", service, started, "0.114.2", figures)
	b.same("a heartbeat", b.done(b.db.Beat(b.t.Context(), service, started, "0.114.2", figures)), python)
}

func (b *beside) shown() {
	b.shows(b.between("turbo_data_position", oneOf(b, "execution_time_close", "execution_time_open")))
}

// showsAll shows a day that holds every moment there is.
func (b *beside) showsAll() { b.shows(time.Now().AddDate(-9, 0, 0), time.Now().AddDate(0, 0, 3)) }

// shows reads what each command of the bot does, its day being that stretch of time.
func (b *beside) shows(from, until time.Time) {
	ctx := b.t.Context()
	beats, err := b.db.Heartbeats(ctx)
	listed := []any{}
	for service, beat := range beats {
		listed = append(listed, pyjson.Obj("service", service, "beat_at", beat.At, "version", beat.Version, "figures", beat.Figures))
	}
	b.same("the heartbeats", b.sorted(b.gave(listed, err)), b.sorted(b.eachRow(b.bot("HEARTBEATS_SQL"), func(row *pyjson.Object) {
		row.Set("figures", object(b.t, row.Get("figures").(string))) // the Python reads the text itself
	})))

	state, err := b.db.ShownRiskState(ctx)
	kept := []any{}
	for key, at := range map[string]time.Time{
		"entries_paused_since": state.PausedSince, "entries_paused_by_account_guard": state.PausedByAccountGuard, "entries_paused_by_edge_guard": state.PausedByEdgeGuard,
	} {
		if !at.IsZero() {
			kept = append(kept, pyjson.Obj("key", key, "value_time", at))
		}
	}
	keys := []string{"entries_paused_since", "entries_paused_by_account_guard", "entries_paused_by_edge_guard"}
	b.same("the pause", b.sorted(b.gave(kept, err)), b.sorted(b.bot("RISK_STATE_SQL", keys)))

	positions, err := b.db.ShownPositions(ctx)
	open, ids, worst := []any{}, []string{}, []any{}
	for _, p := range positions {
		open = append(open, pyjson.Obj("position_id", p.ID, "action", null(p.Direction), "instrument_name", null(p.Name), "position_amount", p.Amount,
			"position_open_price", p.OpenPrice, "execution_time_open", p.OpenedAt, "position_max_performance_percent", p.Best,
			"bid", p.Bid, "performance_percent", p.Percent, "observed_at", p.SeenAt))
		ids = append(ids, p.ID)
		if p.Worst != nil {
			worst = append(worst, pyjson.Obj("position_id", p.ID, "worst_percent", p.Worst))
		}
	}
	unnamed := func(row *pyjson.Object) { // a name that is "" and one that is NULL are shown alike
		if row.Get("instrument_name") == "" {
			row.Set("instrument_name", nil)
		}
	}
	b.same("the open positions shown", b.gave(open, err), b.eachRow(b.bot("OPEN_POSITIONS_SQL"), unnamed))
	b.same("their worst", b.sorted(b.gave(worst, err)), b.sorted(b.bot("WORST_SQL", ids)))

	closures, err := b.db.ClosuresBetween(ctx, from, until)
	closed := []any{}
	for _, c := range closures {
		closed = append(closed, pyjson.Obj("action", null(c.Direction), "execution_time_open", c.OpenedAt, "execution_time_close", c.ClosedAt,
			"position_total_performance_percent", c.Percent, "position_profit_loss", c.Profit, "position_close_reason", null(c.Reason)))
	}
	b.same("the closures", b.gave(closed, err), b.bot("CLOSED_TODAY_SQL", from, until))
	opened, err := b.db.OpenedBetween(ctx, from, until)
	count := b.bot("OPENED_TODAY_SQL", from, until)
	if count.gave == "[]" { // without the table, which the bot takes for 0
		count = b.gave([]any{pyjson.Obj("opened", 0)}, nil)
	}
	b.same("how many were opened", b.gave([]any{pyjson.Obj("opened", opened)}, err), count)

	most := b.IntN(9)
	decisions, err := b.db.LastDecisions(ctx, most)
	last := []any{}
	for _, d := range decisions {
		last = append(last, pyjson.Obj("action", null(d.Action), "indice", null(d.Index), "confidence", d.Confidence, "received_timestamp", d.ReceivedAt,
			"decided_at", d.DecidedAt, "outcome", null(d.Outcome), "reason", null(d.Reason)))
	}
	python := b.bot("SIGNALS_SQL", most)
	b.same("the last signals", b.sorted(b.gave(last, err)), b.sorted(python)) // of one moment, in the server's order
}

// eachRow changes the rows that Python gave.
func (b *beside) eachRow(rows answer, change func(*pyjson.Object)) answer {
	b.t.Helper()
	if rows.refused != "" {
		return rows
	}
	read, err := pyjson.UnmarshalString(rows.gave)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, row := range read.([]any) {
		change(row.(*pyjson.Object))
	}
	return answer{gave: plainText(read)}
}

// The services that write a row of their own as they work: before the first start of one, then once it has written.
func TestTheSignsOfTheServicesBesidePython(t *testing.T) {
	b := newBeside(t, 0, postgrestest.New, func(*postgres.DB, context.Context) error { return nil })
	signs := func() {
		t.Helper()
		row := func(sign postgres.Sign, err error) answer {
			rows := []any{}
			if !sign.At.IsZero() {
				rows = append(rows, pyjson.Obj("updated_at", sign.At, "state", sign.State))
			}
			return b.gave(rows, err)
		}
		b.same("the feed's", row(b.db.CapitalFeedSign(t.Context())), b.bot("CAPITAL_FEED_SQL"))
		b.same("the engine's", row(b.db.EngineSign(t.Context())), b.bot("TA_ENGINE_SQL"))
		at, bars, err := b.db.RecorderSign(t.Context())
		rows := []any{}
		if !at.IsZero() {
			rows = append(rows, pyjson.Obj("ts", at, "bars", bars))
		}
		b.same("the recorder's", b.gave(rows, err), b.bot("RECORDER_SQL"))
	}
	signs()
	b.shows(b.recently(), b.recently()) // no table is made yet: everything reads as empty
	for _, db := range []*postgres.DB{b.db, b.theirs} {
		if err := errors.Join(db.CreateTables(t.Context()), db.CreatePriceTables(t.Context()), db.CreateCapitalTables(t.Context()), db.CreateEngineTables(t.Context())); err != nil {
			t.Fatal(err)
		}
	}
	signs()
	b.both("INSERT INTO capital_feed_state (id, updated_at, started_at, state) VALUES (1, '2026-11-03T10:00:00.25Z', '2026-11-03T09:00:00Z', 'streaming')")
	b.both("INSERT INTO ta_engine_state (id, updated_at, started_at, state) VALUES (1, '2026-11-03T10:00:01.5Z', '2026-11-03T09:00:00Z', 'running')")
	b.both("INSERT INTO price_recorder_coverage (ts, feed_ok, instruments, bars) VALUES ('2026-11-03T10:00:00Z', true, 40, 38), ('2026-11-03T09:59:50Z', true, 41, 41)")
	signs()
}
