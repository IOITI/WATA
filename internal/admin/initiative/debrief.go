package initiative

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Debrief writes about the newest weekday whose trading hours are over, once, and hands it to be told.
type Debrief struct {
	Jobs
	Log    *slog.Logger // under src.admin.agent_debrief
	Prompt string
	// Quiet says whether a day had no signal, no trade and no request to Saxo: nothing to write about.
	Quiet func(ctx context.Context, day pytime.Date) (bool, error)
	file  jobFile
}

// NewDebrief is the debrief of an agent's folder.
func NewDebrief(jobs Jobs, prompt string, quiet func(context.Context, pytime.Date) (bool, error), log *slog.Logger) *Debrief {
	return &Debrief{Jobs: jobs, Log: log, Prompt: prompt, Quiet: quiet,
		file: jobFile{path: filepath.Join(jobs.Folder, "debriefs.json"), key: "days", kept: 120}}
}

// QuietIn reads of the book whether a day is quiet. A journal the trader has not made yet holds no signal.
func QuietIn(records *book.Book) func(context.Context, pytime.Date) (bool, error) {
	return func(ctx context.Context, day pytime.Date) (bool, error) {
		days := book.Days{From: &day, To: &day}
		signals, err := records.Received(ctx, days)
		if err != nil && !postgres.NotMade(err) {
			return false, err
		}
		if len(signals) > 0 {
			return false, nil
		}
		for _, read := range []func(context.Context, book.Days) ([]*pyjson.Object, error){records.ClosedPositions, records.Attempts} {
			found, err := read(ctx, days)
			if err != nil || len(found) > 0 {
				return false, err
			}
		}
		return true, nil
	}
}

// Keep looks every quarter of an hour, until ctx is done.
func (d *Debrief) Keep(ctx context.Context) {
	keep(ctx, d.Agent, 15*time.Minute, d.Log, "daily debrief", func(ctx context.Context) error {
		_, err := d.CatchUp(ctx)
		return err
	})
}

// CatchUp asks the day's debrief once the market is closed, and hands it to be told: what is kept of the day, nil when
// there is nothing to keep.
func (d *Debrief) CatchUp(ctx context.Context) (*pyjson.Object, error) {
	if !d.Settings.Debrief.On {
		return nil, nil
	}
	now := d.Now()
	config, err := d.config()
	if err != nil {
		return nil, err
	}
	if downloads.MarketOpen(config, now) {
		return nil, nil
	}
	last, err := hours.DebriefedDay(config, now)
	if err != nil {
		return nil, err
	}
	day := last.String()
	days := d.file.read()
	entry := days.In(day)
	if entry == nil {
		if entry, err = d.write(ctx, last, now); entry == nil || err != nil {
			return nil, err
		}
		days.Set(day, entry)
		if err := d.file.write(days); err != nil {
			return nil, err
		}
	}
	if pyjson.Truthy(entry.Get("conversation")) && !pyjson.Truthy(entry.Get("said")) {
		// Written before the teller told debriefs, or just now: told once it ends (nothing while that is off).
		if d.Settings.Debrief.Telegram {
			if err := d.tell(teller.Note{Conversation: entry.Text("conversation"), Kind: teller.Debrief, Request: new(int), Label: day}); err != nil {
				return nil, err
			}
		}
		entry.Set("said", true)
		days.Set(day, entry)
		if err := d.file.write(days); err != nil {
			return nil, err
		}
	}
	return entry, nil
}

func (d *Debrief) write(ctx context.Context, day pytime.Date, now time.Time) (*pyjson.Object, error) {
	quiet, err := d.Quiet(ctx, day)
	if err != nil {
		d.Log.Info(fmt.Sprintf("The daily debrief of %s waits for the database: %v", day, err))
		return nil, nil //nolint:nilerr // asked again at the next look
	}
	if quiet {
		return pyjson.Obj("at", stamp(now), "conversation", nil, "quiet", true), nil
	}
	conversation, err := d.Agent.Create(ctx, Ask{
		Subject: pyjson.Obj("kind", "day", "id", day.String()), Prompt: d.Prompt, By: "debrief",
		Model: orNil(d.Settings.Debrief.Model), Effort: orNil(d.Settings.Debrief.Effort),
		Debrief: pyjson.Obj("day", day.String(), "max_usd", d.Settings.Debrief.Dollars),
	})
	if refuse.Is(err, refuse.NotPossible) {
		d.Log.Info(fmt.Sprintf("The daily debrief of %s waits: %v", day, err))
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("at", stamp(now), "conversation", conversation, "said", false), nil
}

func orNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}
