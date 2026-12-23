-- The instruments of Capital.com that are recorded. The epic is Capital.com's
-- name for one, the label WATA's (the indice of its rules, the folder of the
-- day files).
CREATE TABLE IF NOT EXISTS capital_instrument (
    id               SERIAL PRIMARY KEY,
    epic             VARCHAR(64) NOT NULL UNIQUE,
    label            VARCHAR(32) NOT NULL,
    name             TEXT,
    instrument_type  VARCHAR(32),
    currency         VARCHAR(8),
    decimals         SMALLINT,
    opening_hours    JSONB,
    first_seen_at    TIMESTAMPTZ NOT NULL,
    last_seen_at     TIMESTAMPTZ NOT NULL
);

-- Ten-second bars of the bid and the ask, in the columns of price_bar_10s and
-- made by the same rules (src/price_recorder/bars.py). ts is the start of the
-- bucket, updates the quote changes received in it.
CREATE TABLE IF NOT EXISTS capital_bar_10s (
    ts               TIMESTAMPTZ NOT NULL,
    instrument_id    INTEGER NOT NULL,
    bid_open         DOUBLE PRECISION NOT NULL,
    bid_high         DOUBLE PRECISION NOT NULL,
    bid_low          DOUBLE PRECISION NOT NULL,
    bid_close        DOUBLE PRECISION NOT NULL,
    ask_open         DOUBLE PRECISION,
    ask_high         DOUBLE PRECISION,
    ask_low          DOUBLE PRECISION,
    ask_close        DOUBLE PRECISION,
    updates          SMALLINT NOT NULL,
    delayed_minutes  SMALLINT NOT NULL DEFAULT 0,
    PRIMARY KEY (instrument_id, ts)
) PARTITION BY RANGE (ts);

-- One row per ten seconds the feed lived through, as price_recorder_coverage:
-- whether quotes were arriving, and how much it wrote. No row: not recorded.
CREATE TABLE IF NOT EXISTS capital_coverage (
    ts           TIMESTAMPTZ PRIMARY KEY,
    feed_ok      BOOLEAN NOT NULL,
    instruments  SMALLINT NOT NULL,
    bars         SMALLINT NOT NULL
);

-- Capital.com's own candle of each minute, with the volume it gives it
-- (lastTradedVolume): beside the bars, not in them.
CREATE TABLE IF NOT EXISTS capital_minute (
    instrument_id  INTEGER NOT NULL,
    ts             TIMESTAMPTZ NOT NULL,
    bid_open       DOUBLE PRECISION,
    bid_high       DOUBLE PRECISION,
    bid_low        DOUBLE PRECISION,
    bid_close      DOUBLE PRECISION,
    ask_open       DOUBLE PRECISION,
    ask_high       DOUBLE PRECISION,
    ask_low        DOUBLE PRECISION,
    ask_close      DOUBLE PRECISION,
    volume         DOUBLE PRECISION,
    PRIMARY KEY (instrument_id, ts)
);
CREATE INDEX IF NOT EXISTS idx_capital_minute_ts ON capital_minute (ts);

-- What the feed is doing, written again every ten seconds: one row, which the
-- admin reads (its age says whether the feed runs at all).
CREATE TABLE IF NOT EXISTS capital_feed_state (
    id           SMALLINT PRIMARY KEY CHECK (id = 1),
    updated_at   TIMESTAMPTZ NOT NULL,
    started_at   TIMESTAMPTZ NOT NULL,
    version      VARCHAR(32),
    environment  VARCHAR(8),
    state        VARCHAR(32) NOT NULL,
    detail       TEXT,
    figures      JSONB NOT NULL DEFAULT '{}'::jsonb
);
