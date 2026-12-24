package recorder

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo/stream"
)

const (
	aBar = bars.Seconds * time.Second
	// closeAfter is how long after ten seconds end their bars are closed and written.
	closeAfter = 50 * time.Millisecond
	// mostPending is how many ten seconds are kept while the database does not take them: an hour. Those that are lost
	// after are said as the first is, and every ten minutes.
	mostPending   = 3600 / bars.Seconds
	lostSaidEvery = 600 / bars.Seconds
	// atOnce is how many of them are written before the next ones are closed.
	atOnce = 60
	// How long the database and Telegram have.
	databaseWithin = 8 * time.Second
	telegramWithin = 5 * time.Second
	// recent is how old the last bar may be for the recorder to be recording again.
	recent = 3 * aBar
	// soon is when a search for the turbos is made again, once Saxo did not take the subscriptions.
	soon = 30 * time.Second
	// firstQuote is how long Saxo has to send one of an underlying, before it is said to have none.
	firstQuote = time.Minute
	// volumeWithin is how long Saxo may have fewer subscriptions than were asked for, while they ask for the volume. It
	// closes the stream at each renewal of the login, which is a second of it.
	volumeWithin = 2 * time.Minute
)

// tables is where the prices are written: the database (postgres.DB), or a test's.
type tables interface {
	InstrumentsRecordedSince(ctx context.Context, since time.Time) ([]instrument, error)
	KeepRecorderInstrument(ctx context.Context, i instrument, seenAt time.Time) (id int64, err error)
	WriteRecorderBucket(ctx context.Context, bucket bars.Bucket[int64]) error
	KeepVolumes(ctx context.Context, volumes []postgres.DayVolume) error
	MakeRecorderMonths(ctx context.Context, today pytime.Date) error
	DropRecorderMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error)
}

// prices is where they come from: Saxo's stream (stream.Stream), or a test's.
type prices interface {
	Follow(ctx context.Context, wanted []stream.Subscription) error
	Subscriptions() (active, wanted int)
}

// recorder makes the quotes of the stream into ten-second bars in the database.
//
// What it does never waits for the rest. The stream gives it the quotes as they are read, and waits for it: that is done
// in memory alone (take). A loop wakes at the end of each ten seconds, closes their bars and writes them; while the
// database does not answer they wait, for an hour at most. Another looks for the turbos to record, every few minutes. And
// a recorder that stops must be heard, since a price that is not recorded cannot be asked for later: after a while without
// a bar in the trading hours Telegram is told, and again once it records again.
//
// What Saxo counts as traded on each instrument is recorded too when that is wanted, and comes after the quotes in
// everything: it is written after the bars and apart from them, and a subscription that asks for it and that Saxo does not
// take is asked for again without it.
type recorder struct {
	settings *history.Recorder
	tables   tables
	prices   prices
	find     func(ctx context.Context) ([]instrument, error) // the turbos the trader could buy now
	tell     func(ctx context.Context, text string) error
	log      *slog.Logger
	ofThem   *slog.Logger // what is said of the instruments

	// mu holds what a quote changes, and what is recorded. It is held for a moment only, and never while the network or the
	// database is waited for.
	mu       sync.Mutex
	recorded *recorded
	builder  bars.Builder[key]
	ids      map[key]int64 // in the database; those of the instruments that left stay, whose bars may still wait
	volumes  volumes
	counts   bool // the volume is asked for
	tomorrow bool // it no longer is, and is again once the day changes

	// Of the loop that looks for the turbos alone.
	since         map[key]time.Time // when each instrument was first followed
	unquoted      map[key]bool      // the underlyings said to have no quote
	monthsDropped pytime.Date       // the last day the retention was applied on

	// Of the loop that writes alone, then of the last write.
	pending       []bars.Bucket[key]
	lost          int       // ten seconds that were never written
	barsUntil     time.Time // the end of the last bar written; zero before the first
	failing       string    // what the database says since it takes no bar; "" while it does
	volumeFailing bool
	shortSince    time.Time // since when Saxo has fewer subscriptions than asked; zero while it has them
	openSince     time.Time // since when the turbos should quote; zero while they should not
	silent        bool      // nothing is recorded, and Telegram was told
}

func newRecorder(settings *history.Recorder, underlyings []instrument, log *slog.Logger) *recorder {
	return &recorder{
		settings: settings, log: logging.Named(log, "src.price_recorder.recorder"), ofThem: logging.Named(log, "src.price_recorder.instruments"),
		recorded: newRecorded(settings.Most, underlyings, pytime.DateOf(pytime.Now().In(settings.Zone))),
		ids:      map[key]int64{}, counts: settings.RecordsVolume, since: map[key]time.Time{}, unquoted: map[key]bool{},
	}
}

// take takes the quotes of a subscription as the stream reads them. The next ones wait for it.
func (r *recorder) take(_ context.Context, told stream.Prices) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Stamped here, where the bars are closed too: the ten seconds that are over have every quote stamped before their end.
	at := pytime.Now()
	for _, row := range told.Rows {
		uic, is := pyjson.Whole(row.Get("Uic"))
		of := key{uic, told.Of.AssetType}
		if !is || !r.recorded.has(of) {
			continue
		}
		quote, priced := bars.ReadQuote(row)
		if !priced {
			r.builder.Unquoted(of, at)
			continue
		}
		r.builder.Quoted(of, quote, at)
		// Of an instrument that quotes alone: a total sent with a closed market is the day before's.
		if total, is := VolumeIn(row); r.counts && is {
			r.volumes.note(of, total, at)
		}
	}
	return nil
}

// run records until ctx ends, then writes what is left. The stream runs beside it.
func (r *recorder) run(ctx context.Context) {
	if turbos, err := r.restore(context.WithoutCancel(ctx)); err != nil {
		r.log.Warn("Could not read today's instruments back: " + words(err))
	} else if turbos > 0 {
		r.log.Info(fmt.Sprintf("Recording resumes with the %d turbo(s) already recorded today.", turbos))
	}
	var loops sync.WaitGroup
	loops.Go(func() { r.lookForTurbos(ctx) })
	loops.Go(func() { r.writeEachTenSeconds(ctx) })
	loops.Wait()

	// The bars in progress are closed, and written with the rest.
	r.close(pytime.Now().Add(aBar))
	if err := r.flush(context.WithoutCancel(ctx)); err != nil {
		r.log.Warn("The last bars could not be written: " + words(err))
	}
}

// restore goes on recording the turbos that have bars today, after a restart. It says how many.
func (r *recorder) restore(ctx context.Context) (turbos int, err error) {
	ctx, done := context.WithTimeout(ctx, databaseWithin)
	defer done()
	now := pytime.Now()
	local := now.In(r.settings.Zone)
	_, offset := local.Zone() // that of now, on a day the clocks change too
	year, month, day := local.Date()
	before, err := r.tables.InstrumentsRecordedSince(ctx, time.Date(year, month, day, 0, 0, 0, 0, time.FixedZone("", offset)))
	if err != nil {
		return 0, err
	}
	var found []instrument
	removed := 0
	r.alone(func() {
		for _, one := range before {
			r.ids[keyOf(one)] = one.ID
			if one.Role != anUnderlying {
				found = append(found, one)
			}
		}
		_, removed = r.recorded.add(found, now)
	})
	sayRemoved(r.ofThem, r.settings.Most, removed)
	return len(found), nil
}

// alone does something with what the quotes that come change too.
func (r *recorder) alone(do func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	do()
}

func (r *recorder) lookForTurbos(ctx context.Context) {
	for ctx.Err() == nil {
		next := r.settings.RefreshEvery
		if err := fault.Try(func() error { return r.refresh(ctx) }); err != nil && ctx.Err() == nil {
			// Most likely the subscriptions, and nothing is recorded without them: it is not left for the usual five minutes.
			r.log.Error("Refresh of the instruments failed: " + fault.Told(err))
			next = min(next, soon)
		}
		if pause.For(ctx, next) != nil {
			return
		}
	}
}

// refresh looks for the turbos to record now, and brings the stream and the database in line with them.
func (r *recorder) refresh(ctx context.Context) error {
	now := pytime.Now()
	r.beginDay(now)
	var found []instrument
	err := fault.Try(func() (err error) { found, err = r.find(ctx); return err })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		// Whatever went wrong, what is recorded already goes on being recorded.
		r.log.Warn("Looking for turbos to record failed: " + fault.Told(err))
		found = nil
	}
	// Whatever Saxo makes of the subscriptions: the month's tables are there before the bars, those of the quotes it goes on
	// sending.
	refused := r.prices.Follow(ctx, r.keep(found, now))
	if ctx.Err() != nil {
		return cmp.Or(refused, ctx.Err())
	}
	err = r.upkeep(ctx, now)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		// Tried again at the next one, and by the loop that writes for the ids it needs.
		r.log.Warn("Price history upkeep failed: " + words(err))
	}
	r.sayUnquoted(now)
	return refused
}

// beginDay lets go of the turbos of the day before, once it is over.
func (r *recorder) beginDay(now time.Time) {
	var begins, again bool
	r.alone(func() {
		begins = r.recorded.begins(pytime.DateOf(now.In(r.settings.Zone)))
		if again = begins && r.tomorrow; again {
			r.counts, r.tomorrow = true, false
		}
	})
	if begins {
		r.log.Info("New day: the turbos seen yesterday are no longer recorded.")
		clear(r.unquoted)
	}
	if again {
		r.log.Info("New day: asking Saxo for the volume again.")
	}
}

// keep takes the turbos found, forgets what is no longer recorded, and gives the subscriptions to what is.
func (r *recorder) keep(found []instrument, now time.Time) []stream.Subscription {
	var added, removed, all int
	var wanted []stream.Subscription
	r.alone(func() {
		added, removed = r.recorded.add(found, now)
		r.builder.Retain(r.recorded.has)
		r.volumes.retain(r.recorded.has)
		since := map[key]time.Time{}
		for _, one := range r.recorded.all() {
			of := keyOf(one)
			since[of] = cmp.Or(r.since[of], pytime.Now())
		}
		r.since, all = since, len(since)
		wanted = r.recorded.subscriptions(r.fields())
	})
	sayRemoved(r.ofThem, r.settings.Most, removed)
	if added > 0 {
		r.log.Info(fmt.Sprintf("Recording %d more instrument(s), %d in all.", added, all))
	}
	return wanted
}

func sayRemoved(log *slog.Logger, most, removed int) {
	if removed > 0 {
		log.Warn(fmt.Sprintf(
			"More than %d instruments to record: stopped recording the %d turbos seen longest ago (%s.max_instruments).", most, removed, section))
	}
}

// fields are what is asked of Saxo: the quotes, and the volume while it is wanted. mu is held.
func (r *recorder) fields() []string {
	if r.counts {
		return []string{"Quote", VolumeFields}
	}
	return []string{"Quote"}
}

// upkeep makes the room of the months to come, describes the instruments recorded, and applies the retention once a day.
func (r *recorder) upkeep(ctx context.Context, now time.Time) error {
	within := func(does func(ctx context.Context) error) error {
		ctx, done := context.WithTimeout(ctx, databaseWithin)
		defer done()
		return does(ctx)
	}
	today, months := pytime.DateOf(now), r.settings.MonthsKept
	if err := within(func(ctx context.Context) error { return r.tables.MakeRecorderMonths(ctx, today) }); err != nil {
		return err
	}
	r.mu.Lock()
	all := r.recorded.all()
	r.mu.Unlock()
	of := make([]key, len(all))
	for i, one := range all {
		of[i] = keyOf(one)
	}
	if err := within(func(ctx context.Context) error { return r.learn(ctx, of, now) }); err != nil {
		return err
	}
	if months == 0 || r.monthsDropped == today {
		return nil
	}
	var dropped []string
	err := within(func(ctx context.Context) (err error) {
		dropped, err = r.tables.DropRecorderMonths(ctx, today, months)
		return err
	})
	if err != nil {
		return err
	}
	r.monthsDropped = today
	if len(dropped) > 0 {
		r.log.Info(fmt.Sprintf("Retention of %d month(s): removed %s.", months, strings.Join(dropped, ", ")))
	}
	return nil
}

// learn writes what is known of instruments, seen at a moment, and remembers their ids. Nothing is known of one that is no
// longer recorded.
func (r *recorder) learn(ctx context.Context, of []key, seenAt time.Time) error {
	for _, one := range of {
		r.mu.Lock()
		described, is := r.recorded.get(one)
		r.mu.Unlock()
		if !is {
			continue
		}
		id, err := r.tables.KeepRecorderInstrument(ctx, described, seenAt)
		if err != nil {
			return err
		}
		r.mu.Lock()
		r.ids[one] = id
		r.mu.Unlock()
	}
	return nil
}

// sayUnquoted says, once a day in the trading hours, which underlyings Saxo sends no quote for.
func (r *recorder) sayUnquoted(now time.Time) {
	if !r.settings.TradingAt(now) {
		return
	}
	at := pytime.Now()
	var silent []instrument
	r.alone(func() {
		for _, one := range r.recorded.underlyings {
			if of := keyOf(one); !r.unquoted[of] && !r.builder.HasQuote(of) && at.Sub(r.since[of]) >= firstQuote {
				r.unquoted[of] = true
				silent = append(silent, one)
			}
		}
	})
	for _, one := range silent {
		name := "the underlying"
		for _, known := range []*string{one.Symbol, one.Description} {
			if known != nil && *known != "" {
				name = *known
			}
		}
		r.log.Warn(fmt.Sprintf(
			"Saxo sends no quote for %s (UIC %d, %s): the index of %s is not being recorded. Look for an instrument your account gets prices for with "+
				"`python -m src.price_recorder.probe --keywords ...` and name it in %s.instruments.", name, one.UIC, one.AssetType, one.Index, section))
	}
}

func (r *recorder) writeEachTenSeconds(ctx context.Context) {
	for {
		now := pytime.Now()
		ends := time.Unix(bars.StartOf(now)+bars.Seconds, 0)
		if pause.For(ctx, ends.Sub(now)+closeAfter) != nil {
			return
		}
		for _, one := range []struct {
			does   func(context.Context)
			failed string
		}{
			{r.writeClosed, "Writing the bars failed"}, {r.writeVolumes, "Writing the volume failed"},
			{r.watchVolume, "Watching the volume's subscriptions failed"}, {r.beHeard, "The watch over what is recorded failed"},
		} {
			fault.Guard(r.log, one.failed, func() { one.does(ctx) })
			if ctx.Err() != nil {
				return
			}
		}
	}
}

// close closes the ten seconds that are over at a moment: their bars wait to be written.
func (r *recorder) close(at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending = append(r.pending, r.builder.CloseUntil(at)...)
}

// writeClosed closes the ten seconds that are over, and writes what waits. What fails is tried again at the next ones.
func (r *recorder) writeClosed(ctx context.Context) {
	r.close(pytime.Now())
	if over := len(r.pending) - mostPending; over > 0 {
		r.pending = slices.Delete(r.pending, 0, over)
		before := r.lost
		r.lost += over
		if before == 0 || before/lostSaidEvery != r.lost/lostSaidEvery {
			r.log.Error(fmt.Sprintf("The database has been unavailable for too long: bars are being lost (%d bucket(s) since start).", r.lost))
		}
	}
	if len(r.pending) == 0 {
		return
	}
	err := r.flush(ctx)
	if ctx.Err() != nil {
		return // the last write is still to come
	}
	before := r.failing
	r.failing = ""
	if err != nil {
		r.failing = postgres.Said(err)
	}
	switch {
	case r.failing != "" && before == "":
		r.log.Warn("Bars could not be written, they are kept for later: " + r.failing)
	case r.failing == "" && before != "":
		r.log.Info("The database answers again: the bars kept meanwhile are being written.")
	}
}

// flush writes the ten seconds that wait, oldest first, each kept until it is written: its bars, then the row that says
// they are.
func (r *recorder) flush(ctx context.Context) error {
	ctx, done := context.WithTimeout(ctx, databaseWithin)
	defer done()
	for range min(len(r.pending), atOnce) {
		bucket, err := r.byID(ctx, r.pending[0])
		if err != nil {
			return err
		}
		if err := r.tables.WriteRecorderBucket(ctx, bucket); err != nil {
			return err
		}
		r.pending = slices.Delete(r.pending, 0, 1)
		if ends := time.Unix(bucket.Start+bars.Seconds, 0); len(bucket.Bars) > 0 && ends.After(r.barsUntil) {
			r.barsUntil = ends
		}
	}
	return nil
}

// byID gives ten seconds with their bars by the ids of their instruments. The bar of one that left what is recorded before
// it could be described cannot be written.
func (r *recorder) byID(ctx context.Context, bucket bars.Bucket[key]) (bars.Bucket[int64], error) {
	var missing []key
	r.mu.Lock()
	for _, bar := range bucket.Bars {
		if _, known := r.ids[bar.Key]; !known {
			missing = append(missing, bar.Key)
		}
	}
	r.mu.Unlock()
	of := bars.Bucket[int64]{Start: bucket.Start, FeedOK: bucket.FeedOK, Instruments: bucket.Instruments}
	if err := r.learn(ctx, missing, pytime.Now()); err != nil {
		return of, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, bar := range bucket.Bars {
		if id, known := r.ids[bar.Key]; known {
			of.Bars = append(of.Bars, bars.Bar[int64]{Key: id, Start: bar.Start, Bid: bar.Bid, Ask: bar.Ask, Updates: bar.Updates, DelayedMinutes: bar.DelayedMinutes})
		}
	}
	return of, nil
}

// takeVolumes takes the totals that changed of the instruments whose id is known, and gives them as their rows too.
func (r *recorder) takeVolumes() (taken map[key]traded, rows []postgres.DayVolume) {
	r.mu.Lock()
	defer r.mu.Unlock()
	taken = r.volumes.take(func(of key) bool {
		_, known := r.ids[of]
		return known
	})
	for of, change := range taken {
		rows = append(rows, postgres.DayVolume{Instrument: r.ids[of], At: bars.StartOf(change.at), Total: change.total})
	}
	return taken, rows
}

// writeVolumes writes the totals that changed. Whatever happens here costs no bar, and nothing is tried while the database
// takes no bar either. The total of an instrument waits until its first bar is written, and its id known.
func (r *recorder) writeVolumes(ctx context.Context) {
	if r.failing != "" {
		return
	}
	taken, rows := r.takeVolumes()
	if len(rows) == 0 {
		return
	}
	slices.SortFunc(rows, func(a, b postgres.DayVolume) int { return cmp.Compare(a.Instrument, b.Instrument) })
	writing, done := context.WithTimeout(ctx, databaseWithin)
	defer done()
	err := r.tables.KeepVolumes(writing, rows)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		r.alone(func() { r.volumes.giveBack(taken) })
		if !r.volumeFailing {
			r.log.Warn("The volume could not be written, it is kept for later: " + words(err))
		}
	}
	r.volumeFailing = err != nil
}

// watchVolume sees that asking for the volume does not cost the quotes: while Saxo has had fewer subscriptions than were
// asked for, for too long and whatever the reason, the quotes are asked for alone.
func (r *recorder) watchVolume(ctx context.Context) {
	active, wanted := r.prices.Subscriptions()
	alone, short := r.withoutVolume(active, wanted, pytime.Now())
	if !short {
		return
	}
	err := r.prices.Follow(ctx, alone)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		// The next search for the turbos asks for them again, without the volume.
		r.log.Error("Could not ask Saxo for the quotes alone: " + err.Error())
	}
	again := "no longer asked for until the recorder restarts (" + section + ".record_volume)."
	r.mu.Lock()
	switch {
	case r.tomorrow:
		again = "asked for again tomorrow."
	case r.counts: // the day changed while Saxo was asked
		again = "asked for again, a new day having begun."
	}
	r.mu.Unlock()
	r.say(ctx, fmt.Sprintf("WATA price recorder: Saxo did not take the subscriptions that ask for the volume for %d min. "+
		"The quotes are asked for alone, as before; the volume is %s", int(volumeWithin.Minutes()), again))
}

// withoutVolume notes how many subscriptions there are for those wanted, and gives those to the quotes alone once there have
// been too few for too long.
func (r *recorder) withoutVolume(active, wanted int, at time.Time) (alone []stream.Subscription, short bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case !r.counts:
		return nil, false
	case active >= wanted:
		r.shortSince = time.Time{}
	case r.shortSince.IsZero():
		r.shortSince = at
	}
	if r.shortSince.IsZero() || at.Sub(r.shortSince) < volumeWithin {
		return nil, false
	}
	r.counts, r.shortSince = false, time.Time{}
	// While the market is closed nothing was lost by trying, and it is tried again the next day. In the trading hours it may
	// have cost quotes: not again by itself.
	r.tomorrow = !r.settings.TradingAt(at)
	return r.recorded.subscriptions(r.fields()), true
}

// beHeard tells Telegram when nothing has been recorded for a while in the trading hours, and once it records again.
func (r *recorder) beHeard(ctx context.Context) {
	at := pytime.Now()
	open := r.settings.TradingAt(at)
	switch {
	case !open:
		r.openSince = time.Time{} // silence is then the normal state: nothing to count
	case r.openSince.IsZero():
		r.openSince = at
	}
	if r.silent {
		if !r.barsUntil.IsZero() && at.Sub(r.barsUntil) <= recent {
			r.silent = false
			r.say(ctx, "WATA price recorder: recording again.")
		}
		return
	}
	since := r.openSince
	if r.barsUntil.After(since) {
		since = r.barsUntil
	}
	if silence := at.Sub(since); open && silence >= r.settings.AlertAfter {
		r.silent = true
		r.say(ctx, fmt.Sprintf(
			"WATA price recorder: nothing recorded for %d min, %s. These prices cannot be fetched later.", int(silence/time.Minute), r.whySilent()))
	}
}

func (r *recorder) whySilent() string {
	if r.failing != "" {
		return fmt.Sprintf("the database does not take the bars (%s); %d bucket(s) are waiting", r.failing, len(r.pending))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.recorded.len() == 0 {
		return "no instrument to record was found"
	}
	return "no quote is arriving from Saxo"
}

func (r *recorder) say(ctx context.Context, text string) {
	r.log.Warn(text)
	telling, done := context.WithTimeout(ctx, telegramWithin)
	defer done()
	if err := r.tell(telling, text); err != nil && ctx.Err() == nil {
		r.log.Warn("The Telegram notification could not be sent: " + words(err))
	}
}

// words are those of an error of the database or of Telegram's way, as the recorder's lines say it. A time that ran out has
// none.
func words(err error) string {
	if postgres.Failed(err) {
		_, text := postgres.Words(err)
		return text
	}
	_, text := logging.Words(err)
	return text
}
