package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the TA engine writes: the journal of the signals its rules raised, what it says of itself, and what it measured of
// its ticks and runs.

// RaisedSignal is an alert of a signal rule's script that the rule turns into a signal.
type RaisedSignal struct {
	RuleID, RuleName     string
	ScriptID             string
	ScriptVersion        int
	Asset                string // capital/US100
	Side                 string // bid or ask
	Bars                 string // R60, 5, 10S...
	BarTime, BarClosedAt time.Time
	AlertKey             string
	AlertTitle           *string // that of an alertcondition; an alert() has none
	AlertMessage         string
	Action               string // "" when it is no signal WATA sends; Detail says why
	Index                string // us100
	Confidence           *float64
	Mode                 string // live or shadow
	RaisedAt             time.Time
	Outcome              string // sending, shadow or refused
	Detail               string
}

// JournalSignal writes a signal's row, before anything is sent, and gives its id. It is new the first time that this rule's
// alert of that bar is given, and has no id after: nothing is then sent twice.
func (db *DB) JournalSignal(ctx context.Context, s RaisedSignal) (id int64, isNew bool, err error) {
	return one(ctx, db, pgx.RowTo[int64], `
            INSERT INTO ta_signal
                (rule_id, rule_name, script_id, script_version, asset, side, bars, bar_time, bar_closed_at,
                 alert_key, alert_title, alert_message, action, indice, confidence, mode, raised_at, outcome, detail)
            VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
            ON CONFLICT (rule_id, bar_time, alert_key) DO NOTHING
            RETURNING id
            `, s.RuleID, s.RuleName, s.ScriptID, s.ScriptVersion, s.Asset, s.Side, s.Bars, s.BarTime, s.BarClosedAt,
		s.AlertKey, s.AlertTitle, s.AlertMessage, orNull(s.Action), s.Index, s.Confidence, s.Mode, s.RaisedAt, s.Outcome, orNull(s.Detail))
}

// SentSignal is what became of a journaled signal that was to be sent.
type SentSignal struct {
	Outcome    string    // sent, refused or failed
	At         time.Time // the web server had taken it
	HTTPStatus *int
	UUID       string  // the one the web server gave it
	Detail     *string // nil leaves the one the signal has
}

// CompleteSignal writes it in the signal's row.
func (db *DB) CompleteSignal(ctx context.Context, id int64, s SentSignal) error {
	_, err := db.exec(ctx, `
            UPDATE ta_signal
            SET outcome = $2, sent_at = $3, http_status = $4, signal_uuid = $5, detail = COALESCE($6, detail)
            WHERE id = $1
            `, id, s.Outcome, orNever(s.At), s.HTTPStatus, orNull(s.UUID), s.Detail)
	return err
}

// EngineState is what the engine says it is doing, which the admin reads: its age says whether the engine runs at all.
type EngineState struct {
	UpdatedAt, StartedAt time.Time
	Version              string
	State                string
	Detail               string
	Figures              *pyjson.Object
}

// WriteEngineState writes it over the one before.
func (db *DB) WriteEngineState(ctx context.Context, s EngineState) error {
	figures, err := figuresText(s.Figures)
	if err != nil {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO ta_engine_state (id, updated_at, started_at, version, state, detail, figures)
            VALUES (1, $1, $2, $3, $4, $5, $6::jsonb)
            ON CONFLICT (id) DO UPDATE SET
                updated_at = EXCLUDED.updated_at, started_at = EXCLUDED.started_at,
                version = EXCLUDED.version, state = EXCLUDED.state,
                detail = EXCLUDED.detail, figures = EXCLUDED.figures
            `, s.UpdatedAt, s.StartedAt, orNull(s.Version), s.State, orNull(s.Detail), figures)
	return err
}

// RuleState is a signal rule as the engine runs it.
type RuleState struct {
	RuleID        string
	UpdatedAt     time.Time
	State         string
	Detail        string
	Mode          string // live, shadow or off
	ScriptVersion *int   // nil, as Bars, of a rule that cannot be read
	Bars          *int   // those its run holds
	LastBarTime   time.Time
	LastAlertAt   time.Time
	Figures       *pyjson.Object
}

// ReplaceRuleStates makes the table hold these rules, and no other: those that are no longer in the rules' file go.
func (db *DB) ReplaceRuleStates(ctx context.Context, states []RuleState) error {
	ids := make([]string, len(states))
	for i, s := range states {
		ids[i] = s.RuleID
	}
	if _, err := db.exec(ctx, "DELETE FROM ta_rule_state WHERE NOT (rule_id = ANY($1::text[]))", ids); err != nil {
		return err
	}
	for _, s := range states {
		figures, err := figuresText(s.Figures)
		if err != nil {
			return err
		}
		_, err = db.exec(ctx, `
                INSERT INTO ta_rule_state
                    (rule_id, updated_at, state, detail, mode, script_version, bars, last_bar_time, last_alert_at, figures)
                VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb)
                ON CONFLICT (rule_id) DO UPDATE SET
                    updated_at = EXCLUDED.updated_at, state = EXCLUDED.state, detail = EXCLUDED.detail,
                    mode = EXCLUDED.mode, script_version = EXCLUDED.script_version, bars = EXCLUDED.bars,
                    last_bar_time = EXCLUDED.last_bar_time, last_alert_at = EXCLUDED.last_alert_at,
                    figures = EXCLUDED.figures
                `, s.RuleID, s.UpdatedAt, s.State, orNull(s.Detail), s.Mode, s.ScriptVersion, s.Bars, orNever(s.LastBarTime), orNever(s.LastAlertAt), figures)
		if err != nil {
			return err
		}
	}
	return nil
}

// EngineTick is a tick of the engine as it measured it. Its durations are in milliseconds and its memories in MB, which
// are nil where the system does not say them.
type EngineTick struct {
	At, EndedAt                                         time.Time
	Took, Read, Wrote                                   int // in all, reading the feed's bars, writing its states
	RowsRead                                            int
	CoveredUntil                                        time.Time // before which the feed had written everything
	RulesOn, Runs, Loads, Failed                        int
	Deferred                                            []string // the shadow rules left for the next tick
	Skipped                                             int      // the rules whose runner was not there
	Restarted                                           bool
	Error                                               string
	RunnerStarts, ShadowRunnerStarts                    *int
	LiveRSS, LivePeak, ShadowRSS, ShadowPeak, EngineRSS *float64
	MemoryUsed, MemoryLimit                             *float64 // the container's
	OOMKills                                            *int
	Figures                                             *pyjson.Object
}

// RuleRun is a run of a rule's script: its history loaded, or its new bars. A signal's run is its rule's whose tick is the
// moment the signal was raised at.
type RuleRun struct {
	RuleID                     string
	Tick                       time.Time
	Mode                       string // live or shadow
	Runner                     string // the one it ran on: live or shadow
	Kind                       string // load or append
	StartedAt, EndedAt, DoneAt time.Time
	Took                       int  // in milliseconds
	PineTS                     *int // what the runner says it took
	BarsGiven                  int
	BarsHeld                   *int
	BarClosedAt                time.Time // the newest bar given
	Asks, AsksTook             int       // the series its script asked for
	Alerts, Signals            int
	Outcome                    string // ok, failed or ended
	Detail                     string
	Figures                    *pyjson.Object
}

// WriteMonitoring writes ticks and runs. One that has its row keeps it.
func (db *DB) WriteMonitoring(ctx context.Context, ticks []EngineTick, runs []RuleRun) error {
	for _, t := range ticks {
		figures, err := figuresText(t.Figures)
		if err != nil {
			return err
		}
		// One a statement: the rules it deferred are an array, which unnest would flatten.
		_, err = db.exec(ctx, `
                INSERT INTO ta_engine_tick
                    (tick_at, ended_at, milliseconds, read_ms, rows_read, write_ms, covered_until, rules_on, runs,
                     loads, failed, deferred_rules, skipped, restarted, error, runner_starts, shadow_runner_starts,
                     live_rss_mb, live_peak_mb, shadow_rss_mb, shadow_peak_mb, engine_rss_mb, memory_used_mb,
                     memory_limit_mb, oom_kills, figures)
                VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26::jsonb)
                ON CONFLICT (tick_at) DO NOTHING
                `, t.At, t.EndedAt, t.Took, t.Read, t.RowsRead, t.Wrote, orNever(t.CoveredUntil), t.RulesOn, t.Runs,
			t.Loads, t.Failed, append([]string{}, t.Deferred...), t.Skipped, t.Restarted, orNull(t.Error), t.RunnerStarts, t.ShadowRunnerStarts,
			t.LiveRSS, t.LivePeak, t.ShadowRSS, t.ShadowPeak, t.EngineRSS, t.MemoryUsed,
			t.MemoryLimit, t.OOMKills, figures)
		if err != nil {
			return err
		}
	}
	if len(runs) == 0 {
		return nil
	}
	return db.writeRuns(ctx, runs)
}

// writeRuns writes the runs of many ticks in one statement.
func (db *DB) writeRuns(ctx context.Context, runs []RuleRun) error {
	var (
		rules, modes, runners, kinds, outcomes, figures []string
		ticks, started, ended, done                     []time.Time
		took, given, asks, asksTook, alerts, signals    []int
		pineTS, held                                    []*int
		barsClosed                                      pgtype.FlatArray[orNever]
		details                                         pgtype.FlatArray[orNull]
	)
	for _, r := range runs {
		text, err := figuresText(r.Figures)
		if err != nil {
			return err
		}
		rules, modes, runners, kinds = append(rules, r.RuleID), append(modes, r.Mode), append(runners, r.Runner), append(kinds, r.Kind)
		outcomes, figures = append(outcomes, r.Outcome), append(figures, text)
		ticks, started, ended, done = append(ticks, r.Tick), append(started, r.StartedAt), append(ended, r.EndedAt), append(done, r.DoneAt)
		took, given = append(took, r.Took), append(given, r.BarsGiven)
		asks, asksTook = append(asks, r.Asks), append(asksTook, r.AsksTook)
		alerts, signals = append(alerts, r.Alerts), append(signals, r.Signals)
		pineTS, held = append(pineTS, r.PineTS), append(held, r.BarsHeld)
		barsClosed, details = append(barsClosed, orNever(r.BarClosedAt)), append(details, orNull(r.Detail))
	}
	_, err := db.exec(ctx, `
            INSERT INTO ta_rule_run
                (rule_id, tick_at, mode, runner, kind, started_at, ended_at, done_at, milliseconds, pinets_ms,
                 bars_given, bars_held, bar_closed_at, asks, asks_ms, alerts, signals, outcome, detail, figures)
            SELECT * FROM unnest(
                $1::text[], $2::timestamptz[], $3::text[], $4::text[], $5::text[], $6::timestamptz[], $7::timestamptz[],
                $8::timestamptz[], $9::int[], $10::int[], $11::int[], $12::int[], $13::timestamptz[], $14::smallint[],
                $15::int[], $16::int[], $17::smallint[], $18::text[], $19::text[], $20::jsonb[]
            )
            ON CONFLICT (rule_id, tick_at) DO NOTHING
            `, rules, ticks, modes, runners, kinds, started, ended,
		done, took, pineTS, given, held, barsClosed, asks,
		asksTook, alerts, signals, outcomes, details, figures)
	return err
}

// PurgeMonitoring removes the ticks and the runs measured before a moment, and says how many rows went. It goes a day at a
// time, so that no statement holds for long: a month of a rule on ten-second bars is 250,000 runs.
func (db *DB) PurgeMonitoring(ctx context.Context, before time.Time) (removed int64, err error) {
	oldest, _, err := one(ctx, db, pgx.RowTo[orNever],
		"SELECT least((SELECT min(tick_at) FROM ta_engine_tick), (SELECT min(tick_at) FROM ta_rule_run))")
	if err != nil || time.Time(oldest).IsZero() {
		return 0, err
	}
	for from := time.Time(oldest); from.Before(before); {
		until := from.Add(24 * time.Hour)
		if until.After(before) {
			until = before
		}
		for _, table := range []string{"ta_rule_run", "ta_engine_tick"} {
			gone, err := db.exec(ctx, "DELETE FROM "+table+" WHERE tick_at < $1", until)
			removed += gone
			if err != nil {
				return removed, err
			}
		}
		from = until
	}
	return removed, nil
}
