package shadow

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

// The Capital.com feed is proven without a session of its own: a second one of the same login could end the live one's,
// so none is opened. Every quote the live feed received is in its files, in the order its bars' builder saw them: they
// are given to the Go builder again, and its bars set beside those the database holds.

// Recorded is what the live feed wrote in the database.
type Recorded interface {
	ShadowFeedBars(ctx context.Context, from, to time.Time) ([]postgres.FeedBar, error)
	ShadowFeedTimes(ctx context.Context, from, to time.Time) ([]time.Time, error)
}

// onEdge is how close to the edge of ten seconds a quote may have fallen into either.
const onEdge = 50 * time.Millisecond

// quoteLine is one line of a file of quotes; closed, a market's close.
type quoteLine struct {
	label    string
	rx       int64 // in milliseconds
	bid, ask float64
	closed   bool
}

// linesOf reads an instrument's day. A day still being written may end in the middle: what reads is kept.
func linesOf(folder, label string, day pytime.Date) ([]quoteLine, error) {
	path := filepath.Join(folder, capital.DayFile(day))
	file, err := os.Open(path)
	unfinished := false
	if errors.Is(err, fs.ErrNotExist) {
		file, err = os.Open(path + capital.Unfinished)
		unfinished = true
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(bufio.NewReader(file))
	if err != nil {
		if unfinished {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var lines []quoteLine
	read := bufio.NewScanner(unpacked)
	for read.Scan() {
		fields := strings.Split(read.Text(), ",")
		if len(fields) != 4 {
			continue
		}
		rx, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue // the header
		}
		one := quoteLine{label: label, rx: rx, closed: fields[2] == ""}
		if !one.closed {
			var errBid, errAsk error
			one.bid, errBid = strconv.ParseFloat(fields[2], 64)
			one.ask, errAsk = strconv.ParseFloat(fields[3], 64)
			if errBid != nil || errAsk != nil {
				continue
			}
		}
		lines = append(lines, one)
	}
	if err := read.Err(); err != nil && !(unfinished && errors.Is(err, io.ErrUnexpectedEOF)) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return lines, nil
}

// merged puts the instruments' lines in one, each instrument's own order kept.
func merged(files [][]quoteLine) []quoteLine {
	var all []quoteLine
	for {
		next := -1
		for i, lines := range files {
			if len(lines) > 0 && (next < 0 || lines[0].rx < files[next][0].rx) {
				next = i
			}
		}
		if next < 0 {
			return all
		}
		all, files[next] = append(all, files[next][0]), files[next][1:]
	}
}

type barKey struct {
	label string
	start int64
}

// built gives the lines to a builder anew for each stretch of ten seconds the feed lived through without a gap: a feed
// started again knows nothing of the quotes before.
func built(lines []quoteLine, lived []time.Time) map[barKey]bars.Bar[string] {
	found := map[barKey]bars.Bar[string]{}
	for first := 0; first < len(lived); {
		last := first
		for last+1 < len(lived) && lived[last+1].Unix()-lived[last].Unix() == bars.Seconds {
			last++
		}
		from, to := lived[first].Unix(), lived[last].Unix()+bars.Seconds
		var builder bars.Builder[string]
		for _, line := range lines {
			if at := time.UnixMilli(line.rx); at.Unix() >= from && at.Unix() < to {
				if line.closed {
					builder.Unquoted(line.label, at)
				} else {
					builder.Quoted(line.label, bars.Quote{Bid: line.bid, Ask: line.ask}, at)
				}
			}
		}
		for _, bucket := range builder.CloseUntil(time.Unix(to, 0)) {
			for _, bar := range bucket.Bars {
				found[barKey{bar.Key, bar.Start}] = bar
			}
		}
		first = last + 1
	}
	return found
}

// shownBar is a bar in words, alike for both.
func shownBar(bid, ask [4]float64, updates int) string {
	side := func(p [4]float64) string {
		if bars.IsMissing(p[0]) {
			return "none"
		}
		return fmt.Sprintf("%v %v %v %v", p[0], p[1], p[2], p[3])
	}
	return fmt.Sprintf("bid %s, ask %s, %d updates", side(bid), side(ask), updates)
}

func kept(value *float64) float64 {
	if value == nil {
		return bars.Missing()
	}
	return *value
}

// Replay says where the bars made again of a day's quote files differ from those the database holds. It only reads.
func Replay(ctx context.Context, out io.Writer, records Recorded, prices string, day time.Time) error {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	quotes := filepath.Dir(capital.QuotesFolder(prices, "any"))
	instruments, err := os.ReadDir(quotes)
	if err != nil {
		return fmt.Errorf("the feed's files of quotes cannot be read: %w", err)
	}
	var files [][]quoteLine
	var labels []string
	for _, one := range instruments {
		if !one.IsDir() {
			continue
		}
		labels = append(labels, one.Name())
		var lines []quoteLine
		// The day before too: what stood at midnight is carried into the day.
		for _, of := range []time.Time{from.AddDate(0, 0, -1), from} {
			some, err := linesOf(filepath.Join(quotes, one.Name()), one.Name(), pytime.DateOf(of))
			if err != nil {
				return err
			}
			lines = append(lines, some...)
		}
		files = append(files, lines)
	}
	lines := merged(files)
	lived, err := records.ShadowFeedTimes(ctx, from.AddDate(0, 0, -1), to)
	if err != nil {
		return err
	}
	recorded, err := records.ShadowFeedBars(ctx, from, to)
	if err != nil {
		return err
	}

	edges := map[barKey]bool{} // the ten seconds that a quote fell beside
	quotesOfDay := 0
	for _, line := range lines {
		at := time.UnixMilli(line.rx)
		if !at.Before(from) && at.Before(to) {
			quotesOfDay++
		}
		start := bars.StartOf(at)
		if at.Sub(time.Unix(start, 0)) < onEdge {
			edges[barKey{line.label, start}], edges[barKey{line.label, start - bars.Seconds}] = true, true
		}
		if time.Unix(start+bars.Seconds, 0).Sub(at) <= onEdge {
			edges[barKey{line.label, start}], edges[barKey{line.label, start + bars.Seconds}] = true, true
		}
	}

	made := built(lines, lived)
	var c Comparison
	compareBar := func(key barKey, live, mine string) {
		at := time.Unix(key.start, 0).UTC()
		switch {
		case live == mine:
			c.same()
		case edges[key]:
			c.not("a quote fell within 50 ms of the ten seconds' edge")
		default:
			c.differ(at, key.label+" bar", live, mine)
		}
	}
	for _, row := range recorded {
		key := barKey{row.Label, row.Start.Unix()}
		live := shownBar([4]float64{row.BidOpen, row.BidHigh, row.BidLow, row.BidClose},
			[4]float64{kept(row.AskOpen), kept(row.AskHigh), kept(row.AskLow), kept(row.AskClose)}, row.Updates)
		mine := "no bar"
		if bar, is := made[key]; is {
			mine = shownBar([4]float64{bar.Bid.Open, bar.Bid.High, bar.Bid.Low, bar.Bid.Close},
				[4]float64{bar.Ask.Open, bar.Ask.High, bar.Ask.Low, bar.Ask.Close}, bar.Updates)
		}
		delete(made, key)
		compareBar(key, live, mine)
	}
	for _, row := range lived { // in order, for the report's
		for _, one := range labels {
			key := barKey{one, row.Unix()}
			if _, is := made[key]; is && !row.Before(from) {
				compareBar(key, "no bar", "a bar")
			}
		}
	}
	fmt.Fprintf(out, "wata-shadow, the Capital.com feed's bars of %s (UTC) made again from its quote files\n\ncapital_feed\n  %d quotes replayed\n",
		from.Format(time.DateOnly), quotesOfDay)
	c.Write(out)
	return nil
}
