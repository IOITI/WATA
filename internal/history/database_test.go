package history

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytime"
)

func TestWhatTheServicesRecordedIsReadBack(t *testing.T) {
	place := postgrestest.New(t)
	writer := place.Open(t, nil)
	if err := writer.CreatePriceTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := writer.CreateCapitalTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	october := pytime.NewDate(2026, time.October, 12)
	if err := errors.Join(writer.MakeCapitalMonths(t.Context(), october), writer.MakeRecorderMonths(t.Context(), october)); err != nil {
		t.Fatal(err)
	}
	seen := time.Unix(monday, 0)
	var epics, instruments []int64
	wrote := map[string][]bars.Bar[int64]{}
	for i, decimals := range []*int{new(1), nil} {
		id, err := writer.KeepCapitalInstrument(t.Context(), postgres.CapitalInstrument{Epic: []string{"US100", "GOLD"}[i], Label: "x", Decimals: decimals}, seen)
		if err != nil {
			t.Fatal(err)
		}
		epics = append(epics, id)
	}
	for uic := range int64(2) {
		id, err := writer.KeepRecorderInstrument(t.Context(), postgres.RecorderInstrument{UIC: 900 + uic, AssetType: "WarrantOpenEndKnockOut", Role: "turbo", Index: "us100"}, seen)
		if err != nil {
			t.Fatal(err)
		}
		instruments = append(instruments, id)
	}
	draw := pyrand.New(7)
	price := func(scale float64) bars.OHLC {
		one := func() float64 { return float64(1000+draw.Below(9000)) / scale }
		return bars.OHLC{Open: one(), High: one(), Low: one(), Close: one()}
	}
	none := bars.OHLC{Open: bars.Missing(), High: bars.Missing(), Low: bars.Missing(), Close: bars.Missing()}
	for start := int64(monday); start < monday+3000; start += 10 {
		keep := func(to *bars.Bucket[int64], asset string, bar bars.Bar[int64]) {
			to.Bars, wrote[asset] = append(to.Bars, bar), append(wrote[asset], bar)
		}
		feed, recorder := bars.Bucket[int64]{Start: start, FeedOK: true, Instruments: 2}, bars.Bucket[int64]{Start: start, FeedOK: true, Instruments: 2}
		for i := range 2 {
			if draw.Below(4) > 0 {
				keep(&feed, []string{"capital/US100", "capital/GOLD"}[i], bars.Bar[int64]{Key: epics[i], Start: start, Bid: price(10), Ask: price(10), Updates: draw.Below(40)})
			}
			ask := price(1000)
			if draw.Below(3) == 0 {
				ask = none
			}
			keep(&recorder, fmt.Sprintf("saxo/%d", instruments[i]), bars.Bar[int64]{Key: instruments[i], Start: start, Bid: price(1000), Ask: ask, Updates: draw.Below(3)})
		}
		if err := writer.WriteCapitalBucket(t.Context(), feed); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteRecorderBucket(t.Context(), recorder); err != nil {
			t.Fatal(err)
		}
	}

	c, err := config.Load(filepath.Join("..", "..", "tests", "test_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("postgresql.dsn", place.Address())
	assets, err := Open(c, "capital", t.TempDir(), "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Close()
	read := 0
	for _, one := range []struct {
		provider, key string
		from, until   int64
		refused       string
	}{
		{"capital", "US100", monday, monday + 3000, ""}, {"capital", "US100", monday + 105, monday + 200, ""}, {"capital", "GOLD", monday, monday + 900, ""}, {"capital", "US100", monday + 9000, monday + 9900, ""},
		{"capital", "OIL", monday, monday + 3000, "The Capital.com feed has not recorded OIL"}, {"saxo", "1", monday, monday + 3000, ""}, {"saxo", "2", monday + 10, monday + 500, ""},
		{"saxo", "99", monday, monday + 3000, ""}, {"saxo", "x", monday, monday + 3000, "No Saxo instrument 'x'"},
	} {
		got, err := assets.Bars(t.Context(), one.provider, one.key, one.from, one.until)
		if one.refused != "" {
			if err == nil || err.Error() != one.refused {
				t.Errorf("%+v: %v", one, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", one, err)
			continue
		}
		if decimals := got.Said; (decimals != nil) != (one.key == "US100") || decimals != nil && *decimals != 1 {
			t.Errorf("%+v: %v decimals", one, decimals)
		}
		var found, want []string
		for i := range got.Len() {
			found = append(found, fmt.Sprint(got.Start[i], got.Bid.At(i), got.Ask.At(i), got.Updates[i]))
		}
		for _, bar := range wrote[one.provider+"/"+one.key] {
			if bar.Start >= one.from && bar.Start < one.until {
				want = append(want, fmt.Sprint(bar.Start, bar.Bid, bar.Ask, bar.Updates))
			}
		}
		if !slices.Equal(found, want) {
			t.Errorf("%+v: %.300q, not %.300q", one, found, want)
		}
		read += got.Len()
	}
	if read < 600 {
		t.Errorf("%d bars only", read)
	}
}
