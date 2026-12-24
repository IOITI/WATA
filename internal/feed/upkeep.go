package feed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// How often the state of the markets is asked for, and their descriptions again.
	marketsEvery   = time.Minute
	describedEvery = 6 * time.Hour
	// Capital.com's own minutes are asked for each minute, a few seconds after it ended there, and the last ten of them
	// again until they settle.
	minutesEvery = time.Minute
	minutesAfter = 5 * time.Second
	minutesBack  = 10
	// The tables' partitions, the retentions and the day files are looked at each hour. A day is written in its file once
	// everything until a while after its end is in the database.
	upkeepEvery = time.Hour
	dayAfter    = 2 * time.Minute
	quotesEvery = time.Minute
)

// beside does what is done every so often beside the bars, each in a goroutine of its own, until ctx ends: none of them
// can delay a bar.
func (r *recorder) beside(ctx context.Context) {
	every := func(what string, often, first time.Duration, do func(context.Context) error, failed *string) {
		r.others.Go(func() { r.repeat(ctx, what, often, first, do, failed) })
	}
	every("markets", marketsEvery, 0, r.lookAtMarkets, &r.marketsErr)
	every("upkeep", upkeepEvery, 0, r.upkeep, nil)
	if r.settings.Minutes {
		next := time.Now().Truncate(time.Minute).Add(time.Minute + minutesAfter)
		every("minutes", minutesEvery, time.Until(next), r.fetchMinutes, &r.minutesErr)
	}
	if r.quotes != nil {
		every("quotes", quotesEvery, 0, func(context.Context) error { r.quotes.write(); return nil }, nil)
	}
}

// repeat does something every so often until ctx ends, for the first time after a while. What fails is said, kept in
// failed when there is one, and done again at the next turn.
func (r *recorder) repeat(ctx context.Context, what string, often, first time.Duration, do func(context.Context) error, failed *string) {
	keep := func(why string) {
		if failed != nil {
			r.mu.Lock()
			defer r.mu.Unlock()
			*failed = why
		}
	}
	for wait := first; pause.For(ctx, wait) == nil; {
		wait = often
		err := fault.Try(func() error { return do(ctx) })
		refused := (*capital.Error)(nil)
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			keep("")
		case errors.Is(err, capital.ErrLoginRefused):
			// Said by the state and to Telegram; the stream tries again when Capital.com allows it.
			r.log.Info(what + ": " + words(err))
		case errors.Is(err, capital.ErrSlowDown) && errors.As(err, &refused):
			r.log.Warn(fmt.Sprintf("Capital.com asks to slow down (%s): %s waits longer.", refused.Code, what))
			wait *= 3
		case errors.As(err, &refused), met(err):
			why := r.scrub(orKind(err))
			keep(why)
			r.log.Warn(fmt.Sprintf("Capital.com feed, %s: %s", what, why))
		default:
			said := words(err)
			if _, is := errors.AsType[*fault.Fault](err); is {
				said = fault.Told(err)
			}
			r.log.Error(fmt.Sprintf("Capital.com feed, %s failed: %s", what, r.scrub(said)))
		}
	}
}

// met says whether an error is one of those met in a normal day: a time that ran out, the network's or the disk's. What
// the database says once it was reached is not.
func met(err error) bool {
	kind, _ := logging.Words(err)
	called, _ := kindAndWords(err)
	return kind != "" && kind == called
}

// lookAtMarkets asks for the state of every market, and first for the description of those that are not known, or were
// not described for six hours.
func (r *recorder) lookAtMarkets(ctx context.Context) error {
	now := time.Now()
	due := r.describedAt.IsZero() || now.Sub(r.describedAt) >= describedEvery
	all := true
	for _, one := range r.settings.Instruments {
		if r.followed[one.Epic].described && !due {
			continue
		}
		err := r.describe(ctx, one)
		switch {
		case err == nil:
		case ctx.Err() != nil, errors.Is(err, capital.ErrLoginRefused):
			return err
		default:
			all = false
			r.log.Warn(fmt.Sprintf("The description of %s could not be read: %s", one.Epic, r.scrub(orKind(err))))
		}
	}
	if due && all {
		r.describedAt = now
	}
	asking, done := context.WithTimeout(ctx, capitalWithin)
	defer done()
	markets, err := r.market.Markets(asking, r.settings.Epics())
	if err != nil {
		return err
	}
	for _, one := range r.settings.Instruments {
		if status := markets[one.Epic].Status; status != nil {
			r.setStatus(one.Epic, *status)
		}
	}
	return nil
}

// describe asks for the description of an instrument and records it, which gives its id.
func (r *recorder) describe(ctx context.Context, one capital.Instrument) error {
	asking, asked := context.WithTimeout(ctx, capitalWithin)
	defer asked()
	said, err := r.market.Market(asking, one.Epic)
	if err != nil {
		return err
	}
	hours, err := capital.ReadHours(said.OpeningHours)
	if err != nil {
		return err
	}
	of := r.followed[one.Epic]
	r.mu.Lock()
	of.hours, of.name = hours, said.Name
	r.mu.Unlock()
	if said.Status != nil {
		r.setStatus(one.Epic, *said.Status)
	}
	writing, written := context.WithTimeout(ctx, databaseWithin)
	defer written()
	_, err = r.learn(writing, postgres.CapitalInstrument{
		Epic: one.Epic, Label: one.Label, Name: said.Name, Type: said.Type, Currency: said.Currency,
		Decimals: said.Decimals, OpeningHours: said.OpeningHours,
	})
	of.described = of.described || err == nil
	return err
}

// setStatus takes the state Capital.com gives of a market. One that closes has no bar until it quotes again: the one in
// progress keeps what it had.
func (r *recorder) setStatus(epic, status string) {
	of, changed := r.followed[epic], false
	r.alone(func() {
		at := received()
		before := of.status
		of.status, of.statusAt = &status, at
		if status != capital.Tradeable && (before == nil || *before == capital.Tradeable) {
			r.builder.Unquoted(epic, at)
			of.forming.stop(bars.StartOf(at))
			if r.quotes != nil {
				r.quotes.closed(of.Label, milliseconds(at)) // which the bars need to be made again from the quotes
			}
		}
		if changed = before == nil || *before != status; changed {
			r.live.state(epic, status)
		}
	})
	if changed {
		r.log.Info(fmt.Sprintf("Capital.com market of %s: %s.", epic, status))
	}
}

// fetchMinutes keeps Capital.com's candles of the last minutes, without that of the minute in progress.
func (r *recorder) fetchMinutes(ctx context.Context) error {
	now := time.Now().UTC().Truncate(time.Minute)
	var kept []postgres.CapitalMinute
	for _, one := range r.recorded() {
		asking, done := context.WithTimeout(ctx, capitalWithin)
		candles, err := r.market.Minutes(asking, one.Epic, now.Add(-minutesBack*time.Minute), now.Add(-time.Second), minutesBack+2)
		done()
		if err != nil {
			return err
		}
		for _, candle := range candles {
			if candle.At.Before(now) {
				kept = append(kept, postgres.CapitalMinute{Instrument: one.id, Start: candle.At.Unix(), Bid: candle.Bid, Ask: candle.Ask, Volume: candle.Volume})
			}
		}
	}
	if len(kept) > 0 {
		writing, done := context.WithTimeout(ctx, databaseWithin)
		defer done()
		if err := r.store.KeepCapitalMinutes(writing, kept); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.minutesAt = time.Now()
	return nil
}

// recorded are the instruments that are known to the database.
func (r *recorder) recorded() []recorded {
	r.mu.Lock()
	defer r.mu.Unlock()
	var known []recorded
	for _, one := range r.settings.Instruments {
		if of := r.followed[one.Epic]; of.id != 0 {
			known = append(known, recorded{Instrument: one, id: of.id, name: of.name})
		}
	}
	return known
}

// upkeep makes the partitions of this month and of the next, applies the retentions once a day, and writes the files of
// the days that are over.
func (r *recorder) upkeep(ctx context.Context) error {
	today := pytime.DateOf(time.Now().UTC())
	making, made := context.WithTimeout(ctx, databaseWithin)
	defer made()
	if err := r.store.MakeCapitalMonths(making, today); err != nil {
		return err
	}
	if months := r.settings.MonthsKept; months > 0 && r.monthsDropped != today {
		dropping, done := context.WithTimeout(ctx, databaseWithin)
		defer done()
		dropped, err := r.store.DropCapitalMonths(dropping, today, months)
		if err != nil {
			return err
		}
		r.monthsDropped = today
		if len(dropped) > 0 {
			r.log.Info(fmt.Sprintf("Retention of %d month(s): removed %s.", months, strings.Join(dropped, ", ")))
		}
	}
	if r.days == nil {
		return nil
	}
	var oldest pytime.Date // every day is kept
	if days := r.settings.DayFilesKept; days > 0 {
		oldest = today.Add(-days)
		if r.daysRemoved != today {
			removed, err := removeDays(r.settings.Folder, oldest)
			if err != nil {
				return err
			}
			r.daysRemoved = today
			if removed > 0 {
				r.log.Info(fmt.Sprintf("Retention of %d day(s) of day files: %d removed.", days, removed))
			}
		}
	}
	if r.databaseSays() != "" {
		return nil
	}
	return r.days.write(ctx, r.recorded(), r.written().Add(-dayAfter), oldest)
}
