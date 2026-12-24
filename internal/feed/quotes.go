package feed

import (
	"bytes"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Every quote received is kept, in a file for each instrument and day of UTC. The ten-second bars do not say when inside
// them the price went where: a range left in the first of their seconds waits for the last. These files do, in the order
// in which the bars took the quotes.
//
// A line is when the quote was received, in milliseconds on this machine's clock, which is what the bars go by; when
// Capital.com says it quoted, empty when it does not; the bid; the ask. A market that closes is a line without a price,
// which the bars need too to be made again. After a restart, the bars start from the first quotes received then.
const quoteColumns = "rx_ms,t_ms,bid,ask\n"

const (
	// finishing is after the name of a day while it is written again as one member.
	finishing = ".final" + capital.Unfinished
	// oneFeed is locked while a feed writes the files, so that a second one writes none.
	oneFeed = ".quotes.lock"
	// mostQuotes is how many bytes of lines wait at most, about 180,000 quotes: the newest are dropped past it.
	mostQuotes = 8 << 20
	// A day is finished that long after its end, once no line of it waits.
	settled = 10 * time.Minute
	// When the feed stops, how long the write under way is waited for, and how long the last one.
	stopsWithin, lastWithin = time.Second, 5 * time.Second
)

// quoteFiles takes the quotes from memory to their files, so that nothing of it can delay a bar or cost one. The stream
// only adds a line in memory. The lines are written by a goroutine of their own, one operation on the files at a time,
// waited for whatever it takes: lines whose write was given up while it went on would be written twice.
type quoteFiles struct {
	prices string // the folder of the history of prices
	keep   int    // days, every one of them at 0
	log    *slog.Logger

	mu      sync.Mutex
	waiting []*quotesOf
	size    int // of what waits, in bytes
	done    quotesDone

	// turn is held by whoever has something to do with the files, and with what follows.
	turn    chan struct{}
	ready   bool // they were looked at, and are this feed's to write
	lock    *os.File
	suspect map[string]bool // those a failed write may have left a part in: repaired before the next one
	cleaned pytime.Date     // the last day the retention was applied on
}

// quotesOf are the lines of an instrument's day.
type quotesOf struct {
	label string
	day   pytime.Date
	lines []byte
}

func (q *quotesOf) count() int { return bytes.Count(q.lines, []byte("\n")) }

// quotesDone is what became of the quotes.
type quotesDone struct {
	written   map[pytime.Date]int // of today and of the day before
	dropped   int                 // too many were waiting, or another feed writes the files
	late      int                 // of a day already finished
	finished  string              // the last day that was
	at        time.Time           // of the last write
	lockedOut bool                // another feed writes the files
	err       string              // of the last write, "" when it went well
}

func newQuoteFiles(prices string, keep int, log *slog.Logger) *quoteFiles {
	return &quoteFiles{
		prices: prices, keep: keep, log: logging.Named(log, "src.capital_feed.quote_files"),
		done: quotesDone{written: map[pytime.Date]int{}}, turn: make(chan struct{}, 1), suspect: map[string]bool{},
	}
}

// take keeps the line of a quote received at rx, in milliseconds, for the next write.
func (q *quoteFiles) take(label string, rx int64, quote capital.Quote) {
	line := strconv.AppendInt(make([]byte, 0, 96), rx, 10)
	line = append(line, ',')
	if !quote.Quoted.IsZero() {
		line = strconv.AppendInt(line, quote.Quoted.UnixMilli(), 10)
	}
	line = pynum.AppendRepr(append(line, ','), quote.Bid)
	line = pynum.AppendRepr(append(line, ','), quote.Ask)
	q.add(label, rx, append(line, '\n'))
}

// closed keeps that a market closed.
func (q *quoteFiles) closed(label string, rx int64) {
	q.add(label, rx, append(strconv.AppendInt(nil, rx, 10), ",,,\n"...))
}

func (q *quoteFiles) add(label string, rx int64, line []byte) {
	day := pytime.DateOf(time.UnixMilli(rx).UTC())
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.size+len(line) > mostQuotes {
		q.done.dropped++
		return
	}
	of := q.of(label, day)
	of.lines = append(of.lines, line...)
	q.size += len(line)
}

// of is where the lines of an instrument's day wait.
func (q *quoteFiles) of(label string, day pytime.Date) *quotesOf {
	for _, one := range q.waiting {
		if one.label == label && one.day == day {
			return one
		}
	}
	q.waiting = append(q.waiting, &quotesOf{label: label, day: day})
	return q.waiting[len(q.waiting)-1]
}

// taken gives what waits, which does no more.
func (q *quoteFiles) taken() []*quotesOf {
	q.mu.Lock()
	defer q.mu.Unlock()
	taken := q.waiting
	q.waiting, q.size = nil, 0
	return taken
}

// figures are what became of the quotes, and how many bytes of them wait.
func (q *quoteFiles) figures() (done quotesDone, waiting int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	done = q.done
	done.written = maps.Clone(done.written)
	return done, q.size
}

// write writes what waits, then finishes the days that are over. What fails is said, and waits for the next time.
func (q *quoteFiles) write() {
	q.turn <- struct{}{}
	defer func() { <-q.turn }()
	if !q.ready {
		cut, mine, err := q.open()
		if err == nil && !mine {
			q.giveUp()
			return
		}
		q.mu.Lock()
		if err != nil {
			q.done.err = said(err)
		} else {
			q.done.lockedOut = false
		}
		q.mu.Unlock()
		switch {
		case err != nil:
			// Written all the same: the lines of a file that cannot be go on waiting.
			q.log.Warn("Quote files could not be checked: " + said(err))
		case cut > 0:
			q.log.Warn(fmt.Sprintf("Quote files: %d byte(s) of a write cut off were removed.", cut))
		}
		q.ready = true
	}
	now := time.Now()
	did := q.turnOver(q.taken(), now)
	if oldest, due := q.retention(now); due {
		if removed, err := q.removeBefore(oldest); err != nil {
			did.err = err
		} else {
			did.removed = removed
		}
	}
	q.settle(did)
}

// stop writes what is left, once the feed is asked to stop: the write under way is waited for a moment and never cut,
// then this last one.
func (q *quoteFiles) stop() {
	select {
	case q.turn <- struct{}{}:
	case <-time.After(stopsWithin):
		q.log.Warn(fmt.Sprintf("At the stop, %d quote line(s) could not be written (a write was still under way).", q.left()))
		return
	}
	written := make(chan struct{})
	go func() {
		defer close(written)
		defer func() { <-q.turn }()
		if q.left() == 0 {
			return
		}
		if !q.ready {
			if _, mine, err := q.open(); err != nil || !mine {
				return
			}
		}
		q.settle(q.turnOver(q.taken(), time.Now()))
	}()
	select {
	case <-written:
	case <-time.After(lastWithin):
	}
	if left := q.left(); left > 0 {
		q.log.Warn(fmt.Sprintf("At the stop, %d quote line(s) could not be written.", left))
	}
}

// close waits for the write under way, whatever it takes, and gives the files up. Nothing is written after.
func (q *quoteFiles) close() {
	q.turn <- struct{}{}
	if q.lock != nil {
		_ = q.lock.Close()
	}
}

// left counts the lines that wait.
func (q *quoteFiles) left() (lines int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, one := range q.waiting {
		lines += one.count()
	}
	return lines
}

// open takes the files for this feed, whose they are not while another one writes them, and puts right what a feed left
// that was stopped as it wrote: cut says how many bytes that took off.
func (q *quoteFiles) open() (cut int64, mine bool, err error) {
	folder := filepath.Join(q.prices, "capital")
	if err := os.MkdirAll(folder, 0o755); err != nil { //nolint:gosec // read by the services beside
		return 0, false, err
	}
	lock, err := os.OpenFile(filepath.Join(folder, oneFeed), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644) //nolint:gosec // the same
	if err != nil {
		return 0, false, err
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = lock.Close()
		return 0, false, nil //nolint:nilerr // another feed keeps them
	}
	q.lock = lock
	for _, half := range q.files(finishing) {
		if err := os.Remove(half); err != nil {
			return 0, true, err
		}
	}
	for _, unfinished := range q.files(quotesFile + capital.Unfinished) {
		if _, err := os.Stat(strings.TrimSuffix(unfinished, capital.Unfinished)); err == nil {
			// The day was finished, and the feed stopped before this one was removed.
			if err := os.Remove(unfinished); err != nil {
				return 0, true, err
			}
			continue
		}
		off, err := repair(unfinished)
		if err != nil {
			return 0, true, err
		}
		cut += off
	}
	return cut, true, nil
}

const quotesFile = ".csv.gz"

// files are those of every instrument whose names end so, in order.
func (q *quoteFiles) files(ending string) []string {
	quotes := capital.QuotesFolder(q.prices, "")
	var found []string
	labels, _ := os.ReadDir(quotes) // there are none before the first write
	for _, label := range labels {
		if hidden(label) {
			continue
		}
		folder := filepath.Join(quotes, label.Name())
		files, _ := os.ReadDir(folder)
		for _, file := range files {
			if !hidden(file) && strings.HasSuffix(file.Name(), ending) {
				found = append(found, filepath.Join(folder, file.Name()))
			}
		}
	}
	slices.Sort(found)
	return found
}

func hidden(entry os.DirEntry) bool { return strings.HasPrefix(entry.Name(), ".") }

// giveUp drops what waits, another feed writing the files.
func (q *quoteFiles) giveUp() {
	dropped := 0
	for _, one := range q.taken() {
		dropped += one.count()
	}
	q.mu.Lock()
	known := q.done.lockedOut
	q.done.lockedOut = true
	q.done.dropped += dropped
	q.mu.Unlock()
	if !known {
		q.log.Error("Another feed holds the lock of the quote files: this one writes none.")
	}
}

// retention is the first day whose files are kept, once a day.
func (q *quoteFiles) retention(now time.Time) (oldest pytime.Date, due bool) {
	today := pytime.DateOf(now.UTC())
	due = q.keep > 0 && q.cleaned != today
	q.cleaned = today
	return today.Add(-q.keep), due
}

// written is what one write did.
type written struct {
	lines    map[pytime.Date]int
	late     int
	failed   []*quotesOf // what could not be written
	finished []*quotesOf // the days that were, without their lines
	removed  int         // the files older than those kept
	err      error       // the last one
}

// turnOver writes lines in their files, and finishes the days that are over.
func (q *quoteFiles) turnOver(lines []*quotesOf, now time.Time) written {
	did := written{lines: map[pytime.Date]int{}}
	for _, one := range lines {
		day := filepath.Join(capital.QuotesFolder(q.prices, one.label), capital.DayFile(one.day))
		if _, err := os.Stat(day); err == nil {
			did.late += one.count()
			continue
		}
		if err := q.addTo(day+capital.Unfinished, one.lines); err != nil {
			did.failed, did.err = append(did.failed, one), err
			continue
		}
		did.lines[one.day] += one.count()
	}
	for _, unfinished := range q.files(quotesFile + capital.Unfinished) {
		folder, name := filepath.Split(unfinished)
		label := filepath.Base(folder)
		day, err := dayOf(name)
		waits := func(one *quotesOf) bool { return one.label == label && one.day == day }
		if err != nil || slices.ContainsFunc(did.failed, waits) || now.Before(day.Add(1).At(0, 0, 0, time.UTC).Add(settled)) {
			continue
		}
		if err := finish(strings.TrimSuffix(unfinished, capital.Unfinished)); err != nil {
			did.err = err
			continue
		}
		did.finished = append(did.finished, &quotesOf{label: label, day: day})
	}
	return did
}

// dayOf is the day in the name of a file.
func dayOf(name string) (pytime.Date, error) {
	return pytime.ParseDate(name[:min(len(name), len("2026-12-23"))])
}

// addTo adds lines to a file, once what a failed write may have left there is taken off.
func (q *quoteFiles) addTo(file string, lines []byte) error {
	var err error
	if _, missing := os.Stat(file); q.suspect[file] && missing == nil {
		_, err = repair(file)
	}
	if err == nil {
		err = addMember(file, lines)
	}
	delete(q.suspect, file)
	if err != nil {
		q.suspect[file] = true
	}
	return err
}

// removeBefore removes the files of the days before one.
func (q *quoteFiles) removeBefore(oldest pytime.Date) (removed int, err error) {
	for _, file := range q.files("") {
		day, err := dayOf(filepath.Base(file))
		if err != nil || !day.Before(oldest) {
			continue
		}
		if is, err := os.Stat(file); err != nil || !is.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(file); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// settle takes what a turn did into the figures, says it, and puts back what it could not write, before what came since.
func (q *quoteFiles) settle(did written) {
	for _, day := range did.finished {
		q.log.Info(fmt.Sprintf("Quotes of %s on %s: day finished.", day.label, day.day))
	}
	if did.removed > 0 {
		q.log.Info(fmt.Sprintf("Retention of %d day(s) of quote files: %d removed.", q.keep, did.removed))
	}
	failure := ""
	if did.err != nil {
		failure = said(did.err)
	}
	if before := q.note(did, failure, time.Now()); failure != "" && failure != before {
		q.log.Warn(fmt.Sprintf("Quote files: %s (their lines wait for the next write)", failure))
	}
}

// note keeps what became of a write, whose lines that could not be written wait again. It gives what was wrong with the one
// before.
func (q *quoteFiles) note(did written, failure string, now time.Time) (before string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	before = q.done.err
	q.done.err, q.done.at, q.done.late = failure, now, q.done.late+did.late
	if len(did.finished) > 0 {
		q.done.finished = did.finished[len(did.finished)-1].day.String()
	}
	for day, lines := range did.lines {
		q.done.written[day] += lines
	}
	yesterday := pytime.DateOf(now.UTC()).Add(-1)
	maps.DeleteFunc(q.done.written, func(day pytime.Date, _ int) bool { return day.Before(yesterday) })
	for _, one := range did.failed {
		if q.size+len(one.lines) > mostQuotes {
			q.done.dropped += one.count()
			continue
		}
		waiting := q.of(one.label, one.day)
		waiting.lines = append(one.lines, waiting.lines...)
		q.size += len(one.lines)
	}
	return before
}
