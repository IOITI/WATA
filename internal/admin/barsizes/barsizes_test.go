package barsizes

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
)

func rangeOf(ticks int) pine.Bars { return pine.Bars{Kind: pine.RangeBars, Ticks: ticks} }

func timeOf(timeframe string) pine.Bars { return pine.Bars{Kind: pine.TimeBars, Timeframe: timeframe} }

func labels(sizes []pine.Bars) []string {
	found := make([]string, len(sizes))
	for i, size := range sizes {
		found[i] = size.Label()
	}
	return found
}

func TestTheSizesOffered(t *testing.T) {
	for _, one := range []struct {
		own  pine.Bars
		want string
	}{
		{rangeOf(60), "R30 R45 R90 R120"},
		{rangeOf(25), "R13 R19 R38 R50"},
		{rangeOf(1), "R2"},
		{timeOf("1"), "30S 50S 90S 2"}, // three quarters of a minute is no whole number of ten seconds
		{timeOf("10S"), "20S"},
		{timeOf("1440"), "720 1080"},
	} {
		if got := strings.Join(labels(Offered(one.own)), " "); got != one.want {
			t.Errorf("beside %s: %s, not %s", one.own.Label(), got, one.want)
		}
	}
}

func TestSizesAreReadOnceEach(t *testing.T) {
	found, err := Read([]string{"R30", " r30", "45S", "60S", "1"})
	if err != nil || !slices.Equal(labels(found), []string{"R30", "45S", "1"}) {
		t.Errorf("%v, %v", labels(found), err)
	}
	for _, wrong := range []string{"", "R0", "thirty", "7S"} {
		if _, err := Read([]string{wrong}); !refuse.Is(err, refuse.Invalid) && err == nil {
			t.Errorf("%q is read", wrong)
		}
	}
}

// recorded are made-up prices of one asset, in ten-second rows.
type recorded struct{ bars.Rows }

func (r recorded) Bars(_ context.Context, _, _ string, start, end int64) (history.Recording, error) {
	return history.Recording{Rows: r.Slice(r.From(start), r.From(end)), Said: new(1)}, nil
}

func (r *recorded) row(at int64, open, high, low, last float64) {
	ask := func(price float64) float64 { return price + 1 }
	r.Add(at, bars.OHLC{Open: open, High: high, Low: low, Close: last}, bars.OHLC{Open: ask(open), High: ask(high), Low: ask(low), Close: ask(last)}, 1)
}

// A day of the engine that begins at 20:00 UTC, on 2 November 2026.
var begin = time.Date(2026, 11, 2, 20, 0, 0, 0, time.UTC).Unix()

func aDay(back int) replay.Span {
	return replay.Span{Start: begin - int64(back)*daySeconds, End: begin - int64(back-1)*daySeconds}
}

func ofUS100(days ...replay.Span) asked {
	return asked{asset: pine.Asset{Provider: "capital", Key: "US100"}, side: bars.BidSide, days: days}
}

// Three ranges of a point end in one row of ten seconds and one in another: three bars of the four are under the data.
func TestBarsThatEndInOneRowAreCounted(t *testing.T) {
	prices := recorded{}
	at := begin
	for _, row := range [][4]float64{
		{100, 100.5, 100, 100.5},
		{100.5, 103.2, 100.5, 103.2}, // past 101, 102 and 103
		{103.2, 103.5, 103.2, 103.5},
		{103.5, 104.2, 103.5, 104.2}, // past 104
	} {
		prices.row(at, row[0], row[1], row[2], row[3])
		at += bars.Seconds
	}
	counts, err := ofUS100(aDay(0)).counts(t.Context(), prices, "", []pine.Bars{rangeOf(10), rangeOf(30)})
	if err != nil {
		t.Fatal(err)
	}
	small, large := counts[0], counts[1]
	if small.Shared == nil || small.Sessions != 1 {
		t.Fatalf("%+v", small)
	}
	if text := string(pyjson.MustMarshal(small.Object(), pyjson.Style{})); *small.Shared <= resolved || !strings.Contains(text, `"under_data": true`) {
		t.Errorf("%s: under the data's resolution", text)
	}
	if text := string(pyjson.MustMarshal(large.Object(), pyjson.Style{})); !strings.Contains(text, `"under_data": false`) {
		t.Errorf("%s: above it", text)
	}
	if small.ADay <= large.ADay {
		t.Errorf("%v bars of a point, %v of three", small.ADay, large.ADay)
	}
	if small.Wait != nil {
		t.Errorf("a wait of %v without a quote", *small.Wait)
	}
}

// The bars are counted on the last ten sessions that something was recorded on, and those before them are not read.
func TestOnlyTheLastSessionsAreCounted(t *testing.T) {
	prices, days := recorded{}, []replay.Span{}
	for back := 20; back >= 0; back-- {
		day := aDay(back)
		days = append(days, day)
		if back%7 < 2 {
			continue // nothing was recorded
		}
		price := 100 + float64(back%2)
		prices.row(day.Start, price, price, price, price)
		prices.row(day.Start+60, price, price+2.5, price, price+2.5)
	}
	counts, err := ofUS100(days...).counts(t.Context(), prices, "", []pine.Bars{timeOf("1")})
	if err != nil {
		t.Fatal(err)
	}
	if counts[0].Sessions != countedDays || counts[0].ADay != 2 {
		t.Errorf("%+v", counts[0])
	}
}

// More bars than a script is given in a day is refused before any run, in the words a run would fail with.
func TestASizeWithTooManyBarsIsRefused(t *testing.T) {
	prices := recorded{}
	for i := range int64(5000) {
		prices.row(begin+i*bars.Seconds, 100, 101, 100, 100+float64(i%2))
	}
	counts, err := ofUS100(aDay(0)).counts(t.Context(), prices, "", []pine.Bars{rangeOf(1), rangeOf(100)})
	if err != nil {
		t.Fatal(err)
	}
	_, direct := replay.Build(pine.Asset{Provider: "capital", Key: "US100"}, bars.BidSide, rangeOf(1), history.Recording{Rows: prices.Rows, Said: new(1)}, aDay(0).End)
	if large, is := errors.AsType[*replay.TooLarge](direct); !is || counts[0].Refused != large.Why {
		t.Errorf("%q, where a run says %v", counts[0].Refused, direct)
	}
	if counts[1].Refused != "" {
		t.Errorf("a range of ten points is refused: %s", counts[1].Refused)
	}
}

// Where the quotes were kept, a bar's wait is from the quote that went past its range to the end of its ten seconds.
func TestTheWaitForTheEndOfTheRow(t *testing.T) {
	prices := recorded{}
	prices.row(begin, 100, 100.4, 100, 100.4)
	prices.row(begin+10, 100.4, 101.3, 100.4, 101.3)
	prices.row(begin+20, 101.3, 101.3, 101.3, 101.3)
	folder := t.TempDir()
	write := func(day string, quotes ...string) {
		file, err := os.Create(filepath.Join(folder, day+".csv.gz"))
		if err != nil {
			t.Fatal(err)
		}
		out := gzip.NewWriter(file)
		fmt.Fprint(out, "rx_ms,t_ms,bid,ask\n"+strings.Join(quotes, "\n")+"\n")
		if err := errors.Join(out.Close(), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	quote := func(after float64, bid float64) string {
		at := begin*1000 + int64(after*1000)
		return fmt.Sprintf("%d,%d,%.1f,%.1f", at, at, bid, bid+1)
	}
	write("2026-11-02", quote(0, 100), quote(5, 100.4), quote(11, 100.9), quote(13, 101.3), fmt.Sprintf("%d,,,", begin*1000+25_000))
	days := ofUS100(aDay(0))
	counts, err := days.counts(t.Context(), prices, folder, []pine.Bars{rangeOf(10)})
	if err != nil {
		t.Fatal(err)
	}
	if counts[0].Wait != nil {
		t.Errorf("a day of the engine runs over two files, and one is not there: %v", *counts[0].Wait)
	}
	write("2026-11-03")
	if counts, err = days.counts(t.Context(), prices, folder, []pine.Bars{rangeOf(10), timeOf("1")}); err != nil {
		t.Fatal(err)
	}
	if counts[0].Wait == nil || *counts[0].Wait != 7 {
		t.Errorf("waited %v: the price was past the range 3 s into ten", counts[0].Wait)
	}
	if counts[1].Wait != nil {
		t.Error("a bar of time waits for nothing")
	}
}
