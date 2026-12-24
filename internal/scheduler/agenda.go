package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pytime"
)

// job is something the scheduler does again and again.
type job struct {
	do func(ctx context.Context)
	// next is when it is due after a moment; last is when it was due before, the zero time when the service starts.
	next func(now, last time.Time) time.Time
	due  time.Time
}

// agenda is all of them. One is done at a time, and one whose hour passed while the machine slept is done late, once.
type agenda []*job

// plan sets when each job is first due.
func (a agenda) plan(now time.Time) {
	for _, j := range a {
		j.due = j.next(now, time.Time{})
	}
}

// run does each job when it is due, until ctx ends.
func (a agenda) run(ctx context.Context, log *slog.Logger) {
	for ctx.Err() == nil {
		a.turn(ctx, log)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second): // and not until the next job: the machine's clock may be set meanwhile
		}
	}
}

// turn does the jobs that are due, the one due first before the others, and those of one moment in the agenda's order.
func (a agenda) turn(ctx context.Context, log *slog.Logger) {
	now := pytime.Now()
	due := slices.DeleteFunc(slices.Clone(a), func(j *job) bool { return j.due.After(now) })
	slices.SortStableFunc(due, func(one, other *job) int { return one.due.Compare(other.due) })
	for _, j := range due {
		fault.Guard(log, "A job failed", func() { j.do(ctx) }) // the others are still to come: the day's close is one
		j.due = j.next(pytime.Now(), j.due)
	}
}

// everyMinute is the pace of a job done again a minute after it was.
func everyMinute(now, _ time.Time) time.Time { return now.Add(time.Minute) }

// hour is a time of the day by the clocks of a zone.
type hour struct {
	market.Clock
	zone *time.Location
}

// hourOf reads "21:55", or "9:30" as the configuration takes it too, on which the Python did not start.
func hourOf(text string, zone *time.Location) (hour, error) {
	clock, err := market.ParseClock(strings.TrimSpace(text))
	if err != nil {
		return hour{}, errors.New("Invalid time format for a daily job (valid format is HH:MM(:SS)?)")
	}
	return hour{clock, zone}, nil
}

// daily is the pace of a job done once a day at that hour, by the clocks of its zone whatever they do. Python's schedule
// library counted in hours of UTC: its first turn was an hour off when the service started on the eve of a change of the
// clocks, and it did the job twice on the Saturday before they go back.
func (h hour) daily(now, _ time.Time) time.Time {
	for day := pytime.DateOf(now.In(h.zone)); ; day = day.Add(1) {
		if next := day.Localize(h.Hour, h.Minute, 0, h.zone); next.After(now) {
			return next.UTC()
		}
	}
}
