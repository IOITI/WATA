package postgres_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func TestTheRecordersTablesBesidePython(t *testing.T) {
	tables := func(db *postgres.DB, ctx context.Context) error {
		return errors.Join(db.CreatePriceTables(ctx), db.CreateCapitalTables(ctx))
	}
	setBeside(t, postgrestest.NewApart, tables, func(b *beside) {
		b.capitalAsset()
		b.capitalWrittenUntil()
		b.firstCapitalBar()
		b.capitalBars()
		b.recordedSince()
		b.recordedBars()
		b.recorderBars()
	}, func(b *beside) {
		oneOf(b,
			b.makeMonths, b.makeMonths, b.makeMonths, b.dropMonths, b.aPartitionOfAnotherName,
			b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket, b.writeBucket,
			b.keepRecorderInstrument, b.keepRecorderInstrument, b.keepVolumes, b.recordedSince, b.recordedBars, b.recordedBars, b.recorderBars, b.recorderBars,
			b.keepCapitalInstrument, b.keepCapitalInstrument, b.keepCapitalMinutes, b.keepCapitalMinutes, b.writeFeedState,
			b.capitalAsset, b.capitalWrittenUntil, b.firstCapitalBar, b.capitalBars, b.capitalBars, b.capitalBars,
		)()
	})
}

// The two recorders, as the calls name them on each side.
type recorder struct {
	manager string
	bars    string // the table of them
	write   func(context.Context, bars.Bucket[int64]) error
	make    func(context.Context, pytime.Date) error
	drop    func(context.Context, pytime.Date, int) ([]string, error)
}

const (
	history = "AsyncDbPriceHistoryManager."
	capital = "AsyncDbCapitalManager."
	engines = "src.ta_engine.source:CapitalTables."
)

func (b *beside) recorder() recorder {
	return oneOf(b,
		recorder{history, "price_bar_10s", b.db.WriteRecorderBucket, b.db.MakeRecorderMonths, b.db.DropRecorderMonths},
		recorder{capital, "capital_bar_10s", b.db.WriteCapitalBucket, b.db.MakeCapitalMonths, b.db.DropCapitalMonths},
	)
}

// aDay is one of this month, or of one of the few before or after it.
func (b *beside) aDay(months int) pytime.Date {
	year, month, _ := pytime.DateOf(time.Now().UTC()).Parts()
	return pytime.NewDate(year, month-time.Month(b.IntN(months)), 1).Add(oneOf(b, 0, 27, b.IntN(28)))
}

// tenSeconds begin on one of those days, at the edges of its month, or where a row of a table does.
func (b *beside) tenSeconds(table string) int64 {
	if rows := b.starts(table); len(rows) > 0 && b.IntN(3) == 0 {
		return rows[b.IntN(len(rows))]
	}
	day := b.aDay(6)
	at := day.At(0, 0, 0, time.UTC).Unix()
	switch year, month, _ := day.Parts(); b.IntN(4) {
	case 0:
		at = pytime.NewDate(year, month, 1).At(0, 0, 0, time.UTC).Unix() - 10*int64(b.IntN(2))
	case 1:
		at += 10 * int64(b.IntN(3))
	default:
		at += 10 * b.Int64N(8640)
	}
	return at
}

// starts are the seconds at which the rows of a table begin.
func (b *beside) starts(table string) []int64 {
	b.t.Helper()
	moments := b.moments(table, "ts")
	starts := make([]int64, len(moments))
	for i, at := range moments {
		starts[i] = at.Unix()
	}
	return starts
}

// window is what is read of a table of bars. An edge of it is the start of one of them half of the time.
func (b *beside) window(table string) (from, until int64) {
	edge := func() int64 {
		if starts := b.starts(table); len(starts) > 0 && b.IntN(2) == 0 {
			return starts[b.IntN(len(starts))]
		}
		return b.tenSeconds(table)
	}
	from, until = edge(), edge()
	return min(from, until), max(from, until)
}

func (b *beside) makeMonths() {
	r, today := b.recorder(), b.aDay(6)
	python := b.asked(r.manager+"ensure_partitions", today)
	if python.refused == "" {
		python.gave = "null" // the names, which nobody reads
	}
	b.same("the months made", b.done(r.make(b.t.Context(), today)), python)
}

func (b *beside) dropMonths() {
	r, today, keep := b.recorder(), b.aDay(1), oneOf(b, 0, -1, 1, 2, 3, 3, 4, 4, 4, 5, 13)
	python := b.asked(r.manager+"drop_partitions_older_than", today, keep)
	dropped, err := r.drop(b.t.Context(), today, keep)
	b.same("the months dropped", b.gave(ordered(dropped), err), b.sorted(python))
}

// ordered are names in order: a catalogue gives them in its own.
func ordered(names []string) []any {
	sorted := []any{}
	for _, name := range slices.Sorted(slices.Values(names)) {
		sorted = append(sorted, name)
	}
	return sorted
}

// sorted puts a list that Python gave in the order of its items' texts.
func (b *beside) sorted(python answer) answer {
	b.t.Helper()
	if python.refused != "" {
		return python
	}
	read, err := pyjson.UnmarshalString(python.gave)
	if err != nil {
		b.t.Fatal(err)
	}
	list := read.([]any)
	slices.SortFunc(list, func(x, y any) int { return cmp.Compare(plainText(x), plainText(y)) })
	return answer{gave: plainText(list)}
}

func plainText(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

// aPartitionOfAnotherName is one made by hand, which no retention takes for a month.
func (b *beside) aPartitionOfAnotherName() {
	table, year := oneOf(b, "price_bar_10s", "capital_bar_10s"), 2010+b.IntN(3)
	name := []string{table + "_before", table + "_yesterday", `"2012m01"`}[year-2010]
	b.both(fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%d-01-01 00:00:00+00') TO ('%[3]d-02-01 00:00:00+00')", name, table, year))
}

// prices are a bar's: an ask is there or not, and now and then a price is not a number.
func (b *beside) prices(partly bool) bars.OHLC {
	one := func() float64 {
		switch {
		case partly && b.IntN(4) == 0:
			return bars.Missing()
		case b.IntN(200) == 0:
			return math.NaN()
		}
		return oneOf(b, b.price(), b.price()*3000, 24817.9)
	}
	return bars.OHLC{Open: one(), High: one(), Low: one(), Close: one()}
}

func missing() bars.OHLC {
	return bars.OHLC{Open: bars.Missing(), High: bars.Missing(), Low: bars.Missing(), Close: bars.Missing()}
}

// inRow are prices as Python gives them to a row.
func inRow(all ...bars.OHLC) []any {
	var row []any
	for _, p := range all {
		for _, price := range []float64{p.Open, p.High, p.Low, p.Close} {
			row = append(row, orNil(price))
		}
	}
	return row
}

func orNil(price float64) any {
	if bars.IsMissing(price) {
		return nil
	}
	return price
}

func (b *beside) writeBucket() {
	r := b.recorder()
	start := b.tenSeconds(r.bars)
	bucket := bars.Bucket[int64]{Start: start, FeedOK: b.IntN(5) > 0, Instruments: b.IntN(500)}
	rows := []any{}
	for id := range int64(b.IntN(5)) {
		bar := bars.Bar[int64]{Key: 1 + id, Start: start, Bid: b.prices(false), Ask: b.prices(false), Updates: oneOf(b, 0, 1, b.IntN(90), 32767, 32768, 70000), DelayedMinutes: oneOf(b, 0, 0, 15, 40000)}
		if b.IntN(4) == 0 {
			bar.Ask = missing()
		}
		bucket.Bars = append(bucket.Bars, bar)
		row := append([]any{time.Unix(start, 0).UTC(), bar.Key}, inRow(bar.Bid, bar.Ask)...)
		rows = append(rows, append(row, min(bar.Updates, 32767), min(bar.DelayedMinutes, 32767))) // as the recorder caps them
	}
	python := b.asked(r.manager+"insert_bars", rows)
	if python.refused == "" {
		python = b.asked(r.manager+"record_coverage", time.Unix(start, 0).UTC(), bucket.FeedOK, bucket.Instruments, len(rows))
	}
	b.same("ten seconds of bars", b.done(r.write(b.t.Context(), bucket)), python)
}

func (b *beside) recorderInstrument() postgres.RecorderInstrument {
	i := postgres.RecorderInstrument{
		UIC: int64(40 + b.IntN(4)), AssetType: oneOf(b, "MiniFuture", "WarrantOpenEndKnockOut", "CfdOnIndex"), Role: "turbo",
		Symbol: orNone(b, 4, oneOf(b, "AB12C:xmil", "", strings.Repeat("é", 64))), Description: orNone(b, 4, oneOf(b, "Turbo Long Nasdaq 100 - 25,000", "é \"x\"")),
		Currency: orNone(b, 4, oneOf(b, "EUR", "USD")), Index: oneOf(b, "us100", "us100", "de40", ""), UnderlyingUIC: orNone(b, 3, int64(b.IntN(1<<31))),
		Direction: oneOf(b, "long", "short", ""), Barrier: orNone(b, 3, b.price()*2000), Issuer: orNone(b, 3, oneOf(b, "BNP", "Vontobel")),
	}
	if b.IntN(4) == 0 {
		i.Role, i.Direction, i.Barrier = "underlying", "", nil
	}
	if b.IntN(30) == 0 {
		i.Symbol = new(strings.Repeat("s", 65))
	}
	return i
}

func instrumentRow(i postgres.RecorderInstrument) *pyjson.Object {
	return pyjson.Obj("uic", i.UIC, "asset_type", i.AssetType, "symbol", i.Symbol, "description", i.Description, "currency", i.Currency,
		"role", i.Role, "indice", null(i.Index), "underlying_uic", i.UnderlyingUIC, "direction", null(i.Direction), "barrier", i.Barrier, "issuer", i.Issuer)
}

func (b *beside) keepRecorderInstrument() {
	i, seen := b.recorderInstrument(), b.recently()
	python := b.asked(history+"upsert_instrument", instrumentRow(i), seen)
	id, err := b.db.KeepRecorderInstrument(b.t.Context(), i, seen)
	b.same("an instrument's id", b.gave(id, err), python)
	if err != nil {
		b.sameIds("price_instrument")
	}
}

func (b *beside) recordedSince() {
	since := time.Unix(b.tenSeconds("price_bar_10s"), 0).UTC()
	if b.IntN(2) == 0 { // the last bar of one of them
		var last *time.Time
		if err := b.rows[0].QueryRow(b.t.Context(), "SELECT max(ts) FROM price_bar_10s WHERE instrument_id = $1", 1+b.IntN(4)).Scan(&last); err != nil {
			b.t.Fatal(err)
		}
		if last != nil {
			since = last.UTC()
		}
	}
	python := b.asked(history+"instruments_recorded_since", since)
	found, err := b.db.InstrumentsRecordedSince(b.t.Context(), since)
	all := []any{}
	for _, i := range found {
		row := pyjson.Obj("id", i.ID)
		for key, value := range instrumentRow(i).All() {
			row.Set(key, value)
		}
		all = append(all, row)
	}
	b.same("the instruments recorded", b.sorted(b.gave(all, err)), b.sorted(python))
}

func (b *beside) keepVolumes() {
	var volumes []postgres.DayVolume
	rows, start := []any{}, b.tenSeconds("price_volume")
	for id := range int64(b.IntN(4)) {
		v := postgres.DayVolume{Instrument: 1 + id, At: start - 10*int64(b.IntN(2)), Total: oneOf(b, 0, 100, b.price()*1000)}
		volumes, rows = append(volumes, v), append(rows, []any{v.Instrument, time.Unix(v.At, 0).UTC(), v.Total})
	}
	b.same("the volumes", b.done(b.db.KeepVolumes(b.t.Context(), volumes)), b.asked(history+"record_volumes", rows))
}

func (b *beside) recordedBars() {
	begins, ends := b.window("price_bar_10s")
	from, until, index := time.Unix(begins, 0).UTC(), time.Unix(ends, 0).UTC(), oneOf(b, "", "us100", "de40", "nothing")
	python := b.asked(history+"bars_page", from, until, postgrestest.By{Object: pyjson.Obj("indice", null(index))})
	all := []any{}
	err := b.db.EachRecordedBar(b.t.Context(), from, until, index, func(one *postgres.RecordedBar) error {
		i, bar := one.Instrument, one.Bar
		row := pyjson.Obj("ts", time.Unix(bar.Start, 0).UTC(), "instrument_id", bar.Key, "uic", i.UIC, "asset_type", i.AssetType, "symbol", i.Symbol,
			"description", i.Description, "role", i.Role, "indice", null(i.Index), "direction", null(i.Direction), "barrier", i.Barrier, "issuer", i.Issuer)
		prices := inRow(bar.Bid, bar.Ask)
		for place, name := range []string{"bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close"} {
			row.Set(name, prices[place])
		}
		all = append(all, row.Set("updates", bar.Updates).Set("delayed_minutes", bar.DelayedMinutes))
		if i.ID != bar.Key || i.Currency != nil || i.UnderlyingUIC != nil {
			b.t.Errorf("a bar's instrument: %+v", i)
		}
		return nil
	})
	b.same("the recorded bars", b.gave(all, err), python)
}

func (b *beside) keepCapitalInstrument() {
	i, seen := postgres.CapitalInstrument{
		Epic: oneOf(b, "US100", "DE40", "EURUSD"), Label: oneOf(b, "us100", "nasdaq", "de40"), Name: orNone(b, 3, oneOf(b, "US Tech 100", "é")),
		Type: orNone(b, 3, "INDICES"), Currency: orNone(b, 3, "USD"), Decimals: orNone(b, 3, b.IntN(11)),
	}, b.recently()
	if b.IntN(3) == 0 {
		i.OpeningHours = oneOf(b, &pyjson.Object{}, pyjson.Obj("mon", []any{"00:00 - 22:00", "23:05 - 00:00"}, "zone", "UTC", "é", 1.0))
	}
	row := pyjson.Obj("epic", i.Epic, "label", i.Label, "name", i.Name, "instrument_type", i.Type, "currency", i.Currency, "decimals", i.Decimals, "opening_hours", i.OpeningHours)
	if b.IntN(4) == 0 { // an instrument quoting before its description could be read
		i, row = postgres.CapitalInstrument{Epic: i.Epic, Label: i.Label}, pyjson.Obj("epic", i.Epic, "label", i.Label)
	}
	python := b.asked(capital+"upsert_instrument", row, seen)
	id, err := b.db.KeepCapitalInstrument(b.t.Context(), i, seen)
	b.same("an instrument of Capital.com's id", b.gave(id, err), python)
}

func (b *beside) keepCapitalMinutes() {
	var minutes []postgres.CapitalMinute
	rows, start := []any{}, b.tenSeconds("capital_minute")/60*60
	for later := range int64(b.IntN(4)) {
		m := postgres.CapitalMinute{Instrument: int64(1 + b.IntN(2)), Start: start + 60*later, Bid: b.prices(true), Ask: b.prices(true), Volume: oneOf(b, bars.Missing(), 0, float64(b.IntN(9000)))}
		minutes = append(minutes, m)
		row := append([]any{m.Instrument, time.Unix(m.Start, 0).UTC()}, inRow(m.Bid, m.Ask)...)
		rows = append(rows, append(row, orNil(m.Volume)))
	}
	b.same("the minutes", b.done(b.db.KeepCapitalMinutes(b.t.Context(), minutes)), b.asked(capital+"upsert_minutes", rows))
}

// figures are what a service says of itself; none, now and then, or one that JSON has no number for, which the server refuses.
func (b *beside) figures() *pyjson.Object {
	if b.IntN(60) == 0 {
		return pyjson.Obj("delay_ms", math.NaN())
	}
	return oneOf(b, nil, &pyjson.Object{}, pyjson.Obj("quotes_per_minute", b.IntN(400), "delay_ms", pyjson.Obj("p50", b.price(), "max", nil), "é", []any{"“x”", true}))
}

func (b *beside) writeFeedState() {
	s := postgres.FeedState{
		UpdatedAt: b.recently(), StartedAt: b.recently(), Version: oneOf(b, "0.114.2", ""), Environment: oneOf(b, "demo", "live", ""),
		State: oneOf(b, "streaming", "market_closed", "database"), Detail: oneOf(b, "Streaming US100", ""), Figures: b.figures(),
	}
	python := b.asked(capital+"write_state", pyjson.Obj("updated_at", s.UpdatedAt, "started_at", s.StartedAt, "version", null(s.Version),
		"environment", null(s.Environment), "state", s.State, "detail", null(s.Detail), "figures", s.Figures))
	b.same("the feed's state", b.done(b.db.WriteFeedState(b.t.Context(), s)), python)
}

func (b *beside) capitalAsset() {
	epic := oneOf(b, "US100", "DE40", "GOLD")
	python := b.asked(engines+"instrument", epic)
	asset, there, err := b.db.CapitalAsset(b.t.Context(), epic)
	var ours any
	if there {
		ours = pyjson.Obj("id", asset.ID, "decimals", asset.Decimals)
	}
	b.same("what the engine needs of an instrument", b.gave(ours, err), python)
}

func (b *beside) capitalWrittenUntil() {
	python := b.asked(engines + "covered_until")
	until, there, err := b.db.CapitalWrittenUntil(b.t.Context())
	var ours any
	if there {
		ours = until
	}
	b.same("until when it is written", b.gave(ours, err), python)
}

func (b *beside) firstCapitalBar() {
	id := int64(1 + b.IntN(5))
	python := b.asked(capital+"first_bar_at", id)
	at, there, err := b.db.FirstCapitalBar(b.t.Context(), id)
	if there == at.IsZero() {
		b.t.Errorf("the first bar is said to be there (%v), at %v", there, at)
	}
	b.same("the first bar", b.gave(at, err), python)
}

// recorderBars reads those of an instrument of Saxo's, as a replay of a script does.
func (b *beside) recorderBars() {
	id := 1 + b.IntN(3)
	from, until := b.window("price_bar_10s")
	found, err := b.db.RecorderBars(b.t.Context(), int64(id), time.Unix(from, 0), time.Unix(until, 0))
	rows := []any{}
	for i, start := range found.Start {
		rows = append(rows, append(append([]any{start}, inRow(found.Bid.At(i), found.Ask.At(i))...), found.Updates[i]))
	}
	b.same("a turbo's bars", b.gave([]any{rows, nil}, err), b.asked("src.ta_engine.replay:AssetRows.rows", "saxo", strconv.Itoa(id), from, until))
}

// capitalBars reads those of an instrument as the engine does, then as the day files do: ours are the same call.
func (b *beside) capitalBars() {
	id := int64(1 + b.IntN(3))
	from, until := b.window("capital_bar_10s")
	found, err := b.db.CapitalBars(b.t.Context(), id, time.Unix(from, 0), time.Unix(until, 0))
	engine, dayFile := []any{}, []any{}
	for i, start := range found.Start {
		row := append(inRow(found.Bid.At(i), found.Ask.At(i)), found.Updates[i])
		engine = append(engine, append([]any{start}, row...))
		dayFile = append(dayFile, append([]any{time.Unix(start, 0).UTC()}, row...))
	}
	b.same("the engine's bars", b.gave(engine, err), b.asked(engines+"rows", id, from, until))
	b.same("the bars of a day file", b.gave(dayFile, err), b.asked(capital+"bars_between", id, time.Unix(from, 0).UTC(), time.Unix(until, 0).UTC()))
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

	full, read := errors.New("no room left"), 0
	if err := db.EachRecordedBar(t.Context(), from, from.AddDate(0, 0, 7), "", func(*postgres.RecordedBar) error {
		read++
		return full
	}); !errors.Is(err, full) || read != 1 {
		t.Errorf("after %d bars: %v", read, err)
	}
}
