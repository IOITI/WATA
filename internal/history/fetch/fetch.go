// Package fetch brings Dukascopy's history of an index down: its public files of ticks, an hour each, kept as they came,
// and each day whose hours are all there written as ten-second bars, in the columns of wataprices.
//
// The server refuses many requests and stops answering for a while when it is asked too much. A run fetches what it can, a
// few hours at a time, and says what is missing; the next asks for that alone. A day with a hole is never written.
package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	baseURL = "https://datafeed.dukascopy.com/datafeed"
	// Symbol is Dukascopy's name of the US Tech 100.
	Symbol = "USATECHIDXUSD"
	// Prices are whole numbers in the files: thousandths of a point.
	priceScale = 1000
	source     = "dukascopy"

	// DefaultRoot, DefaultLabel, DefaultWorkers and DefaultAttempts are the command's.
	DefaultRoot     = "var/lib/price_history"
	DefaultLabel    = "us100"
	DefaultWorkers  = 2
	DefaultAttempts = 5
	// RetryPause is waited before an hour is asked again, twice as long before the third time, and so on.
	RetryPause = 3 * time.Second
	// A day in which this many hours were asked for and none answered: the server is not answering this address any
	// more, and asking on makes it last.
	unansweredToStop = 3
	// What an hour's file may take: a busy hour of the index is a few hundred kilobytes, its ticks a few megabytes. A
	// server that answers more would fill the disk the database writes to.
	mostHourBytes     = 16 << 20
	mostHourTickBytes = 128 << 20

	// One tick: milliseconds into the hour, ask, bid, then the two volumes, each in four bytes.
	tickSize = 20
)

// Outcome is how asking for an hour went.
type Outcome int

// The outcomes. Unpublished is an hour the server has no file of: not over, or only just.
const (
	Cached Outcome = iota
	Fetched
	Closed
	Unpublished
	Failed
)

// Fetch answers with the bytes of the file at an address (none for an hour without a tick); found is false when the
// server has no such file.
type Fetch func(ctx context.Context, url string) (content []byte, found bool, err error)

// Corrupt says that what was received is not a tick file.
type Corrupt struct{ Reason string }

func (c Corrupt) Error() string { return c.Reason }

// Tick is one change of the index's quote.
type Tick struct{ At, Bid, Ask float64 } // At in seconds since 1970

// Source is where an instrument's history is asked from and kept: the folder of WATA's prices, Dukascopy's name of the
// instrument and the label it stands for.
type Source struct {
	Root, Symbol, Label string
}

func (s Source) url(hour time.Time) string {
	hour = hour.UTC()
	// Months are counted from zero in the address.
	return fmt.Sprintf("%s/%s/%d/%02d/%02d/%02dh_ticks.bi5", baseURL, s.Symbol, hour.Year(), hour.Month()-1, hour.Day(), hour.Hour())
}

// RawPath is where an hour's file is kept.
func (s Source) RawPath(hour time.Time) string {
	hour = hour.UTC()
	return filepath.Join(s.Root, source, "raw", s.Symbol, fmt.Sprintf("%04d", hour.Year()), fmt.Sprintf("%02d", hour.Month()),
		fmt.Sprintf("%02d", hour.Day()), fmt.Sprintf("%02dh_ticks.bi5", hour.Hour()))
}

// BarsFolder is where the days of bars are kept.
func (s Source) BarsFolder() string { return filepath.Join(s.Root, source, "bars", s.Label) }

// DayPath is where a day's bars are.
func (s Source) DayPath(day pytime.Date) string {
	return filepath.Join(s.BarsFolder(), day.String()+".csv.gz")
}

// MarketClosed says that there is nothing to ask for: Saturday, and Sunday before the evening opening (UTC).
func MarketClosed(hour time.Time) bool {
	hour = hour.UTC()
	return hour.Weekday() == time.Saturday || hour.Weekday() == time.Sunday && hour.Hour() < 20
}

// openHours are the hours of a day that may have ticks.
func openHours(day pytime.Date) []time.Time {
	var hours []time.Time
	for h := range 24 {
		if hour := day.At(h, 0, 0, time.UTC); !MarketClosed(hour) {
			hours = append(hours, hour)
		}
	}
	return hours
}

// ticksBytes gives the ticks' bytes of an hour's file, and how many of the file's bytes their stream took.
func ticksBytes(raw []byte, most int) (data []byte, used int, err error) {
	data, used, err = decompress(raw, most+1)
	// A stream that goes wrong is said first; one that stops short, only once it is known not to say too much.
	if err != nil && !errors.Is(err, errEnded) {
		return nil, 0, Corrupt{err.Error()}
	}
	if len(data) > most {
		return nil, 0, Corrupt{fmt.Sprintf("more ticks than an hour holds (over %d MB)", most>>20)}
	}
	if err != nil {
		return nil, 0, Corrupt{err.Error()}
	}
	return data, used, nil
}

// keptBytes is what is kept of a file received for an hour: its stream alone, once its ticks are read.
func keptBytes(raw []byte, most int) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	data, used, err := ticksBytes(raw, most)
	if err != nil {
		return nil, err
	}
	if len(data)%tickSize != 0 {
		return nil, Corrupt{fmt.Sprintf("ticks of %d bytes, and %d bytes are no whole number of them", tickSize, len(data))}
	}
	return raw[:used], nil
}

// decodeHour reads the ticks of one hourly file, oldest first. An empty file is an hour without a tick.
func decodeHour(raw []byte, hour time.Time, most int) ([]Tick, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	data, _, err := ticksBytes(raw, most)
	if err != nil {
		return nil, err
	}
	if len(data)%tickSize != 0 {
		return nil, Corrupt{fmt.Sprintf("iterative unpacking requires a buffer of a multiple of %d bytes", tickSize)}
	}
	start := float64(hour.Unix())
	ticks := make([]Tick, 0, len(data)/tickSize)
	for ; len(data) > 0; data = data[tickSize:] {
		ms := binary.BigEndian.Uint32(data)
		ticks = append(ticks, Tick{
			At:  start + float64(ms)/1000,
			Bid: float64(binary.BigEndian.Uint32(data[8:])) / priceScale,
			Ask: float64(binary.BigEndian.Uint32(data[4:])) / priceScale,
		})
	}
	return ticks, nil
}

// Asking is how hours are asked for.
type Asking struct {
	Fetch    Fetch
	Workers  int // hours asked at the same time
	Attempts int // for each, before giving up for this run
	Pause    time.Duration
	// Sleep waits before an hour is asked again; nil is time's own, cut short by the context.
	Sleep func(ctx context.Context, d time.Duration)
	// Progress is told what became of each day that was asked for.
	Progress func(string)
}

func (a Asking) sleep(ctx context.Context, d time.Duration) {
	if a.Sleep != nil {
		a.Sleep(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// hour makes sure an hour's file is kept. What keeps it from being written is the only error: whatever the server does is
// an outcome.
func (a Asking) hour(ctx context.Context, s Source, hour time.Time) (Outcome, error) {
	if MarketClosed(hour) {
		return Closed, nil
	}
	path := s.RawPath(hour)
	if exists(path) {
		return Cached, nil
	}
	url := s.url(hour)
	for attempt := range max(a.Attempts, 0) {
		if attempt > 0 {
			a.sleep(ctx, a.Pause*time.Duration(attempt))
		}
		if err := ctx.Err(); err != nil {
			return Failed, err
		}
		content, found, err := a.Fetch(ctx, url)
		if err != nil {
			continue
		}
		if !found {
			return Unpublished, nil
		}
		// Checked before it is kept: an error page saved as an hour would never be asked for again.
		if len(content) > mostHourBytes {
			continue
		}
		if content, err = keptBytes(content, mostHourTickBytes); err != nil {
			continue
		}
		return Fetched, atomically(path, content)
	}
	return Failed, nil
}

// hours asks for several hours at once, and gives what became of each in their order.
func (a Asking) hours(ctx context.Context, s Source, hours []time.Time) ([]Outcome, error) {
	if a.Workers <= 0 {
		return nil, errors.New("max_workers must be greater than 0")
	}
	outcomes, failures := make([]Outcome, len(hours)), make([]error, len(hours))
	next := make(chan int)
	var workers sync.WaitGroup
	for range min(a.Workers, len(hours)) {
		workers.Go(func() {
			for i := range next {
				outcomes[i], failures[i] = a.hour(ctx, s, hours[i])
			}
		})
	}
	for i := range hours {
		next <- i
	}
	close(next)
	workers.Wait()
	for _, err := range failures {
		if err != nil {
			return nil, err
		}
	}
	return outcomes, nil
}

// Status is what became of a day.
type Status string

// The statuses. Partial is a day that is not over; NotTried one the run stopped before, the server not answering.
const (
	Written    Status = "written"
	Kept       Status = "kept"
	Partial    Status = "partial"
	Incomplete Status = "incomplete"
	Empty      Status = "empty"
	NotTried   Status = "not tried"
)

// Day is what became of a day.
type Day struct {
	Day    pytime.Date
	Status Status
	Bars   int
	// Unpublished counts the hours the server said it has no file of: asking again will not bring them. Unanswered
	// those it did not answer for at all.
	Unpublished, Unanswered int
}

// Sync asks for what is missing between two days, both included, and writes the days that can be.
func (a Asking) Sync(ctx context.Context, s Source, first, last pytime.Date) ([]Day, error) {
	progress := a.Progress
	if progress == nil {
		progress = func(string) {}
	}
	var days []Day
	silent := false
	for day := first; !last.Before(day); day = day.Add(1) {
		if silent {
			days = append(days, Day{Day: day, Status: NotTried})
			continue
		}
		open := openHours(day)
		if len(open) == 0 {
			days = append(days, Day{Day: day, Status: Empty})
			continue
		}
		path := s.DayPath(day)
		if exists(path) && !slices.ContainsFunc(open, func(hour time.Time) bool { return !exists(s.RawPath(hour)) }) {
			days = append(days, Day{Day: day, Status: Kept})
			continue
		}
		outcomes, err := a.hours(ctx, s, open)
		if err != nil {
			return nil, err
		}
		var present, failed, unpublished []time.Time
		fetched := 0
		for i, outcome := range outcomes {
			switch outcome {
			case Cached:
				present = append(present, open[i])
			case Fetched:
				present = append(present, open[i])
				fetched++
			case Failed:
				failed = append(failed, open[i])
			case Unpublished:
				unpublished = append(unpublished, open[i])
			case Closed:
			}
		}
		// A hole is an hour missing before one that is there. Hours not published yet at the end of the day are only a
		// day that is not over.
		if len(failed) > 0 || len(present) > 0 && slices.ContainsFunc(unpublished, func(hour time.Time) bool { return hour.Before(present[len(present)-1]) }) {
			days = append(days, Day{Day: day, Status: Incomplete, Unpublished: len(unpublished), Unanswered: len(failed)})
			missing := len(failed)
			if missing == 0 {
				missing = len(unpublished)
			}
			progress(fmt.Sprintf("%s: %d hour(s) could not be fetched", day, missing))
			if fetched+len(unpublished) == 0 && len(failed) >= unansweredToStop {
				silent = true
				progress("The server answers nothing any more: stopping here. Try again later.")
			}
			continue
		}
		if len(present) == 0 {
			days = append(days, Day{Day: day, Status: Empty, Unpublished: len(unpublished)})
			continue
		}
		made, err := barsOfDay(s, open, present[len(present)-1].Add(time.Hour))
		if err != nil {
			return nil, err
		}
		if err := writeDay(path, made, s); err != nil {
			return nil, err
		}
		one := Day{Day: day, Status: Written, Bars: len(made), Unpublished: len(unpublished)}
		note := ""
		if len(unpublished) > 0 {
			one.Status, note = Partial, " (the day is not over)"
		}
		days = append(days, one)
		progress(fmt.Sprintf("%s: %d bars%s", day, len(made), note))
	}
	return days, nil
}

// barsOfDay makes the ten-second bars of the ticks kept of a day, by the recorder's rules, every bucket before until
// closed.
func barsOfDay(s Source, hours []time.Time, until time.Time) ([]bars.Bar[struct{}], error) {
	var builder bars.Builder[struct{}]
	for _, hour := range hours {
		raw, err := os.ReadFile(s.RawPath(hour))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ticks, err := decodeHour(raw, hour, mostHourTickBytes)
		if err != nil {
			return nil, err
		}
		for _, tick := range ticks {
			whole, part := math.Modf(tick.At)
			builder.Quoted(struct{}{}, bars.Quote{Bid: tick.Bid, Ask: tick.Ask}, time.Unix(int64(whole), int64(part*1e9)))
		}
	}
	var made []bars.Bar[struct{}]
	for _, bucket := range builder.CloseUntil(until) {
		made = append(made, bucket.Bars...)
	}
	return made, nil
}

// writeDay writes a day's bars in the columns of wataprices, without the time of writing in the file's header: the same
// bars give the same file, so that whoever reads it can tell from its bytes whether its prices changed.
func writeDay(path string, made []bars.Bar[struct{}], s Source) error {
	var out strings.Builder
	line := func(cells ...string) {
		for i, cell := range cells {
			if i > 0 {
				out.WriteByte(',')
			}
			if strings.ContainsAny(cell, ",\"\r\n") {
				cell = `"` + strings.ReplaceAll(cell, `"`, `""`) + `"`
			}
			out.WriteString(cell)
		}
		out.WriteString("\r\n")
	}
	line("ts", "uic", "asset_type", "symbol", "description", "role", "indice", "direction", "barrier", "issuer",
		"bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_high", "ask_low", "ask_close", "updates", "delayed_minutes")
	for _, bar := range made {
		line(time.Unix(bar.Start, 0).UTC().Format(pytime.Zulu), "", "Dukascopy", s.Symbol, s.Label+" ("+source+")", "underlying",
			s.Label, "", "", "",
			pynum.Repr(bar.Bid.Open), pynum.Repr(bar.Bid.High), pynum.Repr(bar.Bid.Low), pynum.Repr(bar.Bid.Close),
			pynum.Repr(bar.Ask.Open), pynum.Repr(bar.Ask.High), pynum.Repr(bar.Ask.Low), pynum.Repr(bar.Ask.Close),
			strconv.Itoa(bar.Updates), "0")
	}
	var packed bytes.Buffer
	zipped, err := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	if err != nil {
		return err
	}
	// Python names in the header the file it writes: the day's, still a .part.
	zipped.Name, zipped.OS = filepath.Base(path)+".part", 255
	if _, err := zipped.Write([]byte(out.String())); err != nil {
		return err
	}
	if err := zipped.Close(); err != nil {
		return err
	}
	return atomically(path, packed.Bytes())
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// atomically writes a file whole or not at all.
func atomically(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	partial := path + ".part"
	if err := os.WriteFile(partial, content, 0o666); err != nil { //nolint:gosec // as Python writes them
		return err
	}
	return os.Rename(partial, path)
}
