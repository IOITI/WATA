-- Instruments whose prices are recorded. Saxo reuses a UIC across asset types,
-- so the two together identify one.
CREATE TABLE IF NOT EXISTS price_instrument (
    id              SERIAL PRIMARY KEY,
    uic             INTEGER NOT NULL,
    asset_type      VARCHAR(40) NOT NULL,
    symbol          VARCHAR(64),
    description     TEXT,
    currency        VARCHAR(8),
    role            VARCHAR(16) NOT NULL,
    indice          VARCHAR(32),
    underlying_uic  INTEGER,
    direction       VARCHAR(8),
    barrier         DOUBLE PRECISION,
    issuer          VARCHAR(32),
    first_seen_at   TIMESTAMPTZ NOT NULL,
    last_seen_at    TIMESTAMPTZ NOT NULL,
    UNIQUE (uic, asset_type)
);

-- Ten-second bars of the bid and the ask. ts is the start of the bucket.
-- updates = 0: the quote did not move in the bucket. No row: not quotable, or
-- not recorded (see price_recorder_coverage).
CREATE TABLE IF NOT EXISTS price_bar_10s (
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

-- The bars of a period across instruments (the research export's day, the
-- Availability page, wataprices export, the lab's reload of a day) are found by
-- their time, which the key does not start with. The bars are written in time
-- order, so a BRIN index on ts reads only the blocks of that period, for 32 kB a
-- month; autosummarize sums a range up once it is full.
CREATE INDEX IF NOT EXISTS idx_price_bar_10s_ts ON price_bar_10s USING brin (ts) WITH (autosummarize = on);

-- One row per bucket the recorder lived through: whether quotes were arriving,
-- and how much it wrote. A bucket with no row here was not recorded at all.
CREATE TABLE IF NOT EXISTS price_recorder_coverage (
    ts           TIMESTAMPTZ PRIMARY KEY,
    feed_ok      BOOLEAN NOT NULL,
    instruments  SMALLINT NOT NULL,
    bars         SMALLINT NOT NULL
);

-- What Saxo counts as traded on an instrument: its total of the day, one row
-- each time it changes (ts is the start of the ten seconds it changed in).
-- Only filled when the recorder is asked to (record_volume), and beside the
-- bars, not in them: a turbo trades a few times a day.
CREATE TABLE IF NOT EXISTS price_volume (
    instrument_id  INTEGER NOT NULL,
    ts             TIMESTAMPTZ NOT NULL,
    day_volume     DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (instrument_id, ts)
);
CREATE INDEX IF NOT EXISTS idx_price_volume_ts ON price_volume (ts);
