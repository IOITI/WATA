package shadow

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

type recordedFeed struct {
	bars  []postgres.FeedBar
	times []time.Time
}

func (r recordedFeed) ShadowFeedBars(context.Context, time.Time, time.Time) ([]postgres.FeedBar, error) {
	return r.bars, nil
}

func (r recordedFeed) ShadowFeedTimes(context.Context, time.Time, time.Time) ([]time.Time, error) {
	return r.times, nil
}

func TestTheReplayFindsWhereTheBarsDiffer(t *testing.T) {
	prices := t.TempDir()
	day := time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)
	write := func(of time.Time, lines ...string) {
		folder := capital.QuotesFolder(prices, "us100")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		var packed bytes.Buffer
		w := gzip.NewWriter(&packed)
		fmt.Fprint(w, "rx_ms,t_ms,bid,ask\n"+strings.Join(lines, "\n")+"\n")
		w.Close()
		if err := os.WriteFile(filepath.Join(folder, capital.DayFile(pytime.DateOf(of))), packed.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(seconds float64) int64 { return day.Add(time.Duration(seconds * float64(time.Second))).UnixMilli() }
	line := func(seconds, bid float64) string { return fmt.Sprintf("%d,,%v,%v", at(seconds), bid, bid+1) }
	// A quote carried from the day before, one of each of four ten seconds, then a market closed, and a restart.
	write(day.AddDate(0, 0, -1), line(-5, 100))
	write(day, line(12, 101), line(15, 103), line(29.99, 102), fmt.Sprintf("%d,,,", at(35)), line(61, 110))
	ask := func(v float64) *float64 { return &v }
	bar := func(seconds int, open, high, low, last float64, updates int) postgres.FeedBar {
		return postgres.FeedBar{Label: "us100", Start: day.Add(time.Duration(seconds) * time.Second), BidOpen: open, BidHigh: high,
			BidLow: low, BidClose: last, AskOpen: ask(open + 1), AskHigh: ask(high + 1), AskLow: ask(low + 1), AskClose: ask(last + 1), Updates: updates}
	}
	var times []time.Time
	for _, seconds := range []int{-10, 0, 10, 20, 30, 60} { // 40 and 50 were not lived through: the feed was started again
		times = append(times, day.Add(time.Duration(seconds)*time.Second))
	}
	records := recordedFeed{times: times, bars: []postgres.FeedBar{
		bar(0, 100, 100, 100, 100, 0), bar(10, 100, 103, 100, 103, 2), bar(20, 103, 103, 102, 102, 1), bar(30, 102, 102, 102, 102, 0),
		bar(60, 110, 110, 110, 110, 1),
	}}
	replayed := func() string {
		var out strings.Builder
		if err := Replay(context.Background(), &out, records, prices, day); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if said := replayed(); !strings.Contains(said, "compared 5, the same 5, different 0") || !strings.Contains(said, "5 quotes replayed") {
		t.Error(said)
	}
	records.bars[1].BidHigh = 104 // at 10 s: no quote on its edges
	records.bars[2].Updates = 2   // at 20 s: a quote fell 10 ms before its end
	if said := replayed(); !strings.Contains(said, "different 1") || !strings.Contains(said, "a quote fell within 50 ms") {
		t.Error(said)
	}
	records.bars = records.bars[:4]
	if said := replayed(); !strings.Contains(said, "live:   no bar") {
		t.Error("a bar the table lacks:", said)
	}
}
