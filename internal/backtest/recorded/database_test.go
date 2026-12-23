package recorded

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pytime"
)

// said is a day's turbos and their bars as text: a missing ask is no number, which equals nothing.
func said(day *Day) string {
	var text strings.Builder
	for one := range day.Turbos {
		symbol := "none"
		if one.Turbo.Symbol != nil {
			symbol = *one.Turbo.Symbol
		}
		fmt.Fprintln(&text, one.Turbo.ID, *one.Turbo.UIC, one.Turbo.AssetType, symbol, one.Turbo.Direction, one.Turbo.Level)
		for _, bar := range one.Bars {
			fmt.Fprintln(&text, " ", bar.At-day.Start, bar.Open, bar.High, bar.Low, bar.Close, bar.AskOpen, bar.AskClose, bar.DelayMinutes)
		}
	}
	return text.String()
}

func TestADayIsReadFromTheRecordersTables(t *testing.T) {
	place := postgrestest.New(t)
	db := place.Open(t, map[string]string{"default_transaction_read_only": "on"})
	writer := place.Open(t, nil)
	if err := writer.CreatePriceTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	const midnight = 1_794_434_400 // 2026-11-12 in Paris
	c := place.Connect(t)
	write := func(sql string, values ...any) {
		t.Helper()
		if _, err := c.Exec(t.Context(), sql, values...); err != nil {
			t.Fatal(err)
		}
	}
	write("CREATE TABLE price_bar_10s_all PARTITION OF price_bar_10s DEFAULT")
	turbos := []struct {
		id                       int
		role, indice             string
		direction, barrier       any
		firstSeen, lastSeen      int64 // seconds after midnight
		symbol, issuer, currency any
		bars                     []int64
		noAsk                    bool
	}{
		{id: 1, role: "turbo", indice: "us100", direction: "Long", barrier: 24000.5, lastSeen: 80_000, symbol: "A", issuer: "I", currency: "EUR", bars: []int64{40, 0, 86_390}},
		{id: 2, role: "turbo", indice: "us100", direction: "long", barrier: 24100.0, firstSeen: 86_399, lastSeen: 86_399, bars: []int64{86_390}, noAsk: true},
		{id: 3, role: "turbo", indice: "us100", direction: "SHORT", barrier: 26000.0, firstSeen: -900_000, lastSeen: -86_400, bars: []int64{10, 20}},
		{id: 4, role: "turbo", indice: "us100", direction: "short", barrier: 26000.0, firstSeen: 86_400, lastSeen: 90_000, bars: []int64{30}},    // named after the day
		{id: 5, role: "turbo", indice: "us100", direction: "short", barrier: 26000.0, firstSeen: -900_000, lastSeen: -86_401, bars: []int64{30}}, // no longer named
		{id: 6, role: "turbo", indice: "dax", direction: "long", barrier: 100.0, lastSeen: 10, bars: []int64{30}},
		{id: 7, role: "turbo", indice: "us100", direction: "long", lastSeen: 10, bars: []int64{30}}, // of no known level
		{id: 8, role: "underlying", indice: "us100", direction: "long", barrier: 1.0, lastSeen: 10, bars: []int64{30}},
		{id: 9, role: "turbo", indice: "us100", barrier: 24000.0, lastSeen: 10, bars: []int64{30}}, // of no known direction
		{id: 10, role: "turbo", indice: "us100", direction: "long", barrier: 24000.0, lastSeen: 10, bars: []int64{-10, 86_400}},
	}
	for _, one := range turbos {
		write(`INSERT INTO price_instrument (id, uic, asset_type, symbol, currency, role, indice, direction, barrier, issuer, first_seen_at, last_seen_at)
			VALUES ($1, $2, 'MiniFuture', $3, $4, $5, $6, $7, $8, $9, to_timestamp($10::bigint), to_timestamp($11::bigint))`,
			one.id, 100+one.id, one.symbol, one.currency, one.role, one.indice, one.direction, one.barrier, one.issuer, midnight+one.firstSeen, midnight+one.lastSeen)
		for _, second := range one.bars {
			var ask any = 5.25
			if one.noAsk {
				ask = nil
			}
			write(`INSERT INTO price_bar_10s (instrument_id, ts, bid_open, bid_high, bid_low, bid_close, ask_open, ask_high, ask_low, ask_close, updates, delayed_minutes)
				VALUES ($1, to_timestamp($2::bigint), 5, 5.3, 4.9, 5.1, $3, $3, $3, $3, 1, $4)`, one.id, midnight+second, ask, second%7)
		}
	}
	read := func() *Day {
		t.Helper()
		day, err := NewDatabase(db).Day(t.Context(), "us100", pytime.NewDate(2026, 11, 12), midnight, midnight+86_400)
		if err != nil {
			t.Fatal(err)
		}
		return day
	}
	day := read()
	// The nearest to its level first, a direction after the other.
	want := `2 102 MiniFuture none long 24100
  86390 5 5.3 4.9 5.1 NaN NaN 3
1 101 MiniFuture A long 24000.5
  0 5 5.3 4.9 5.1 5.25 5.25 0
  40 5 5.3 4.9 5.1 5.25 5.25 5
  86390 5 5.3 4.9 5.1 5.25 5.25 3
3 103 MiniFuture none short 26000
  10 5 5.3 4.9 5.1 5.25 5.25 3
  20 5 5.3 4.9 5.1 5.25 5.25 6
`
	if got := said(day); got != want {
		t.Errorf("the day read:\n%swanted:\n%s", got, want)
	}
	heard := func(day *Day) (found []int64) {
		for at := day.Start; at < day.End; at += Step {
			if day.Listened(at) {
				found = append(found, at-day.Start)
			}
		}
		return found
	}
	if got, want := heard(day), []int64{0, 10, 20, 40, 86_390}; !slices.Equal(got, want) {
		t.Errorf("listened to at %v without a word of the recorder's, wanted the bars' %v", got, want)
	}
	for second, ok := range map[int64]bool{-10: true, 0: false, 10: true, 50: true, 86_400: true} {
		write("INSERT INTO price_recorder_coverage (ts, feed_ok, instruments, bars) VALUES (to_timestamp($1::bigint), $2, 1, 1)", midnight+second, ok)
	}
	if got, want := heard(read()), []int64{10, 50}; !slices.Equal(got, want) {
		t.Errorf("listened to at %v, wanted what the recorder says, %v", got, want)
	}
	write("UPDATE price_recorder_coverage SET feed_ok = false")
	if got := heard(read()); len(got) != 0 {
		t.Errorf("listened to at %v, and the recorder says it heard nothing", got)
	}
	empty, err := NewDatabase(db).Day(t.Context(), "sp500", pytime.NewDate(2026, 11, 12), midnight, midnight+86_400)
	if err != nil || !empty.Empty() {
		t.Errorf("an index without a turbo: %v, %v", empty, err)
	}
}
