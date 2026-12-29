package postgres_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func missing() bars.OHLC {
	return bars.OHLC{Open: bars.Missing(), High: bars.Missing(), Low: bars.Missing(), Close: bars.Missing()}
}

// of is a bar's prices, each a little over the one before.
func of(price float64) bars.OHLC {
	return bars.OHLC{Open: price, High: price + 3, Low: price - 1, Close: price + 2}
}

// The two recorders keep their bars in tables of their own, the same way.
func TestTheBarsOfARecorderAreReadBack(t *testing.T) {
	for name, recorder := range map[string]struct {
		table, coverage, beside, volume string
		write                           func(*postgres.DB, context.Context, bars.Bucket[int64]) error
		read                            func(*postgres.DB, context.Context, int64, time.Time, time.Time) (bars.Rows, error)
		months                          func(*postgres.DB, context.Context, pytime.Date) error
		drop                            func(*postgres.DB, context.Context, pytime.Date, int) ([]string, error)
	}{
		"Saxo's":        {"price_bar_10s", "price_recorder_coverage", "price_volume", "day_volume", (*postgres.DB).WriteRecorderBucket, (*postgres.DB).RecorderBars, (*postgres.DB).MakeRecorderMonths, (*postgres.DB).DropRecorderMonths},
		"Capital.com's": {"capital_bar_10s", "capital_coverage", "capital_minute", "volume", (*postgres.DB).WriteCapitalBucket, (*postgres.DB).CapitalBars, (*postgres.DB).MakeCapitalMonths, (*postgres.DB).DropCapitalMonths},
	} {
		t.Run(name, func(t *testing.T) {
			// The months are found by their tables' name, in whichever schema.
			db, rows := openedIn(t, postgrestest.NewApart(t), (*postgres.DB).CreatePriceTables, (*postgres.DB).CreateCapitalTables)
			ctx, december := t.Context(), pytime.NewDate(2026, time.December, 18)
			partitions := func(want ...string) {
				t.Helper()
				made := texts(t, rows, "SELECT c.relname || ' ' || pg_get_expr(c.relpartbound, c.oid) FROM pg_class c JOIN pg_inherits i ON i.inhrelid = c.oid "+
					"WHERE i.inhparent = $1::text::regclass ORDER BY 1", recorder.table)
				if !slices.Equal(made, want) {
					t.Errorf("the months are %q, and not %q", made, want)
				}
			}
			done(t, recorder.months(db, ctx, december), recorder.months(db, ctx, december))
			last, first := recorder.table+"_y2026m12 FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00')", recorder.table+"_y2027m01 FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00')"
			partitions(last, first)

			ends := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
			bucket := func(at time.Time, feedOK bool, all ...bars.Bar[int64]) {
				t.Helper()
				for i := range all {
					all[i].Start = at.Unix()
				}
				done(t, recorder.write(db, ctx, bars.Bucket[int64]{Start: at.Unix(), FeedOK: feedOK, Instruments: 7, Bars: all}))
			}
			bucket(ends, true, bars.Bar[int64]{Key: 1, Bid: of(30), Ask: missing(), Updates: 1})
			bucket(ends.Add(-10*time.Second), true, bars.Bar[int64]{Key: 1, Bid: of(20), Ask: of(21), Updates: 70_000, DelayedMinutes: 40_000}, bars.Bar[int64]{Key: 2, Bid: of(50), Ask: of(51), Updates: 5, DelayedMinutes: 15})
			bucket(ends.Add(-10*time.Second), false, bars.Bar[int64]{Key: 1, Bid: of(99), Ask: of(99)}) // written again: nothing changes
			bucket(ends.Add(-20*time.Second), false)
			holds(t, rows, recorder.coverage, `{"ts": "2026-12-31T23:59:40Z", "bars": 0, "feed_ok": false, "instruments": 7}`, `{"ts": "2026-12-31T23:59:50Z", "bars": 2, "feed_ok": true, "instruments": 7}`,
				`{"ts": "2027-01-01T00:00:00Z", "bars": 1, "feed_ok": true, "instruments": 7}`)
			holds(t, rows, recorder.table,
				`{"ts": "2026-12-31T23:59:50Z", "ask_low": 20, "bid_low": 19, "updates": 32767, "ask_high": 24, "ask_open": 21, "bid_high": 23, "bid_open": 20, "ask_close": 23, "bid_close": 22, "instrument_id": 1, "delayed_minutes": 32767}`,
				`{"ts": "2026-12-31T23:59:50Z", "ask_low": 50, "bid_low": 49, "updates": 5, "ask_high": 54, "ask_open": 51, "bid_high": 53, "bid_open": 50, "ask_close": 53, "bid_close": 52, "instrument_id": 2, "delayed_minutes": 15}`,
				`{"ts": "2027-01-01T00:00:00Z", "bid_low": 29, "updates": 1, "bid_high": 33, "bid_open": 30, "bid_close": 32, "instrument_id": 1, "delayed_minutes": 0}`)

			for _, asked := range []struct {
				from, until int
				want        []int64
			}{{-10, 10, []int64{-10, 0}}, {-10, 0, []int64{-10}}, {-9, 10, []int64{0}}, {10, 90, nil}} {
				found, err := recorder.read(db, ctx, 1, ends.Add(time.Duration(asked.from)*time.Second), ends.Add(time.Duration(asked.until)*time.Second))
				if err != nil || found.Len() != len(asked.want) {
					t.Errorf("from %d until %d: %+v, %v", asked.from, asked.until, found, err)
					continue
				}
				for i, at := range asked.want {
					bid, ask, updates := of(20), of(21), int64(32767)
					if at == 0 {
						bid, ask, updates = of(30), missing(), 1
					}
					if found.Start[i] != ends.Unix()+at || found.Bid.At(i) != bid || !bars.IsMissing(ask.Low) && found.Ask.At(i) != ask || bars.IsMissing(ask.Low) != bars.IsMissing(found.Ask.At(i).Low) || found.Updates[i] != updates {
						t.Errorf("from %d until %d: %+v", asked.from, asked.until, found)
					}
				}
			}

			// The months that ended go with what is kept beside them; a partition made by hand is no month.
			write(t, rows, "CREATE TABLE before PARTITION OF "+recorder.table+" FOR VALUES FROM ('2010-01-01 00:00:00+00') TO ('2011-01-01 00:00:00+00')")
			write(t, rows, "INSERT INTO "+recorder.beside+" (instrument_id, ts, "+recorder.volume+") VALUES (1, '2026-12-31T23:59:00Z', 5), (1, '2027-01-01T00:00:00Z', 6)")
			drops := func(today pytime.Date, keep int, want ...string) {
				t.Helper()
				dropped, err := recorder.drop(db, ctx, today, keep)
				if err != nil || !slices.Equal(dropped, want) {
					t.Errorf("keeping %d months on %s, %q go: %v", keep, today, dropped, err)
				}
			}
			drops(pytime.NewDate(2028, time.June, 1), 0)
			drops(pytime.NewDate(2028, time.June, 1), -1)
			drops(pytime.NewDate(2027, time.March, 1), 3)
			drops(pytime.NewDate(2027, time.March, 1), 2, recorder.table+"_y2026m12")
			partitions("before FOR VALUES FROM ('2010-01-01 00:00:00+00') TO ('2011-01-01 00:00:00+00')", first)
			for _, table := range []string{recorder.coverage, recorder.beside} {
				if left := texts(t, rows, "SELECT to_char(ts, 'YYYY-MM-DD HH24:MI:SS') FROM "+table); !slices.Equal(left, []string{"2027-01-01 00:00:00"}) {
					t.Errorf("%s: %q are left", table, left)
				}
			}
		})
	}
}

func TestAnInstrumentKeepsWhatIsNotSaidAgain(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreatePriceTables, (*postgres.DB).CreateCapitalTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	done(t, db.MakeRecorderMonths(ctx, pytime.DateOf(at)))
	turbo := func(i postgres.RecorderInstrument, seen time.Time) int64 {
		t.Helper()
		id, err := db.KeepRecorderInstrument(ctx, i, seen)
		done(t, err)
		return id
	}
	whole := postgres.RecorderInstrument{
		UIC: 41, AssetType: "MiniFuture", Role: "turbo", Symbol: new("AB12C:xmil"), Description: new("A turbo é"), Currency: new("EUR"), Index: "us100", UnderlyingUIC: new(int64(7)), Direction: "long",
		Barrier: new(24000.5), Issuer: new("An issuer"),
	}
	id := turbo(whole, at)
	if other := turbo(postgres.RecorderInstrument{UIC: 41, AssetType: "CfdOnIndex", Role: "underlying"}, at); other == id {
		t.Error("two types of one UIC are one instrument")
	}
	if again := turbo(postgres.RecorderInstrument{UIC: 41, AssetType: "MiniFuture", Role: "underlying"}, at.Add(time.Hour)); again != id {
		t.Errorf("an instrument named again has the id %d, and not %d", again, id)
	}
	write(t, rows, "UPDATE price_instrument SET id = CASE asset_type WHEN 'MiniFuture' THEN 1 ELSE 2 END + 1000")
	holds(t, rows, "price_instrument",
		`{"id": 1001, "uic": 41, "role": "underlying", "indice": "us100", "issuer": "An issuer", "symbol": "AB12C:xmil", "barrier": 24000.5, "currency": "EUR", "direction": "long", "asset_type": "MiniFuture", `+
			`"description": "A turbo é", "last_seen_at": "2026-11-18T15:10:00Z", "first_seen_at": "2026-11-18T14:10:00Z", "underlying_uic": 7}`,
		`{"id": 1002, "uic": 41, "role": "underlying", "asset_type": "CfdOnIndex", "last_seen_at": "2026-11-18T14:10:00Z", "first_seen_at": "2026-11-18T14:10:00Z"}`)

	since := func(at time.Time, want string) {
		t.Helper()
		found, err := db.InstrumentsRecordedSince(ctx, at)
		gives(t, "the instruments recorded since", found, err, want)
	}
	since(at, "[]")
	done(t, db.WriteRecorderBucket(ctx, bars.Bucket[int64]{Start: at.Unix(), FeedOK: true, Bars: []bars.Bar[int64]{{Key: 1001, Start: at.Unix(), Bid: of(5), Ask: of(6)}}}))
	since(at, `[{"ID":1001,"UIC":41,"AssetType":"MiniFuture","Role":"underlying","Symbol":"AB12C:xmil","Description":"A turbo é","Currency":"EUR","Index":"us100","UnderlyingUIC":7,"Direction":"long",`+
		`"Barrier":24000.5,"Issuer":"An issuer"}]`)
	since(at.Add(time.Second), "[]")

	epic := func(i postgres.CapitalInstrument, seen time.Time) {
		t.Helper()
		_, err := db.KeepCapitalInstrument(ctx, i, seen)
		done(t, err)
	}
	asset := func(there bool, want string) {
		t.Helper()
		found, is, err := db.CapitalAsset(ctx, "US100")
		if found.ID = 0; is != there {
			t.Errorf("an asset is there: %t", is)
		}
		gives(t, "what is read of an asset", found, err, want)
	}
	asset(false, `{"ID":0,"Decimals":null}`)
	epic(postgres.CapitalInstrument{Epic: "US100", Label: "nasdaq"}, at) // quoting before it could be described
	asset(true, `{"ID":0,"Decimals":null}`)
	epic(postgres.CapitalInstrument{Epic: "US100", Label: "us100", Name: new("US Tech 100"), Type: new("INDICES"), Currency: new("USD"), Decimals: new(1), OpeningHours: pyjson.Obj("mon", []any{"00:00 - 22:00"}, "zone", "UTC")}, at)
	epic(postgres.CapitalInstrument{Epic: "US100", Label: "us100"}, at.Add(time.Hour))
	asset(true, `{"ID":0,"Decimals":1}`)
	write(t, rows, "UPDATE capital_instrument SET id = 1000")
	holds(t, rows, "capital_instrument", `{"id": 1000, "epic": "US100", "name": "US Tech 100", "label": "us100", "currency": "USD", "decimals": 1, "last_seen_at": "2026-11-18T15:10:00Z", `+
		`"first_seen_at": "2026-11-18T14:10:00Z", "opening_hours": {"mon": ["00:00 - 22:00"], "zone": "UTC"}, "instrument_type": "INDICES"}`)
}

func TestWhatIsKeptBesideTheBars(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreatePriceTables, (*postgres.DB).CreateCapitalTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	done(t, db.MakeCapitalMonths(ctx, pytime.DateOf(at)))

	done(t, db.KeepVolumes(ctx, nil), db.KeepVolumes(ctx, []postgres.DayVolume{{Instrument: 1, At: at.Unix(), Total: 100}, {Instrument: 2, At: at.Unix(), Total: 7.5}}),
		db.KeepVolumes(ctx, []postgres.DayVolume{{Instrument: 1, At: at.Unix(), Total: 140}, {Instrument: 1, At: at.Unix() + 10, Total: 150}}))
	holds(t, rows, "price_volume", `{"ts": "2026-11-18T14:10:00Z", "day_volume": 140, "instrument_id": 1}`, `{"ts": "2026-11-18T14:10:00Z", "day_volume": 7.5, "instrument_id": 2}`,
		`{"ts": "2026-11-18T14:10:10Z", "day_volume": 150, "instrument_id": 1}`)

	minute := postgres.CapitalMinute{Instrument: 1, Start: at.Unix(), Bid: of(5), Ask: missing(), Volume: bars.Missing()}
	whole := minute
	whole.Bid, whole.Ask, whole.Volume = of(10), of(20), 900
	next := minute
	next.Start += 60
	done(t, db.KeepCapitalMinutes(ctx, nil), db.KeepCapitalMinutes(ctx, []postgres.CapitalMinute{minute, next}), db.KeepCapitalMinutes(ctx, []postgres.CapitalMinute{whole}))
	holds(t, rows, "capital_minute", `{"ts": "2026-11-18T14:11:00Z", "bid_low": 4, "bid_high": 8, "bid_open": 5, "bid_close": 7, "instrument_id": 1}`,
		`{"ts": "2026-11-18T14:10:00Z", "volume": 900, "ask_low": 19, "bid_low": 9, "ask_high": 23, "ask_open": 20, "bid_high": 13, "bid_open": 10, "ask_close": 22, "bid_close": 12, "instrument_id": 1}`)

	written := func(until int64, there bool) {
		t.Helper()
		if got, is, err := db.CapitalWrittenUntil(ctx); err != nil || got != until || is != there {
			t.Errorf("written until %d, there %t: %v", got, is, err)
		}
	}
	first := func(want time.Time) {
		t.Helper()
		if got, is, err := db.FirstCapitalBar(ctx, 1); err != nil || !got.Equal(want) || is == want.IsZero() {
			t.Errorf("the first bar is at %v, there %t: %v", got, is, err)
		}
	}
	written(0, false)
	first(time.Time{})
	for _, later := range []int64{10, 0} {
		done(t, db.WriteCapitalBucket(ctx, bars.Bucket[int64]{Start: at.Unix() + later, FeedOK: true, Bars: []bars.Bar[int64]{{Key: 1, Start: at.Unix() + later, Bid: of(5), Ask: of(6)}}}))
	}
	done(t, db.WriteCapitalBucket(ctx, bars.Bucket[int64]{Start: at.Unix() - 10, Bars: []bars.Bar[int64]{{Key: 2, Start: at.Unix() - 10, Bid: of(5), Ask: of(6)}}}))
	written(at.Unix()+20, true)
	first(at)

	done(t, db.WriteFeedState(ctx, postgres.FeedState{UpdatedAt: at, StartedAt: at, Version: "1.4.0", Environment: "demo", State: "streaming", Detail: "Streaming US100", Figures: pyjson.Obj("quotes", 3)}))
	holds(t, rows, "capital_feed_state", `{"id": 1, "state": "streaming", "detail": "Streaming US100", "figures": {"quotes": 3}, "version": "1.4.0", "started_at": "2026-11-18T14:10:00Z", "updated_at": "2026-11-18T14:10:00Z", "environment": "demo"}`)
	done(t, db.WriteFeedState(ctx, postgres.FeedState{UpdatedAt: at.Add(time.Minute), StartedAt: at.Add(time.Second), State: "database"}))
	holds(t, rows, "capital_feed_state", `{"id": 1, "state": "database", "figures": {}, "started_at": "2026-11-18T14:10:01Z", "updated_at": "2026-11-18T14:11:00Z"}`)
}

// What a day of a backtest is made of: the turbos the recorder named about it, the bars of every one, and whether it listened.
func TestADayOfTheRecorderIsRead(t *testing.T) {
	database := postgrestest.New(t)
	db, _ := openedIn(t, database, (*postgres.DB).CreatePriceTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	done(t, db.MakeRecorderMonths(ctx, pytime.DateOf(at)))
	names := func(uic int64, change func(*postgres.RecorderInstrument), seen ...time.Duration) {
		t.Helper()
		turbo := postgres.RecorderInstrument{UIC: uic, AssetType: "MiniFuture", Role: "turbo", Symbol: new("AB12C:xmil"), Description: new("é"), Currency: new("EUR"), Index: "us100", Direction: "short", Barrier: new(1.5), Issuer: new("An issuer")}
		change(&turbo)
		for _, one := range seen {
			_, err := db.KeepRecorderInstrument(ctx, turbo, at.Add(one))
			done(t, err)
		}
	}
	as := func(*postgres.RecorderInstrument) {}
	names(1, as, -time.Hour)
	names(2, as, -time.Hour, -time.Second)
	names(3, func(i *postgres.RecorderInstrument) { i.Direction, i.Symbol = "", nil }, 24*time.Hour-time.Second, 48*time.Hour)
	names(4, as, 24*time.Hour) // first seen as it ends
	names(5, func(i *postgres.RecorderInstrument) { i.Barrier = nil }, time.Hour)
	names(6, func(i *postgres.RecorderInstrument) { i.Index = "de40" }, time.Hour)
	names(7, func(i *postgres.RecorderInstrument) { i.Role = "underlying" }, time.Hour)
	names(1, as, 0) // last seen as the day begins; and the last one written, though the first one known
	turbos, err := db.RecordedTurbos(ctx, "us100", at, at.AddDate(0, 0, 1))
	if err == nil && len(turbos) == 2 {
		turbos[0].ID, turbos[1].ID = 0, 0
	}
	gives(t, "the turbos of a day", turbos, err, `[{"ID":0,"UIC":1,"AssetType":"MiniFuture","Symbol":"AB12C:xmil","Description":"é","Currency":"EUR","Issuer":"An issuer","Direction":"short","Level":1.5},`+
		`{"ID":0,"UIC":3,"AssetType":"MiniFuture","Symbol":null,"Description":"é","Currency":"EUR","Issuer":"An issuer","Direction":"","Level":1.5}]`)

	for _, seconds := range []int64{-10, 10, 0, 20} { // a recorder that was late once
		bar := bars.Bar[int64]{Key: 9, Start: at.Unix() + seconds, Bid: of(5), Ask: of(6), DelayedMinutes: 15}
		if seconds == 10 {
			bar.Ask = missing()
		}
		done(t, db.WriteRecorderBucket(ctx, bars.Bucket[int64]{Start: bar.Start, FeedOK: seconds != 10, Bars: []bars.Bar[int64]{bar}}))
	}
	until, seconds := at.Add(20*time.Second), []int64{}
	// By the table alone, which has them as they were written.
	if read, err := database.Open(t, map[string]string{"enable_indexscan": "off", "enable_bitmapscan": "off"}).RecorderBars(ctx, 9, at, until); err != nil || !slices.Equal(read.Start, []int64{at.Unix(), at.Unix() + 10}) {
		t.Errorf("the bars of one: %+v, %v", read, err)
	}
	done(t, db.EachPriceBar(ctx, at, until, func(bar *postgres.PriceBar) {
		seconds = append(seconds, bar.At-at.Unix())
		if bar.Instrument != 9 || bar.BidOpen != 5 || bar.BidHigh != 8 || bar.BidLow != 4 || bar.BidClose != 7 || bar.DelayMinutes != 15 || bar.At == at.Unix() && (bar.AskOpen != 6 || bar.AskClose != 8) ||
			math.IsNaN(bar.AskOpen) != (bar.At == at.Unix()+10) {
			t.Errorf("a bar read: %+v", bar)
		}
	}))
	if slices.Sort(seconds); !slices.Equal(seconds, []int64{0, 10}) {
		t.Errorf("the bars read are at %d", seconds)
	}
	listened, err := db.RecorderListened(ctx, at, until)
	slices.SortFunc(listened, func(a, b postgres.Listened) int { return cmp.Compare(a.At, b.At) })
	if err != nil || len(listened) != 2 || listened[0] != (postgres.Listened{At: at.Unix(), FeedOK: true}) || listened[1] != (postgres.Listened{At: at.Unix() + 10}) {
		t.Errorf("the recorder listened: %+v, %v", listened, err)
	}
}

// More bars than a page holds, and a page that ends between two instruments of the same ten seconds.
func TestEveryRecordedBarIsReadOnce(t *testing.T) {
	made := postgrestest.New(t)
	db, c := made.Open(t, nil), made.Connect(t)
	from := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	if err := errors.Join(db.CreatePriceTables(t.Context()), db.MakeRecorderMonths(t.Context(), pytime.DateOf(from))); err != nil {
		t.Fatal(err)
	}
	for uic := range int64(4) {
		index := []string{"us100", "us100", "us100", "de40"}[uic]
		if _, err := db.KeepRecorderInstrument(t.Context(), postgres.RecorderInstrument{UIC: uic, AssetType: "MiniFuture", Role: "turbo", Index: index}, from); err != nil {
			t.Fatal(err)
		}
	}
	const each = 7000
	if _, err := c.Exec(t.Context(), `INSERT INTO price_bar_10s (ts, instrument_id, bid_open, bid_high, bid_low, bid_close, updates)
		SELECT $1::timestamptz + 10 * n * interval '1 second', i, n, n, n, n, n % 7 FROM generate_series(0, $2::int - 1) n, generate_series(1, 4) i`, from, each); err != nil {
		t.Fatal(err)
	}
	read, last := 0, bars.Bar[int64]{}
	err := db.EachRecordedBar(t.Context(), from, from.AddDate(0, 0, 7), "us100", func(one *postgres.RecordedBar) error {
		if want := from.Unix() + 10*int64(read/3); one.Bar.Start != want || one.Bar.Key != int64(1+read%3) || one.Bar.Bid.Close != float64(read/3) {
			t.Fatalf("bar %d is %+v, after %+v", read, one.Bar, last)
		}
		read, last = read+1, one.Bar
		return nil
	})
	if err != nil || read != 3*each {
		t.Errorf("%d bars, %v", read, err)
	}
	read = 0
	if err := db.EachRecordedBar(t.Context(), from.Add(10*time.Second), from.Add(30*time.Second), "", func(*postgres.RecordedBar) error { read++; return nil }); err != nil || read != 2*4 {
		t.Errorf("%d bars of twenty seconds of every index, %v", read, err)
	}

	whole := postgres.RecorderInstrument{UIC: 9, AssetType: "MiniFuture", Role: "turbo", Symbol: new("AB12C:xmil"), Description: new("é"), Index: "alone", Direction: "short", Barrier: new(1.5), Issuer: new("An issuer")}
	id, err := db.KeepRecorderInstrument(t.Context(), whole, from)
	if err != nil {
		t.Fatal(err)
	}
	one := bars.Bar[int64]{Key: id, Start: from.Unix() + 20, Bid: of(5), Ask: of(6), Updates: 7, DelayedMinutes: 15}
	if err := db.WriteRecorderBucket(t.Context(), bars.Bucket[int64]{Start: one.Start, Bars: []bars.Bar[int64]{one}}); err != nil {
		t.Fatal(err)
	}
	if err := db.EachRecordedBar(t.Context(), from, from.AddDate(0, 0, 7), "alone", func(read *postgres.RecordedBar) error {
		if whole.ID = id; read.Bar != one {
			t.Errorf("the bar is %+v, and not %+v", read.Bar, one)
		}
		got, err := json.Marshal(read.Instrument)
		want, _ := json.Marshal(whole)
		if err != nil || string(got) != string(want) {
			t.Errorf("its instrument is %s, and not %s: %v", got, want, err)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}

	full, read := errors.New("no room left"), 0
	if err := db.EachRecordedBar(t.Context(), from, from.AddDate(0, 0, 7), "", func(*postgres.RecordedBar) error {
		read++
		return full
	}); !errors.Is(err, full) || read != 1 {
		t.Errorf("after %d bars: %v", read, err)
	}
}
