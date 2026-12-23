-- Each alert of a signal rule's script that its rule turns into a signal, as
-- the TA engine raised it: journaled before anything is sent, then completed
-- with what the web server answered when the rule is live. One row per rule,
-- bar and alert: a bar evaluated again adds nothing, and sends nothing.
CREATE TABLE IF NOT EXISTS ta_signal (
    id              BIGSERIAL PRIMARY KEY,
    rule_id         VARCHAR(12) NOT NULL,
    rule_name       TEXT NOT NULL,
    script_id       VARCHAR(12) NOT NULL,
    script_version  INTEGER NOT NULL,
    asset           VARCHAR(80) NOT NULL,
    side            VARCHAR(4) NOT NULL,
    bars            VARCHAR(16) NOT NULL,
    bar_time        TIMESTAMPTZ NOT NULL,
    bar_closed_at   TIMESTAMPTZ NOT NULL,
    alert_key       TEXT NOT NULL,
    alert_title     TEXT,
    alert_message   TEXT,
    action          VARCHAR(32),
    indice          VARCHAR(64) NOT NULL,
    confidence      DOUBLE PRECISION,
    mode            VARCHAR(8) NOT NULL,
    raised_at       TIMESTAMPTZ NOT NULL,
    outcome         VARCHAR(16) NOT NULL,
    sent_at         TIMESTAMPTZ,
    http_status     INTEGER,
    signal_uuid     VARCHAR(64),
    detail          TEXT,
    UNIQUE (rule_id, bar_time, alert_key)
);
CREATE INDEX IF NOT EXISTS idx_ta_signal_raised_at ON ta_signal (raised_at);
CREATE INDEX IF NOT EXISTS idx_ta_signal_signal_uuid ON ta_signal (signal_uuid);

-- What the engine is doing, written again every ten seconds: one row, as
-- capital_feed_state (its age says whether the engine runs at all).
CREATE TABLE IF NOT EXISTS ta_engine_state (
    id           SMALLINT PRIMARY KEY CHECK (id = 1),
    updated_at   TIMESTAMPTZ NOT NULL,
    started_at   TIMESTAMPTZ NOT NULL,
    version      VARCHAR(32),
    state        VARCHAR(32) NOT NULL,
    detail       TEXT,
    figures      JSONB NOT NULL DEFAULT '{}'::jsonb
);

-- Each rule as the engine runs it, one row per rule of rules.json.
CREATE TABLE IF NOT EXISTS ta_rule_state (
    rule_id         VARCHAR(12) PRIMARY KEY,
    updated_at      TIMESTAMPTZ NOT NULL,
    state           VARCHAR(16) NOT NULL,
    detail          TEXT,
    mode            VARCHAR(8) NOT NULL,
    script_version  INTEGER,
    bars            INTEGER,
    last_bar_time   TIMESTAMPTZ,
    last_alert_at   TIMESTAMPTZ,
    figures         JSONB NOT NULL DEFAULT '{}'::jsonb
);

-- Each tick of the engine as it measured it (src/ta_engine/monitoring.py), kept
-- trade.config.ta_engine.monitoring_days: the engine removes the older rows.
CREATE TABLE IF NOT EXISTS ta_engine_tick (
    tick_at               TIMESTAMPTZ PRIMARY KEY,
    ended_at              TIMESTAMPTZ NOT NULL,
    milliseconds          INTEGER NOT NULL,
    read_ms               INTEGER NOT NULL DEFAULT 0,
    rows_read             INTEGER NOT NULL DEFAULT 0,
    write_ms              INTEGER NOT NULL DEFAULT 0,
    covered_until         TIMESTAMPTZ,
    rules_on              SMALLINT NOT NULL DEFAULT 0,
    runs                  SMALLINT NOT NULL DEFAULT 0,
    loads                 SMALLINT NOT NULL DEFAULT 0,
    failed                SMALLINT NOT NULL DEFAULT 0,
    deferred_rules        TEXT[] NOT NULL DEFAULT '{}',
    skipped               SMALLINT NOT NULL DEFAULT 0,
    restarted             BOOLEAN NOT NULL DEFAULT false,
    error                 TEXT,
    runner_starts         INTEGER,
    shadow_runner_starts  INTEGER,
    live_rss_mb           REAL,
    live_peak_mb          REAL,
    shadow_rss_mb         REAL,
    shadow_peak_mb        REAL,
    engine_rss_mb         REAL,
    memory_used_mb        REAL,
    memory_limit_mb       REAL,
    oom_kills             INTEGER,
    figures               JSONB NOT NULL DEFAULT '{}'::jsonb
);

-- Each run of a rule's script (its history loaded, or its new bars), kept as
-- ta_engine_tick. A signal's run is its rule's whose tick_at is its raised_at.
CREATE TABLE IF NOT EXISTS ta_rule_run (
    rule_id         VARCHAR(12) NOT NULL,
    tick_at         TIMESTAMPTZ NOT NULL,
    mode            VARCHAR(8) NOT NULL,
    runner          VARCHAR(8) NOT NULL,
    kind            VARCHAR(8) NOT NULL,
    started_at      TIMESTAMPTZ NOT NULL,
    ended_at        TIMESTAMPTZ NOT NULL,
    done_at         TIMESTAMPTZ NOT NULL,
    milliseconds    INTEGER NOT NULL,
    pinets_ms       INTEGER,
    bars_given      INTEGER NOT NULL,
    bars_held       INTEGER,
    bar_closed_at   TIMESTAMPTZ,
    asks            SMALLINT NOT NULL DEFAULT 0,
    asks_ms         INTEGER NOT NULL DEFAULT 0,
    alerts          INTEGER NOT NULL DEFAULT 0,
    signals         SMALLINT NOT NULL DEFAULT 0,
    outcome         VARCHAR(8) NOT NULL,
    detail          TEXT,
    figures         JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (rule_id, tick_at)
);
CREATE INDEX IF NOT EXISTS idx_ta_rule_run_tick_at ON ta_rule_run (tick_at);
