-- Orders table
CREATE TABLE IF NOT EXISTS turbo_data_order (
    action           VARCHAR(16),
    buy_sell         VARCHAR(8),
    order_id         VARCHAR(64) PRIMARY KEY,
    order_amount     INTEGER,
    order_type       VARCHAR(32),
    order_kind       VARCHAR(32),
    order_time       TIMESTAMPTZ,
    related_order_id TEXT[],
    position_id      VARCHAR(64),
    instrument_name  TEXT,
    instrument_symbol VARCHAR(64),
    instrument_uic   INTEGER,
    instrument_price DOUBLE PRECISION,
    instrument_currency VARCHAR(8),
    order_cost       DOUBLE PRECISION
);

-- Positions table
CREATE TABLE IF NOT EXISTS turbo_data_position (
    action                              VARCHAR(16),
    position_id                         VARCHAR(64) PRIMARY KEY,
    position_amount                     INTEGER,
    position_open_price                 DOUBLE PRECISION,
    position_close_price                DOUBLE PRECISION,
    position_close_reason               VARCHAR(128),
    position_profit_loss                DOUBLE PRECISION,
    position_total_open_price           DOUBLE PRECISION,
    position_total_close_price          DOUBLE PRECISION,
    position_total_performance_percent  DOUBLE PRECISION,
    position_max_performance_percent    DOUBLE PRECISION,
    position_status                     VARCHAR(16) DEFAULT 'Open',
    position_kind                       VARCHAR(32),
    execution_time_open                 TIMESTAMPTZ,
    execution_time_close                TIMESTAMPTZ,
    order_id                            VARCHAR(64),
    related_order_id                    TEXT[],
    instrument_name                     TEXT,
    instrument_symbol                   VARCHAR(64),
    instrument_uic                      INTEGER,
    instrument_currency                 VARCHAR(8)
);

-- Trade performance (daily aggregates)
CREATE TABLE IF NOT EXISTS trade_performance (
    date_day              DATE PRIMARY KEY,
    perf_day_real         DOUBLE PRECISION,
    money_made_real       DOUBLE PRECISION,
    trade_number_real     INTEGER,
    max_perf_day_simulated DOUBLE PRECISION
);

-- Encrypted token storage
CREATE TABLE IF NOT EXISTS auth_tokens (
    token_id      VARCHAR(64) PRIMARY KEY,
    token_type    VARCHAR(32),
    encrypted_data BYTEA,
    creation_time  TIMESTAMPTZ,
    last_update    TIMESTAMPTZ,
    metadata       TEXT
);

-- Shared risk-management state (e.g. cooldown-after-loss) across the trader and
-- position_monitor processes, which run as separate containers and therefore
-- cannot share in-memory state.
CREATE TABLE IF NOT EXISTS trade_risk_state (
    key         VARCHAR(64) PRIMARY KEY,
    value_time  TIMESTAMPTZ
);

-- Latest price and performance of each open position, as seen by the position
-- monitor. Written on a timer for the admin interface; nothing trades on it.
CREATE TABLE IF NOT EXISTS position_live_value (
    position_id         VARCHAR(64) PRIMARY KEY,
    bid                 DOUBLE PRECISION,
    performance_percent DOUBLE PRECISION,
    observed_at         TIMESTAMPTZ
);

-- What the trader and the position monitor say of themselves every fifteen
-- seconds: alive, and what they see (the position stream, the polling of
-- signals, Saxo's login). Read by the admin's health; nothing trades on it.
CREATE TABLE IF NOT EXISTS service_heartbeat (
    service     VARCHAR(32) PRIMARY KEY,
    beat_at     TIMESTAMPTZ NOT NULL,
    started_at  TIMESTAMPTZ,
    version     VARCHAR(32),
    figures     JSONB
);

-- What the trader did with each signal it received (executed, refused, ...).
CREATE TABLE IF NOT EXISTS signal_journal (
    signal_uuid        VARCHAR(64) PRIMARY KEY,
    action             VARCHAR(32),
    indice             VARCHAR(64),
    confidence         DOUBLE PRECISION,
    signal_timestamp   TIMESTAMPTZ,
    received_timestamp TIMESTAMPTZ,
    decided_at         TIMESTAMPTZ,
    outcome            VARCHAR(16),
    reason             TEXT,
    position_id        VARCHAR(64),
    order_id           VARCHAR(64)
);

-- When a signal's alert fired where it was raised (TradingView's {{timenow}}, the engine's sending), beside the
-- journal (whose signal_timestamp is TradingView's bar open): the time a signal took to reach WATA. Since v0.85.0.
CREATE TABLE IF NOT EXISTS signal_alert_time (
    signal_uuid        VARCHAR(64) PRIMARY KEY,
    alert_timestamp    TIMESTAMPTZ NOT NULL
);

-- What became of each order sent to Saxo, and when, as the service that sent it
-- saw it. Written in the background for the admin interface; nothing trades on it.
CREATE TABLE IF NOT EXISTS order_execution (
    order_id        VARCHAR(64) PRIMARY KEY,
    purpose         VARCHAR(8),
    position_id     VARCHAR(64),
    sent_at         TIMESTAMPTZ,
    accepted_at     TIMESTAMPTZ,
    confirmed_at    TIMESTAMPTZ,
    gave_up_at      TIMESTAMPTZ,
    lookups         INTEGER,
    outcome         VARCHAR(16),
    cancel_accepted BOOLEAN,
    detail          TEXT,
    recorded_by     VARCHAR(32)
);

-- Every request sent to Saxo's order endpoint (an order placed, orders
-- cancelled) and what Saxo answered, accepted or not, as the service that sent
-- it saw it. One row per request, written once its answer is known, in the
-- background, for the admin interface; nothing trades on it.
CREATE TABLE IF NOT EXISTS order_request (
    request_id          VARCHAR(36) PRIMARY KEY,
    requested_at        TIMESTAMPTZ,
    answered_at         TIMESTAMPTZ,
    recorded_by         VARCHAR(32),
    operation           VARCHAR(8),
    purpose             VARCHAR(8),
    position_id         VARCHAR(64),
    signal_uuid         VARCHAR(64),
    action              TEXT,
    reason              TEXT,
    instrument_uic      INTEGER,
    asset_type          TEXT,
    instrument_name     TEXT,
    instrument_symbol   TEXT,
    instrument_currency TEXT,
    buy_sell            VARCHAR(8),
    amount              DOUBLE PRECISION,
    order_type          TEXT,
    price_seen          DOUBLE PRECISION,
    outcome             VARCHAR(16),
    order_id            TEXT,
    http_status         INTEGER,
    error_code          TEXT,
    error_message       TEXT,
    request_body        TEXT,
    response_body       TEXT
);

-- The worst result each position reached, kept by the position monitor once it fell under its open (a position
-- without a row never did, or closed before v0.48.0): its best is turbo_data_position's.
CREATE TABLE IF NOT EXISTS position_worst (
    position_id     VARCHAR(64) PRIMARY KEY,
    worst_percent   DOUBLE PRECISION NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);

-- The positions the position monitor is to sell and has not sold yet, so that the one that starts after it goes on with
-- them, on this server or on the one that takes over. A row goes once Saxo no longer lists its position. Since v1.3.0.
CREATE TABLE IF NOT EXISTS position_to_sell (
    position_id     VARCHAR(64) PRIMARY KEY,
    direction       VARCHAR(8),
    reason          TEXT,
    since           TIMESTAMPTZ NOT NULL
);

-- Total account value, recorded with each daily report.
CREATE TABLE IF NOT EXISTS account_balance_history (
    date_day     DATE PRIMARY KEY,
    total_value  DOUBLE PRECISION,
    recorded_at  TIMESTAMPTZ
);

-- Indexes for common queries
CREATE INDEX IF NOT EXISTS idx_signal_journal_decided_at ON signal_journal (decided_at);
CREATE INDEX IF NOT EXISTS idx_position_status ON turbo_data_position (position_status);
CREATE INDEX IF NOT EXISTS idx_position_close_time ON turbo_data_position (execution_time_close);
CREATE INDEX IF NOT EXISTS idx_position_open_time ON turbo_data_position (execution_time_open);
CREATE INDEX IF NOT EXISTS idx_order_request_requested_at ON order_request (requested_at);
CREATE INDEX IF NOT EXISTS idx_order_request_position ON order_request (position_id);
