package feed

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pytime"
)

// daysStore holds one bar of each day asked of it, the first of them on 2026-10-01.
type daysStore struct{ store }

func (daysStore) MakeCapitalMonths(context.Context, pytime.Date) error { return nil }

func (daysStore) FirstCapitalBar(context.Context, int64) (time.Time, bool, error) {
	return time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), true, nil
}

func (daysStore) CapitalBars(_ context.Context, _ int64, from, _ time.Time) (rows bars.Rows, err error) {
	price := bars.OHLC{Open: 1, High: 1, Low: 1, Close: 1}
	rows.Add(from.Unix()+43_200, price, price, 1)
	return rows, nil
}

func at(t *testing.T, moment string) {
	t.Helper()
	when, err := time.Parse(time.RFC3339, moment)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(when))
}

func upkeeper(folder string, kept int) *recorder {
	settings := capital.Settings{Instruments: []capital.Instrument{{Epic: "US100", Label: "us100"}}, Folder: folder, DayFiles: true, DayFilesKept: kept}
	r := newRecorder(settings, slog.New(slog.DiscardHandler))
	r.store, r.followed["US100"].id = daysStore{}, 1
	r.days = newDayFiles(folder, r.store, slog.New(slog.DiscardHandler))
	return r
}

func dayFilesIn(folder string) (found []string) {
	for _, day := range capital.DaysIn(capital.BarsFolder(folder, "us100")) {
		found = append(found, day.String())
	}
	return found
}

// A day is written once it is safely over: two minutes after its end, for the last rows to be there.
func TestADayFileWaitsTwoMinutesAfterItsDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder := t.TempDir()
		r := upkeeper(folder, 0)
		for _, one := range []struct {
			when string
			want []string
		}{
			{"2026-10-03T00:01:50Z", []string{"2026-10-01"}},
			{"2026-10-03T00:02:00Z", []string{"2026-10-01", "2026-10-02"}},
		} {
			at(t, one.when)
			if err := r.upkeep(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := dayFilesIn(folder); !slices.Equal(got, one.want) {
				t.Errorf("at %s: %v, want %v", one.when, got, one.want)
			}
		}
	})
}

// The day files older than their retention go once a day, and are not written again.
func TestOldDayFilesGoOnceADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder := t.TempDir()
		r := upkeeper(folder, 2)
		old := filepath.Join(capital.BarsFolder(folder, "us100"), "2026-09-01.csv.gz")
		upkeep := func(moment string, want ...string) {
			t.Helper()
			at(t, moment)
			if err := r.upkeep(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := dayFilesIn(folder); !slices.Equal(got, want) {
				t.Errorf("at %s: %v, want %v", moment, got, want)
			}
		}
		upkeep("2026-10-15T08:00:00Z", "2026-10-13", "2026-10-14")
		// One put there by hand stays until tomorrow's removal.
		if err := os.WriteFile(old, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		upkeep("2026-10-15T09:00:00Z", "2026-09-01", "2026-10-13", "2026-10-14")
		upkeep("2026-10-16T08:00:00Z", "2026-10-14", "2026-10-15")
	})
}

// What Capital.com last said of a market is believed for five minutes, then its hours say.
func TestAMarketsStateIsBelievedForAWhile(t *testing.T) {
	said, told := "CLOSED", time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	of := &followed{status: &said, statusAt: told}
	for after, want := range map[time.Duration][2]bool{0: {false, true}, believed: {false, true}, believed + time.Second: {false, false}} {
		if is, known := of.open(told.Add(after)); is != want[0] || known != want[1] {
			t.Errorf("%v after: open %v, known %v", after, is, known)
		}
	}
	if believed != 5*time.Minute {
		t.Errorf("believed for %v", believed)
	}
}

// A closed market is silent: once it opens again, the silence is counted from there and not from before it closed.
func TestASilenceIsNotCountedAcrossAClosedMarket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told []string
		r := newRecorder(capital.Settings{Instruments: []capital.Instrument{{Epic: "US100", Label: "us100"}}, AlertAfter: 5 * time.Minute},
			slog.New(slog.DiscardHandler))
		r.market, r.stream = unrefused{}, func() capital.Status { return capital.Status{} }
		r.scrub = func(text string) string { return text }
		r.tell = func(_ context.Context, text string) error { told = append(told, text); return nil }
		for _, one := range []struct {
			after  time.Duration
			status string
			want   int
		}{
			{0, capital.Tradeable, 0}, {time.Minute, "CLOSED", 0}, {time.Hour, "CLOSED", 0},
			{time.Second, capital.Tradeable, 0}, {5*time.Minute - time.Second, capital.Tradeable, 0}, {time.Second, capital.Tradeable, 1},
		} {
			time.Sleep(one.after)
			of := r.followed["US100"]
			of.status, of.statusAt = &one.status, time.Now()
			r.beHeard(t.Context())
			if len(told) != one.want {
				t.Fatalf("%s, %v later: told %v", one.status, one.after, told)
			}
		}
	})
}

type unrefused struct{ market }

func (unrefused) Refusal() string { return "" }
