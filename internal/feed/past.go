package feed

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pause"
)

const (
	// betweenAsks is how long goes by from a question about the past to the next: a tenth of what Capital.com takes.
	betweenAsks = time.Second
	// mostEpics is how many instruments are asked about in one run.
	mostEpics = 5
	// A question is about the minutes of a day from opens on, for aWindow: those of any market's own hours, in one day of
	// UTC, and fewer than the thousand that Capital.com gives at most.
	opens   = 8 * time.Hour
	aWindow = 16 * time.Hour
	aDay    = 24 * time.Hour
	// Capital.com is asked about firstBack weeks ago, then twice as long ago each time, as far back as mostBack.
	firstBack = 4
	mostBack  = 512
)

// library is what is asked of Capital.com about the past: capital.Client's, or a test's.
type library interface {
	Market(ctx context.Context, epic string) (capital.Market, error)
	Minutes(ctx context.Context, epic string, from, to time.Time, most int) ([]capital.Candle, error)
}

// looking asks how far back the candles of a minute go, a question at a time.
type looking struct {
	in    library
	now   time.Time
	every time.Duration // from a question to the next
	last  time.Time     // when one last left
}

// reach is how far back those of an instrument go, as far as it is known.
type reach struct {
	epic    string
	market  capital.Market
	unknown string // Capital.com's word for an instrument it does not have

	newest, oldest held           // a day of the last week, and of the oldest one known to have some
	none           time.Time      // the newest day known to have none, once there is one
	first          time.Time      // when the oldest of all begins, once it is found
	priced         int            // how many of the newest have a bid and an ask
	refused        map[string]int // Capital.com's words for the days it refused, which are taken for days without any
}

// held are the candles that a day was found to have.
type held struct {
	day     time.Time
	candles []capital.Candle
}

// reachOf looks for the oldest candle of an instrument: weeks further and further back until one has none, then halfway
// between the two, then through the days from the one to the other. What was found before a failure is given with it.
func (l *looking) reachOf(ctx context.Context, epic string) (r reach, err error) {
	r = reach{epic: epic, refused: map[string]int{}}
	if err := l.turn(ctx); err != nil {
		return r, err
	}
	if r.market, err = l.in.Market(ctx, epic); err != nil {
		r.unknown = wordOf(err)
		if r.unknown != "" {
			err = nil
		}
		return r, err
	}
	// Whether a week has any; ago is how many weeks before the last one.
	has := func(ago int) (bool, error) {
		found, err := l.week(ctx, &r, l.wednesday().AddDate(0, 0, -7*ago))
		switch {
		case err != nil:
			return false, err
		case len(found.candles) == 0:
			r.none = found.day
			return false, nil
		}
		r.oldest = found
		return true, nil
	}
	if any, err := has(0); !any {
		return r, err
	}
	r.newest = r.oldest
	for _, one := range r.newest.candles {
		if !bars.IsMissing(one.Bid.Close) && !bars.IsMissing(one.Ask.Close) {
			r.priced++
		}
	}
	with, without := 0, 0
	for ago := firstBack; without == 0; ago *= 2 {
		if ago > mostBack {
			return r, nil
		}
		any, err := has(ago)
		if err != nil {
			return r, err
		}
		if any {
			with = ago
		} else {
			without = ago
		}
	}
	for without-with > 1 {
		ago := (with + without) / 2
		any, err := has(ago)
		if err != nil {
			return r, err
		}
		if any {
			with = ago
		} else {
			without = ago
		}
	}
	first := r.oldest.candles[0].At
	for at := l.wednesday().AddDate(0, 0, -7*without).Add(aDay); at.Before(first); at = at.Add(aWindow) {
		found, err := l.candles(ctx, &r, at)
		if err != nil {
			return r, err
		}
		if len(found) > 0 {
			first = found[0].At
		}
	}
	r.first = first
	return r, nil
}

// wednesday is the last one that is over: a day in the middle of a week, seldom a holiday.
func (l *looking) wednesday() time.Time {
	today := l.now.UTC().Truncate(aDay)
	return today.AddDate(0, 0, -(int(today.Weekday()-time.Wednesday)+6)%7-1)
}

// week gives the candles of a Wednesday, or of the Tuesday before it when it has none, as on a holiday.
func (l *looking) week(ctx context.Context, r *reach, wednesday time.Time) (found held, err error) {
	for _, day := range []time.Time{wednesday, wednesday.AddDate(0, 0, -1)} {
		found.day = day
		if found.candles, err = l.candles(ctx, r, day.Add(opens)); err != nil || len(found.candles) > 0 {
			return found, err
		}
	}
	return found, nil
}

// candles are those of the minutes from a moment on, for aWindow.
func (l *looking) candles(ctx context.Context, r *reach, from time.Time) ([]capital.Candle, error) {
	if err := l.turn(ctx); err != nil {
		return nil, err
	}
	found, err := l.in.Minutes(ctx, r.epic, from, from.Add(aWindow-time.Minute), int(aWindow/time.Minute))
	if word := wordOf(err); word != "" {
		r.refused[word]++
		return nil, nil
	}
	return found, err
}

// turn waits for that of the next question.
func (l *looking) turn(ctx context.Context) error {
	err := pause.For(ctx, time.Until(l.last.Add(l.every)))
	l.last = time.Now()
	return err
}

// wordOf is Capital.com's own word for what it does not have, "" for any other failure: the login, a limit, silence.
func wordOf(err error) string {
	refusal := (*capital.Error)(nil)
	if !errors.As(err, &refusal) || refusal.Unwrap() != nil || refusal.Code == "None" {
		return ""
	}
	return refusal.Code
}

// said tells what was found.
func (r reach) said() string {
	if r.unknown != "" {
		return fmt.Sprintf("%s: Capital.com does not have it (%s). --search finds its names.", r.epic, r.unknown)
	}
	day := func(of time.Time) string { return of.Format(time.DateOnly) }
	lines := []string{fmt.Sprintf("%s: %s (%s, %s), market %s", r.epic, orNothing(r.market.Name), orNothing(r.market.Type), orNothing(r.market.Currency), statusOf(r.market))}
	say := func(form string, what ...any) { lines = append(lines, fmt.Sprintf("  "+form, what...)) }
	switch {
	case len(r.newest.candles) == 0 && !r.none.IsZero():
		say("no 1-minute candle on %s, nor on the day after", day(r.none))
	case len(r.newest.candles) == 0:
		say("nothing was learnt of its past")
	case !r.first.IsZero():
		say("1-minute candles since %s UTC", r.first.Format("2006-01-02 15:04"))
	case r.none.IsZero():
		say("1-minute candles on %s, the oldest day asked about: they may go further back", day(r.oldest.day))
	default:
		say("1-minute candles on %s and none on %s: the days between are not known", day(r.oldest.day), day(r.none))
	}
	if n := len(r.newest.candles); n > 0 {
		prices := "each with a bid and an ask"
		if r.priced < n {
			prices = fmt.Sprintf("%d of them with a bid and an ask", r.priced)
		}
		say("from 08:00 to 24:00 UTC: %d on %s, %s; %d on %s", n, day(r.newest.day), prices, len(r.oldest.candles), day(r.oldest.day))
	}
	for _, word := range slices.Sorted(maps.Keys(r.refused)) {
		say("Capital.com refused %d of the periods asked about: %s", r.refused[word], word)
	}
	return strings.Join(lines, "\n")
}

func orNothing(text *string) string {
	if text == nil {
		return "-"
	}
	return *text
}
