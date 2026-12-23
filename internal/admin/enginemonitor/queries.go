package enginemonitor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Records are what the TA engine writes of itself, and its signals with what the trader made of them, read for the
// console's pages. A table the engine has not made yet reads as an empty one: it makes them as it first starts.
type Records struct {
	DB   *postgres.DB
	Zone *time.Location // the trading one, in which days are counted
}

const (
	mostRows = 2000
	// slowestSignals are the slowest live signals of a period the Engine monitor lists, each a link to its own page.
	slowestSignals = 10
)

var (
	signalColumns = strings.Split("id, rule_id, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at, "+
		"alert_key, alert_title, alert_message, action, indice, confidence, mode, raised_at, outcome, sent_at, http_status, "+
		"signal_uuid, detail", ", ")
	traderColumns = []string{"decided_at", "outcome", "reason", "position_id"}
	tickColumns   = "tick_at, ended_at, milliseconds, read_ms, rows_read, write_ms, covered_until, rules_on, runs, " +
		"loads, failed, deferred_rules, skipped, restarted, error, runner_starts, shadow_runner_starts, " +
		"live_rss_mb, live_peak_mb, shadow_rss_mb, shadow_peak_mb, engine_rss_mb, memory_used_mb, " +
		"memory_limit_mb, oom_kills"
)

// Which are the signals asked for: of days (both included), of one rule, so many at most.
type Which struct {
	From, To *pytime.Date
	Rule     *string
}

// query gathers the arguments of a statement as it is written.
type query struct{ given []any }

func (q *query) give(value any) string {
	q.given = append(q.given, value)
	return fmt.Sprintf("$%d", len(q.given))
}

// of is the condition of one rule on a column, "" for every rule.
func (q *query) of(column string, rule *string) string {
	if rule == nil {
		return ""
	}
	return " AND " + column + " = " + q.give(*rule)
}

// days are the conditions of the days of a moment, in the trading timezone.
func (r Records) days(q *query, column string, from, to *pytime.Date) []string {
	if from == nil && to == nil {
		return nil
	}
	day := fmt.Sprintf("(%s AT TIME ZONE %s)::date", column, q.give(r.Zone.String()))
	var conditions []string
	if from != nil {
		conditions = append(conditions, day+" >= "+q.give(from.String())+"::date")
	}
	if to != nil {
		conditions = append(conditions, day+" <= "+q.give(to.String())+"::date")
	}
	return conditions
}

func (r Records) where(q *query, which Which) string {
	conditions := r.days(q, "s.raised_at", which.From, which.To)
	if which.Rule != nil {
		conditions = append(conditions, "s.rule_id = "+q.give(*which.Rule))
	}
	if len(conditions) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(conditions, " AND ")
}

// Signals are those the engine raised, newest first, each with what the trader made of it when it was sent ("trader",
// null otherwise).
func (r Records) Signals(ctx context.Context, which Which, limit int) ([]*pyjson.Object, error) {
	q := &query{}
	where := r.where(q, which)
	own := make([]string, len(signalColumns))
	for i, column := range signalColumns {
		own[i] = "s." + column
	}
	theirs := make([]string, len(traderColumns))
	for i, column := range traderColumns {
		theirs[i] = "j." + column + " AS trader__" + column
	}
	rows, err := r.DB.Objects(ctx, fmt.Sprintf(`
            SELECT %s,
                   %s
            FROM ta_signal s
            LEFT JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            %s
            ORDER BY s.raised_at DESC, s.id DESC
            LIMIT %d
            `, strings.Join(own, ", "), strings.Join(theirs, ", "), where, min(max(limit, 1), mostRows)), q.given...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		trader := &pyjson.Object{}
		for _, column := range traderColumns {
			trader.Set(column, row.Get("trader__"+column))
			row.Delete("trader__" + column)
		}
		if trader.Get("decided_at") != nil {
			row.Set("trader", trader)
		} else {
			row.Set("trader", nil)
		}
	}
	return rows, nil
}

// SignalsTotal counts them: what a list cut at its limit is of.
func (r Records) SignalsTotal(ctx context.Context, which Which) (int64, error) {
	q := &query{}
	row, err := r.DB.Object(ctx, "SELECT COUNT(*) AS total FROM ta_signal s "+r.where(q, which), q.given...)
	total, _ := row.Get("total").(int64)
	return total, err
}

// OtherSignals are those the trader received for an index on a day, oldest first, except those the engine sent:
// TradingView's, for setting beside WATA's.
func (r Records) OtherSignals(ctx context.Context, indice string, day pytime.Date) ([]*pyjson.Object, error) {
	q := &query{}
	conditions := append([]string{"j.indice = " + q.give(indice)}, r.days(q, "j.decided_at", &day, &day)...)
	statement := `
            SELECT j.signal_uuid, j.action, j.indice, j.confidence, j.signal_timestamp, j.received_timestamp,
                   j.decided_at, j.outcome, j.reason, j.position_id
            FROM signal_journal j
            WHERE ` + strings.Join(conditions, " AND ") + ` %s
            ORDER BY j.signal_timestamp ASC NULLS LAST, j.signal_uuid ASC
            LIMIT ` + fmt.Sprint(mostRows)
	rows, err := r.DB.StrictObjects(ctx,
		fmt.Sprintf(statement, "AND NOT EXISTS (SELECT 1 FROM ta_signal s WHERE s.signal_uuid = j.signal_uuid)"), q.given...)
	if err != nil && postgres.NotMade(err) {
		// The engine never ran: none of them is WATA's.
		return r.DB.Objects(ctx, fmt.Sprintf(statement, ""), q.given...)
	}
	return rows, err
}

// figured gives a row's figures as an object, an empty one without any.
func figured(row *pyjson.Object) *pyjson.Object {
	figures := row.Get("figures")
	if text, is := figures.(string); is {
		figures, _ = pyjson.UnmarshalString(text)
	}
	if !pyjson.Truthy(figures) {
		figures = &pyjson.Object{}
	}
	return row.Set("figures", figures)
}

// State is what the engine last wrote of itself; nil when it never ran.
func (r Records) State(ctx context.Context) (*pyjson.Object, error) {
	row, err := r.DB.Object(ctx, "SELECT updated_at, started_at, version, state, detail, figures FROM ta_engine_state WHERE id = 1")
	if row == nil {
		return nil, err
	}
	return figured(row), err
}

// RuleStates are the rules as the engine runs them, by rule id. A rule's last alert is the newer of the engine's, which
// it keeps in memory alone, and of its journaled signals.
func (r Records) RuleStates(ctx context.Context) (*pyjson.Object, error) {
	rows, err := r.DB.Objects(ctx, `
            SELECT s.rule_id, s.updated_at, s.state, s.detail, s.mode, s.script_version, s.bars, s.last_bar_time,
                   GREATEST(s.last_alert_at, (SELECT max(t.raised_at) FROM ta_signal t WHERE t.rule_id = s.rule_id))
                       AS last_alert_at,
                   s.figures
            FROM ta_rule_state s
            `)
	states := &pyjson.Object{}
	for _, row := range rows {
		row = figured(row)
		id := row.Text("rule_id")
		row.Delete("rule_id")
		states.Set(id, row)
	}
	return states, err
}

const (
	// milliseconds between two moments, and the start of the bar of time a moment falls in (epoch seconds, from the
	// bucket's length given as $3): figured in SQL, so that a month of runs is never read.
	milliseconds = "(extract(epoch FROM %s) * 1000)::float8"
	bucketOfTime = "extract(epoch FROM date_bin($3::interval, %s, TIMESTAMPTZ '2000-01-01 00:00:00+00'))::bigint"
	// steady are the ticks judged by their time: neither the daily restart, nor a load of a rule, nor a check of a
	// continued run, each a whole run more by design.
	steady = "loads = 0 AND NOT restarted AND figures->'checks' IS NULL"
	// A check differed when the whole run gave something else, or failed where the continued run went on.
	differed    = "(c->>'same' = 'false' OR c->>'outcome' = 'failed')"
	checkFigure = `c->>'rule_id' AS rule_id, c->>'mode' AS mode, c->>'runner' AS runner, count(*) AS checks,
       count(*) FILTER (WHERE ` + differed + `) AS differed,
       max((c->>'ms')::int) AS check_max_ms,
       (array_agg(c->>'difference' ORDER BY tick_at DESC) FILTER (WHERE ` + differed + `))[1] AS last_difference`
)

func ms(moments string) string      { return fmt.Sprintf(milliseconds, moments) }
func bucket(column string) string   { return fmt.Sprintf(bucketOfTime, column) }
func interval(seconds int64) string { return fmt.Sprintf("%d seconds", seconds) }

// percentiles takes <name>_ms, a median and a 95 % made in one sort, apart into <name>_p50_ms and <name>_p95_ms.
func percentiles(row *pyjson.Object, name string) *pyjson.Object {
	values := row.List(name + "_ms")
	row.Delete(name + "_ms")
	if len(values) == 0 {
		values = []any{nil, nil}
	}
	return row.Set(name+"_p50_ms", values[0]).Set(name+"_p95_ms", values[1])
}

// Recent is the engine's last tick, and what its ticks, its runs and the live signals were since a moment.
type Recent struct {
	LastTick  *pyjson.Object // nil before it measured any
	KeptSince any
	Ticks     *pyjson.Object

	Runs, Deferred, Checks, Signals []*pyjson.Object
}

// reading runs the statements of one answer, and keeps the first failure.
type reading struct {
	ctx context.Context
	db  *postgres.DB
	err error
}

func (r *reading) rows(sql string, arguments ...any) []*pyjson.Object {
	if r.err != nil {
		return nil
	}
	var rows []*pyjson.Object
	rows, r.err = r.db.Objects(r.ctx, sql, arguments...)
	return rows
}

func first(rows []*pyjson.Object) *pyjson.Object {
	if len(rows) == 0 {
		return nil
	}
	return rows[0]
}

// Recent reads the Engine monitor's last minutes; everything is empty before the engine measured anything.
func (r Records) Recent(ctx context.Context, since time.Time, slowTickMS int64) (Recent, error) {
	read := &reading{ctx: ctx, db: r.DB}
	var recent Recent
	recent.LastTick = first(read.rows("SELECT " + tickColumns + ", (SELECT min(tick_at) FROM ta_engine_tick) AS kept_since " +
		"FROM ta_engine_tick ORDER BY tick_at DESC LIMIT 1"))
	if recent.LastTick != nil {
		recent.KeptSince = recent.LastTick.Get("kept_since")
		recent.LastTick.Delete("kept_since")
	}
	recent.Ticks = first(read.rows(`
            SELECT count(*) AS ticks,
                   percentile_cont(0.5) WITHIN GROUP (ORDER BY milliseconds::float8) AS tick_p50_ms,
                   max(milliseconds) AS tick_max_ms,
                   -- A tick that loaded a rule or checked a continued run takes a whole run more, by design.
                   max(milliseconds) FILTER (WHERE `+steady+`) AS steady_tick_max_ms,
                   count(*) FILTER (WHERE milliseconds > $2 AND `+steady+`) AS slow_ticks,
                   -- The engine's first tick after a start may find the feed stopped with it (a deploy).
                   max(`+ms("tick_at - covered_until")+`) FILTER (WHERE figures->'first' IS NULL) AS feed_lag_max_ms,
                   max(memory_used_mb) AS memory_used_max_mb,
                   max(memory_limit_mb) AS memory_limit_mb,
                   greatest(max(oom_kills) - min(oom_kills), 0) AS oom_kills,
                   sum(cardinality(deferred_rules)) AS deferred
            FROM ta_engine_tick
            WHERE tick_at >= $1
            `, since, slowTickMS))
	recent.Runs = read.rows(`
            SELECT rule_id, mode, runner,
                   count(*) AS runs,
                   count(*) FILTER (WHERE kind = 'load') AS loads,
                   max(milliseconds) FILTER (WHERE kind = 'append') AS append_max_ms,
                   max(milliseconds) FILTER (WHERE kind = 'load') AS load_max_ms,
                   count(*) FILTER (WHERE outcome = 'failed') AS failed,
                   count(*) FILTER (WHERE outcome = 'ended') AS ended,
                   (array_agg(detail ORDER BY tick_at DESC) FILTER (WHERE outcome <> 'ok'))[1] AS last_failure,
                   max(`+ms("tick_at - bar_closed_at")+`) FILTER (WHERE kind = 'append') AS age_max_ms,
                   max(`+ms("done_at - bar_closed_at")+`) FILTER (WHERE kind = 'append') AS delay_max_ms
            FROM ta_rule_run
            WHERE tick_at >= $1
            GROUP BY rule_id, mode, runner
            ORDER BY rule_id, runner
            `, since)
	recent.Deferred = read.rows(`
            SELECT waited.rule_id, count(*) AS ticks
            FROM ta_engine_tick, unnest(deferred_rules) AS waited(rule_id)
            WHERE tick_at >= $1
            GROUP BY waited.rule_id
            ORDER BY waited.rule_id
            `, since)
	recent.Checks = read.rows("SELECT "+checkFigure+" FROM ta_engine_tick, jsonb_array_elements(figures->'checks') AS c "+
		"WHERE tick_at >= $1 GROUP BY 1, 2, 3 ORDER BY 1, 3", since)
	recent.Signals = read.rows(`
            SELECT rule_id, outcome, CASE WHEN outcome IN ('refused', 'failed') THEN detail END AS detail,
                   count(*) AS signals
            FROM ta_signal
            WHERE mode = 'live' AND raised_at >= $1
            GROUP BY 1, 2, 3
            ORDER BY 1, 2, 3
            `, since)
	return recent, read.err
}

// Measures are what the engine measured over a period, by bar of time and by rule, with its signals' delivery and
// results.
type Measures struct {
	KeptSince any

	Ticks, RunsByBucket, SignalsByBucket, Rules, Deferred, Checks, LeftContinued []*pyjson.Object
	Signals, Steps, Slowest, Trader, Results                                     []*pyjson.Object
}

// Asked is a period asked of the engine's measures.
type Asked struct {
	Start, End time.Time
	Bucket     int64 // seconds of each bar of time
	Rule       *string
	SignalAge  int64 // seconds after which a signal is late
	SlowTickMS int64
}

// Period reads the Engine monitor's page.
func (r Records) Period(ctx context.Context, asked Asked) (Measures, error) {
	read := &reading{ctx: ctx, db: r.DB}
	var m Measures
	start, end, length := asked.Start, asked.End, interval(asked.Bucket)
	m.Ticks = read.rows(`
            SELECT `+bucket("tick_at")+` AS t,
                   count(*) AS ticks,
                   percentile_cont(0.5) WITHIN GROUP (ORDER BY milliseconds::float8) AS tick_p50_ms,
                   max(milliseconds) AS tick_max_ms,
                   count(*) FILTER (WHERE milliseconds > $4 AND `+steady+`) AS slow,
                   percentile_cont(0.5) WITHIN GROUP (ORDER BY `+ms("tick_at - covered_until")+`) AS feed_lag_p50_ms,
                   max(`+ms("tick_at - covered_until")+`) AS feed_lag_max_ms,
                   max(live_rss_mb) AS live_rss_mb, max(shadow_rss_mb) AS shadow_rss_mb, max(engine_rss_mb) AS engine_rss_mb,
                   max(memory_used_mb) AS memory_used_mb, max(memory_limit_mb) AS memory_limit_mb,
                   bool_or(restarted) AS restarted,
                   min(runner_starts) AS runner_starts_min, max(runner_starts) AS runner_starts_max,
                   sum(cardinality(deferred_rules)) AS deferred
            FROM ta_engine_tick
            WHERE tick_at >= $1 AND tick_at < $2
            GROUP BY 1
            ORDER BY 1
            `, start, end, length, asked.SlowTickMS)

	q := &query{given: []any{start, end, length}}
	of := q.of("rule_id", asked.Rule)
	m.RunsByBucket = read.rows(`
            SELECT `+bucket("tick_at")+` AS t,
                   count(*) FILTER (WHERE kind = 'append') AS runs,
                   count(*) FILTER (WHERE kind = 'load') AS loads,
                   count(*) FILTER (WHERE outcome <> 'ok') AS failed,
                   percentile_cont(ARRAY[0.5, 0.95]) WITHIN GROUP (ORDER BY milliseconds::float8)
                       FILTER (WHERE kind = 'append') AS run_ms,
                   max(milliseconds) FILTER (WHERE kind = 'append') AS run_max_ms,
                   percentile_cont(0.5) WITHIN GROUP (ORDER BY `+ms("done_at - bar_closed_at")+`)
                       FILTER (WHERE kind = 'append') AS delay_p50_ms,
                   max(`+ms("done_at - bar_closed_at")+`) FILTER (WHERE kind = 'append') AS delay_max_ms
            FROM ta_rule_run
            WHERE tick_at >= $1 AND tick_at < $2`+of+`
            GROUP BY 1
            ORDER BY 1
            `, q.given...)

	q = &query{given: []any{start, end, length, closeWithEntry}}
	of = q.of("rule_id", asked.Rule)
	m.SignalsByBucket = read.rows(`
            SELECT `+bucket("raised_at")+` AS t,
                   count(*) FILTER (WHERE outcome = 'sent') AS sent,
                   count(*) FILTER (
                       WHERE mode = 'live' AND outcome IN ('refused', 'failed', 'sending') AND detail IS DISTINCT FROM $4
                   ) AS not_sent,
                   count(*) FILTER (WHERE mode = 'shadow') AS shadow
            FROM ta_signal
            WHERE raised_at >= $1 AND raised_at < $2`+of+`
            GROUP BY 1
            ORDER BY 1
            `, q.given...)

	q = &query{given: []any{start, end}}
	of = q.of("rule_id", asked.Rule)
	m.Rules = read.rows(`
            SELECT rule_id,
                   count(*) FILTER (WHERE kind = 'append') AS runs,
                   count(*) FILTER (WHERE kind = 'load') AS loads,
                   count(*) FILTER (WHERE kind = 'append' AND figures->>'continued' = 'true') AS continued,
                   count(*) FILTER (WHERE outcome = 'failed') AS failed,
                   count(*) FILTER (WHERE outcome = 'ended') AS ended,
                   percentile_cont(ARRAY[0.5, 0.95]) WITHIN GROUP (ORDER BY milliseconds::float8)
                       FILTER (WHERE kind = 'append') AS run_ms,
                   max(milliseconds) FILTER (WHERE kind = 'append') AS run_max_ms,
                   max(milliseconds) FILTER (WHERE kind = 'load') AS load_max_ms,
                   avg(pinets_ms::float8) FILTER (WHERE kind = 'append') AS pinets_avg_ms,
                   max(bars_held) AS bars_max,
                   sum(asks) AS asks,
                   percentile_cont(ARRAY[0.5, 0.95]) WITHIN GROUP (ORDER BY `+ms("done_at - bar_closed_at")+`)
                       FILTER (WHERE kind = 'append') AS delay_ms,
                   max(`+ms("done_at - bar_closed_at")+`) FILTER (WHERE kind = 'append') AS delay_max_ms,
                   max(`+ms("tick_at - bar_closed_at")+`) FILTER (WHERE kind = 'append') AS age_max_ms,
                   max(tick_at) AS last_run_at,
                   (array_agg(detail ORDER BY tick_at DESC) FILTER (WHERE outcome <> 'ok'))[1] AS last_failure
            FROM ta_rule_run
            WHERE tick_at >= $1 AND tick_at < $2`+of+`
            GROUP BY rule_id
            ORDER BY rule_id
            `, q.given...)

	q = &query{given: []any{start, end}}
	of = q.of("waited.rule_id", asked.Rule)
	m.Deferred = read.rows(`
            SELECT waited.rule_id, count(*) AS ticks
            FROM ta_engine_tick, unnest(deferred_rules) AS waited(rule_id)
            WHERE tick_at >= $1 AND tick_at < $2`+of+`
            GROUP BY waited.rule_id
            ORDER BY waited.rule_id
            `, q.given...)

	q = &query{given: []any{start, end}}
	of = q.of("c->>'rule_id'", asked.Rule)
	m.Checks = read.rows("SELECT "+checkFigure+" FROM ta_engine_tick, jsonb_array_elements(figures->'checks') AS c "+
		"WHERE tick_at >= $1 AND tick_at < $2"+of+" GROUP BY 1, 2, 3 ORDER BY 1, 3", q.given...)

	// The moments a rule's new bars stopped continuing its run: on the measure of the run that found it, or of the check.
	q = &query{given: []any{start, end}}
	ofRun := q.of("rule_id", asked.Rule)
	ofCheck := q.of("c->>'rule_id'", asked.Rule)
	m.LeftContinued = read.rows(`
            SELECT rule_id, tick_at AS at, figures->>'left_continued' AS why, figures->>'cause' AS cause
            FROM ta_rule_run
            WHERE tick_at >= $1 AND tick_at < $2 AND figures ? 'left_continued'`+ofRun+`
            UNION ALL
            SELECT c->>'rule_id', tick_at, c->>'left_continued', c->>'cause'
            FROM ta_engine_tick, jsonb_array_elements(figures->'checks') AS c
            WHERE tick_at >= $1 AND tick_at < $2 AND c ? 'left_continued'`+ofCheck+`
            ORDER BY at
            LIMIT 200
            `, q.given...)

	q = &query{given: []any{start, end, float64(asked.SignalAge)}}
	of = q.of("rule_id", asked.Rule)
	m.Signals = read.rows(`
            SELECT rule_id, mode, outcome, CASE WHEN outcome IN ('refused', 'failed') THEN detail END AS detail,
                   count(*) AS signals,
                   count(*) FILTER (WHERE raised_at - bar_closed_at > make_interval(secs => $3)) AS late
            FROM ta_signal
            WHERE raised_at >= $1 AND raised_at < $2`+of+`
            GROUP BY 1, 2, 3, 4
            ORDER BY 1, 2, 3, 4
            LIMIT `+fmt.Sprint(mostRows)+`
            `, q.given...)

	steps := make([]string, len(deliverySteps))
	for i, step := range deliverySteps {
		steps[i] = "('" + step.key + "', " + ms("("+step.moments+")") + ")"
	}
	q = &query{given: []any{start, end}}
	of = q.of("s.rule_id", asked.Rule)
	m.Steps = read.rows(`
            SELECT step, count(ms) AS signals,
                   percentile_cont(0.5) WITHIN GROUP (ORDER BY ms) AS p50,
                   percentile_cont(0.95) WITHIN GROUP (ORDER BY ms) AS p95,
                   max(ms) AS max
            FROM ta_signal s
            LEFT JOIN ta_rule_run r ON r.rule_id = s.rule_id AND r.tick_at = s.raised_at
            LEFT JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            LEFT JOIN order_execution e ON e.order_id = j.order_id
            CROSS JOIN LATERAL (VALUES
                `+strings.Join(steps, ",\n")+`
            ) AS steps(step, ms)
            WHERE s.mode = 'live' AND s.outcome = 'sent' AND s.raised_at >= $1 AND s.raised_at < $2`+of+`
            GROUP BY step
            `, q.given...)

	// The live signals that took longest from their bar's close to their position, or to the trader's outcome without
	// one: what a step's 95th percentile is made of, each to be opened.
	q = &query{given: []any{start, end}}
	of = q.of("s.rule_id", asked.Rule)
	m.Slowest = read.rows(`
            SELECT s.id AS ta_signal_id, s.signal_uuid, s.rule_id, s.rule_name, s.action, s.bar_closed_at,
                   j.outcome AS trader_outcome, j.position_id,
                   e.confirmed_at IS NOT NULL AS to_position,
                   `+ms("COALESCE(e.confirmed_at, j.decided_at) - s.bar_closed_at")+` AS total_ms
            FROM ta_signal s
            JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            LEFT JOIN order_execution e ON e.order_id = j.order_id
            WHERE s.mode = 'live' AND s.outcome = 'sent' AND s.raised_at >= $1 AND s.raised_at < $2`+of+`
              AND COALESCE(e.confirmed_at, j.decided_at) IS NOT NULL
            ORDER BY total_ms DESC, s.id DESC
            LIMIT `+fmt.Sprint(slowestSignals)+`
            `, q.given...)

	q = &query{given: []any{start, end}}
	of = q.of("s.rule_id", asked.Rule)
	m.Trader = read.rows(`
            SELECT j.outcome, CASE WHEN j.outcome IN ('refused', 'failed') THEN j.reason END AS reason, count(*) AS signals
            FROM ta_signal s
            LEFT JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            WHERE s.mode = 'live' AND s.outcome = 'sent' AND s.raised_at >= $1 AND s.raised_at < $2`+of+`
            GROUP BY 1, 2
            ORDER BY 3 DESC
            LIMIT 50
            `, q.given...)

	q = &query{given: []any{start, end}}
	of = q.of("s.rule_id", asked.Rule)
	m.Results = read.rows(`
            SELECT s.rule_id,
                   count(*) AS positions,
                   count(*) FILTER (WHERE p.position_status = 'Open') AS open,
                   count(*) FILTER (WHERE p.position_status = 'Closed' AND p.position_profit_loss > 0) AS won,
                   count(*) FILTER (WHERE p.position_status = 'Closed' AND p.position_profit_loss < 0) AS lost,
                   sum(p.position_profit_loss) FILTER (WHERE p.position_status = 'Closed') AS profit_loss,
                   avg(p.position_total_performance_percent) FILTER (WHERE p.position_status = 'Closed') AS average_percent
            FROM ta_signal s
            JOIN signal_journal j ON j.signal_uuid = s.signal_uuid
            JOIN turbo_data_position p ON p.position_id = j.position_id
            WHERE s.mode = 'live' AND s.raised_at >= $1 AND s.raised_at < $2`+of+`
            GROUP BY s.rule_id
            ORDER BY s.rule_id
            `, q.given...)

	m.KeptSince = first(read.rows("SELECT min(tick_at) AS kept_since FROM ta_engine_tick")).Get("kept_since")
	for _, row := range m.RunsByBucket {
		percentiles(row, "run")
	}
	for _, row := range m.Rules {
		percentiles(percentiles(row, "run"), "delay")
	}
	return m, read.err
}
