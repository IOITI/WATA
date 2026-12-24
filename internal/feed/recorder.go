package feed

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// closeAfter is how long after ten seconds end their bars are closed and written. A quote is stamped and put in its
	// bar in one step as it is read, so they are whole at their end: this only covers the timer. It was 0.05 s until
	// v0.103.0, which every signal of the TA engine waited for: it reads the bars once they are written.
	closeAfter = 10 * time.Millisecond
	// mostPending is how many ten seconds are kept while the database does not take them: an hour. Those that are lost
	// after are said as the first is, and every ten minutes.
	mostPending   = 3600 / bars.Seconds
	lostSaidEvery = 600 / bars.Seconds
	// atOnce is how many of them are written before the next ones are closed.
	atOnce = 60
	// How long the database, Capital.com and Telegram have.
	databaseWithin = 8 * time.Second
	capitalWithin  = 15 * time.Second
	telegramWithin = 5 * time.Second
	// believed is how long the state Capital.com gave of a market is, before its opening hours are asked instead.
	believed = 5 * time.Minute
)

// store is where the feed writes: the database (postgres.DB), or a test's.
type store interface {
	KeepCapitalInstrument(ctx context.Context, i postgres.CapitalInstrument, seenAt time.Time) (id int64, err error)
	WriteCapitalBucket(ctx context.Context, bucket bars.Bucket[int64]) error
	KeepCapitalMinutes(ctx context.Context, minutes []postgres.CapitalMinute) error
	MakeCapitalMonths(ctx context.Context, today pytime.Date) error
	DropCapitalMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error)
	FirstCapitalBar(ctx context.Context, instrument int64) (at time.Time, there bool, err error)
	CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
	WriteFeedState(ctx context.Context, state postgres.FeedState) error
}

// market is what is asked of Capital.com beside its stream: capital.Client's, or a test's.
type market interface {
	Refusal() string
	Market(ctx context.Context, epic string) (capital.Market, error)
	Markets(ctx context.Context, epics []string) (map[string]capital.Market, error)
	Minutes(ctx context.Context, epic string, from, to time.Time, most int) ([]capital.Candle, error)
}

// recorder makes the quotes of the stream into ten-second bars in the database, sends each quote at once to the live
// chart, and keeps Capital.com's own minutes, the files of the finished days and those of the quotes.
//
// The stream gives it a quote as it is read, and waits for it: that is done in memory alone (take). Everything else is
// done beside. A loop of its own wakes at the end of each ten seconds, closes their bars and writes them; while the
// database does not answer they wait, for an hour at most, since a price that is not recorded cannot be asked for later.
// And a feed that stops must be heard: after a while without a bar while a market is open Telegram is told, and again once
// it records again.
//
// A bar is made of the quotes received in its ten seconds: what is recorded is what a strategy that reads the stream would
// have seen. Capital.com's own time of a quote only says how late it came.
type recorder struct {
	settings capital.Settings
	store    store
	market   market
	live     *publisher
	days     *dayFiles   // nil when the finished days are not wanted in files
	quotes   *quoteFiles // nil when the quotes are not
	tell     func(ctx context.Context, text string) error
	scrub    func(text string) string // of what must not be written
	stream   func() capital.Status
	version  string
	log      *slog.Logger
	started  time.Time

	// mu holds what a quote changes, what is known of the markets, and what several goroutines say of what they do. It is
	// held for a moment only, and never while the network, the database or a disk is waited for.
	mu         sync.Mutex
	builder    bars.Builder[string]
	followed   map[string]*followed // the map itself never changes
	arrivals   []arrival            // of the last minute
	pending    []bars.Bucket[string]
	lost       int       // ten seconds that were never written
	barsUntil  time.Time // the end of the last bar written; zero before the first
	failing    string    // what the database says since it takes no bar; "" while it does
	marketsErr string    // of the last look at the markets, "" once one went well
	minutesErr string
	minutesAt  time.Time // when Capital.com's minutes were kept last

	// Of the loop that writes the bars alone: what was said to Telegram.
	openSince   time.Time // since when some market is open; zero while none is
	silent      bool      // nothing is recorded
	refusalSaid string

	// Of the loop that looks at the markets alone: when all of them were last described.
	describedAt time.Time
	// Of the loop of the upkeep alone: the last days the retentions were applied on.
	monthsDropped, daysRemoved pytime.Date

	others sync.WaitGroup // the loops beside that of the bars
}

// followed is an instrument of the feed, and what is known of it.
type followed struct {
	capital.Instrument
	forming forming

	id        int64   // in the database; 0 until it is known
	name      *string // Capital.com's
	described bool    // of the loop that looks at the markets alone
	hours     *capital.Hours

	status    *string // the last Capital.com gave of its market
	statusAt  time.Time
	lastQuote time.Time
}

// open says whether its market is, when that is known: by what Capital.com said of it in the last minutes, or else by its
// opening hours.
func (f *followed) open(now time.Time) (is, known bool) {
	switch {
	case f.status != nil && now.Sub(f.statusAt) <= believed:
		return *f.status == capital.Tradeable, true
	case f.hours != nil:
		return f.hours.Open(now), true
	}
	return false, false
}

// arrival is when a quote was received, and how late: in milliseconds after Capital.com says it quoted, when it does.
type arrival struct {
	at    float64
	late  float64
	timed bool
}

func newRecorder(settings capital.Settings, log *slog.Logger) *recorder {
	r := &recorder{settings: settings, log: logging.Named(log, "src.capital_feed.recorder"), started: time.Now(), followed: map[string]*followed{}}
	for _, one := range settings.Instruments {
		r.followed[one.Epic] = &followed{Instrument: one}
	}
	return r
}

// received is now, as what Capital.com sends is stamped: to the microsecond. The last nanoseconds of ten seconds would be in
// the next ones once written from a float, and a quote is in the same ten seconds in its file as in its bar.
func received() time.Time { return time.Now().Truncate(time.Microsecond) }

// seconds is a moment as Python's clock gives it, from which everything written of the quotes is counted.
func seconds(at time.Time) float64 { return float64(at.UnixNano()) / 1e9 }

// milliseconds is a moment as the files of the quotes and the live chart have it.
func milliseconds(at time.Time) int64 { return int64(seconds(at) * 1000) }

// take takes a quote as the stream reads it. The next one waits for it.
func (r *recorder) take(q capital.Quote) {
	of := r.followed[q.Epic]
	if of == nil {
		return
	}
	quote := bars.Quote{Bid: q.Bid, Ask: q.Ask}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Stamped here, where the bars are closed too: the ten seconds that are over have every quote stamped before their end.
	at := received()
	rx := milliseconds(at)
	r.builder.Quoted(q.Epic, quote, at)
	bar := of.forming.take(bars.StartOf(at), quote)
	came := arrival{at: seconds(at), timed: !q.Quoted.IsZero()}
	if came.timed {
		came.late = float64(came.at*1000) - float64(q.Quoted.UnixMilli())
	}
	r.arrivals = append(r.arrivals, came)
	of.lastQuote = at
	r.live.quote(q, rx, bar)
	if r.quotes != nil {
		r.quotes.take(of.Label, rx, q)
	}
}

// expects says whether some market is open, or may be: a silence then means that the stream is broken.
func (r *recorder) expects() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for _, one := range r.followed {
		if open, known := one.open(now); open || !known {
			return true
		}
	}
	return false
}

// run records until ctx ends, then writes what is left. The stream runs beside it.
func (r *recorder) run(ctx context.Context) {
	// Before the first bar: one that comes without its month's partition is kept, and tried again.
	making, made := context.WithTimeout(ctx, databaseWithin)
	err := r.store.MakeCapitalMonths(making, pytime.DateOf(time.Now().UTC()))
	made()
	if err != nil && ctx.Err() == nil {
		r.log.Warn("The partitions of the bars could not be made yet: " + words(err))
	}
	r.writeState(ctx)
	r.beside(ctx)
	r.writeEachTenSeconds(ctx)

	// The bars in progress are closed, and written with the rest.
	r.alone(func() {
		r.pending = append(r.pending, r.builder.CloseUntil(time.Now().Add(bars.Seconds*time.Second))...)
	})
	if err := r.flush(context.WithoutCancel(ctx)); err != nil {
		r.log.Warn("The last bars could not be written: " + words(err))
	}
	if r.quotes != nil {
		r.quotes.stop()
	}
}

// alone does something with what the quotes that come change too.
func (r *recorder) alone(do func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	do()
}

// close waits for the files that are being written, whatever it takes, once run is over.
func (r *recorder) close() {
	r.others.Wait()
	if r.quotes != nil {
		r.quotes.close()
	}
}

// writeEachTenSeconds closes and writes the bars of each ten seconds as they end, until ctx does.
func (r *recorder) writeEachTenSeconds(ctx context.Context) {
	for {
		ends := time.Unix(bars.StartOf(time.Now())+bars.Seconds, 0).Add(closeAfter)
		// By the clock on the wall, the one the quotes are stamped with: a timer that fires early, or a clock set back,
		// leaves them to this turn and not to the next one, ten seconds later.
		for wait := time.Until(ends); wait > 0; wait = time.Until(ends) {
			if !sleep(ctx, wait) {
				return
			}
		}
		for _, one := range []struct {
			does   func(context.Context)
			failed string
		}{
			{r.writeClosed, "Writing the bars failed"}, {r.writeState, "Writing the feed's state failed"},
			{r.beHeard, "The watch over what is recorded failed"},
		} {
			fault.Guard(r.log, one.failed, func() { one.does(ctx) })
			if ctx.Err() != nil {
				return
			}
		}
	}
}

// sleep waits so long, unless ctx ends before: it says whether it did not.
func sleep(ctx context.Context, long time.Duration) bool {
	timer := time.NewTimer(long)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// writeClosed closes the ten seconds that are over, sends their bars to the live chart, and writes what waits.
func (r *recorder) writeClosed(ctx context.Context) {
	var over, before, lost int
	waits := false
	r.alone(func() {
		closed := r.builder.CloseUntil(time.Now())
		r.pending = append(r.pending, closed...)
		over, before = max(len(r.pending)-mostPending, 0), r.lost
		r.pending = slices.Delete(r.pending, 0, over)
		r.lost += over
		lost, waits = r.lost, len(r.pending) > 0
		for _, bucket := range closed {
			for _, bar := range bucket.Bars {
				r.live.bar(bar.Key, bar)
			}
		}
	})

	if over > 0 && (before == 0 || before/lostSaidEvery != lost/lostSaidEvery) {
		r.log.Error(fmt.Sprintf("The database has been unavailable for too long: bars are being lost (%d bucket(s) since start).", lost))
	}
	if !waits {
		return
	}
	err := r.flush(ctx)
	if ctx.Err() != nil {
		return // the last write is still to come
	}
	says := ""
	if err != nil {
		says = postgres.Said(err)
	}
	r.mu.Lock()
	said := r.failing
	r.failing = says
	r.mu.Unlock()
	switch {
	case says != "" && said == "":
		r.log.Warn("Bars could not be written, they are kept for later: " + says)
	case says == "" && said != "":
		r.log.Info("The database answers again: the bars kept meanwhile are being written.")
	}
}

// databaseSays is why the database takes no bar, "" while it does.
func (r *recorder) databaseSays() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failing
}

// lastBar is the end of the last bar written.
func (r *recorder) lastBar() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.barsUntil
}

// flush writes the ten seconds that wait, oldest first, each kept until it is written: its bars, then the row that says
// they are, which the TA engine waits for.
func (r *recorder) flush(ctx context.Context) error {
	ctx, done := context.WithTimeout(ctx, databaseWithin)
	defer done()
	for range atOnce {
		bucket, waits, err := r.oldest(ctx)
		if err != nil || !waits {
			return err
		}
		if err := r.store.WriteCapitalBucket(ctx, bucket); err != nil {
			return err
		}
		r.mu.Lock()
		r.pending = slices.Delete(r.pending, 0, 1)
		if ends := time.Unix(bucket.Start+bars.Seconds, 0); len(bucket.Bars) > 0 && ends.After(r.barsUntil) {
			r.barsUntil = ends
		}
		r.mu.Unlock()
	}
	return nil
}

// oldest is the first of the ten seconds that wait, its bars by the ids of their instruments. One that quotes before its
// description could be read is recorded under its name alone.
func (r *recorder) oldest(ctx context.Context) (of bars.Bucket[int64], waits bool, err error) {
	r.mu.Lock()
	if len(r.pending) == 0 {
		r.mu.Unlock()
		return of, false, nil
	}
	bucket := r.pending[0]
	ids := make([]int64, len(bucket.Bars))
	for i, bar := range bucket.Bars {
		ids[i] = r.followed[bar.Key].id
	}
	r.mu.Unlock()

	of = bars.Bucket[int64]{Start: bucket.Start, FeedOK: bucket.FeedOK, Instruments: bucket.Instruments, Bars: make([]bars.Bar[int64], len(ids))}
	for i, bar := range bucket.Bars {
		if ids[i] == 0 {
			if ids[i], err = r.learn(ctx, postgres.CapitalInstrument{Epic: bar.Key, Label: r.followed[bar.Key].Label}); err != nil {
				return of, true, err
			}
		}
		of.Bars[i] = bars.Bar[int64]{Key: ids[i], Start: bar.Start, Bid: bar.Bid, Ask: bar.Ask, Updates: bar.Updates, DelayedMinutes: bar.DelayedMinutes}
	}
	return of, true, nil
}

// learn writes what is known of an instrument, and remembers its id.
func (r *recorder) learn(ctx context.Context, what postgres.CapitalInstrument) (id int64, err error) {
	if id, err = r.store.KeepCapitalInstrument(ctx, what, time.Now()); err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.followed[what.Epic].id = id
	return id, nil
}

// written is the moment before which every bar is in the database.
func (r *recorder) written() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pending) > 0 {
		return time.Unix(r.pending[0].Start, 0)
	}
	return time.Unix(bars.StartOf(time.Now()), 0)
}
