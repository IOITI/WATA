package initiative

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// late is how long after the trading start a briefing is still worth writing; later, the day goes without one.
const late = time.Hour

// Briefing writes about each trading day before it begins, or says on Telegram that the market is closed that day.
type Briefing struct {
	Jobs
	Log    *slog.Logger // under src.admin.agent_briefing
	Prompt string
	file   jobFile
}

// NewBriefing is the briefing of an agent's folder.
func NewBriefing(jobs Jobs, prompt string, log *slog.Logger) *Briefing {
	return &Briefing{Jobs: jobs, Log: log, Prompt: prompt,
		file: jobFile{path: filepath.Join(jobs.Folder, "briefings.json"), key: "days", kept: 120}}
}

// window is the trading day whose briefing may be written now (its day in the trading timezone) and its trading start,
// or false: a weekend, or not that time.
func window(config *pyjson.Object, now time.Time, before int) (day pytime.Date, start time.Time, open bool, err error) {
	trading, err := hours.Of(config)
	if err != nil {
		return day, start, false, err
	}
	if trading.Start < 0 || trading.Start > 23 {
		return day, start, false, fmt.Errorf("hour must be in 0..23")
	}
	date := pytime.DateOf(now.In(trading.Zone))
	start = date.At(trading.Start, 0, 0, trading.Zone)
	// The wall clock's minutes before, as Python takes them.
	wall := time.Date(2000, 1, 2, trading.Start, -before, 0, 0, time.UTC)
	opens := date.Add(wall.Day()-2).At(wall.Hour(), wall.Minute(), 0, trading.Zone)
	after := date.At(trading.Start+int(late/time.Hour), 0, 0, trading.Zone)
	if date.Weekend() || now.Before(opens) || !now.Before(after) {
		return day, start, false, nil
	}
	zone, err := hours.Zone(config)
	if err != nil {
		return day, start, false, err
	}
	return pytime.DateOf(start.In(zone)), after.Add(-late), true, nil
}

// closedToday is why the market is closed on a day, "" when it is not: the configuration's closed dates, or the US
// market's calendar.
func closedToday(config *pyjson.Object, day pytime.Date, start time.Time) string {
	for _, rule := range config.In("trade").Objects("rules") {
		if rule.Get("rule_type") != "market_closed_dates" {
			continue
		}
		dates := rule.In("rule_config").List("market_closed_dates")
		if slices.Contains(dates, any(day.Format("02/01/2006"))) {
			return "a closed date of the configuration"
		}
		break
	}
	if closed, is := market.Days().Closed(market.NewYorkDay(float64(start.Unix()))); is {
		return fmt.Sprintf("the US market is closed (%s)", closed.Name)
	}
	return ""
}

// Keep looks every minute, until ctx is done.
func (b *Briefing) Keep(ctx context.Context) {
	keep(ctx, b.Agent, time.Minute, b.Log, "morning briefing", func(ctx context.Context) error {
		_, err := b.CatchUp(ctx)
		return err
	})
}

// CatchUp asks the day's briefing once in its window, and hands it to be told: what is kept of the day, nil outside the
// window or while it waits.
func (b *Briefing) CatchUp(ctx context.Context) (*pyjson.Object, error) {
	if !b.Settings.Briefing.On {
		return nil, nil
	}
	now := b.Now()
	config, err := b.config()
	if err != nil {
		return nil, err
	}
	day, start, open, err := window(config, now, b.Settings.Before)
	if err != nil || !open {
		return nil, err
	}
	if found := b.file.read().In(day.String()); found != nil {
		return found, nil
	}
	var entry *pyjson.Object
	if closed := closedToday(config, day, start); closed != "" {
		entry = pyjson.Obj("at", stamp(now), "conversation", nil, "closed", closed)
		if b.Settings.Briefing.Telegram {
			said := fmt.Sprintf("☀️ WATA, %s: %s. Nothing is traded today.", day.Format("Mon 02 Jan"), closed)
			if err := b.tell(teller.Note{Kind: teller.Line, Text: said}); err != nil {
				return nil, err
			}
		}
	} else {
		conversation, err := b.Agent.Create(ctx, Ask{
			Subject: pyjson.Obj("kind", "briefing", "id", day.String()), Prompt: b.Prompt, By: "briefing",
			Model: pyjson.TextOrNull(b.Settings.Briefing.Model), Effort: pyjson.TextOrNull(b.Settings.Briefing.Effort),
			Job: pyjson.Obj("kind", "briefing", "day", day.String(), "max_usd", b.Settings.Briefing.Dollars, "backtests", 0,
				"title", "Briefing of "+day.Format("Mon 02 Jan 2006")),
		})
		if refuse.Is(err, refuse.NotPossible) {
			b.Log.Info(fmt.Sprintf("The morning briefing of %s waits: %v", day, err))
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		entry = pyjson.Obj("at", stamp(now), "conversation", conversation)
		if b.Settings.Briefing.Telegram {
			if err := b.tell(teller.Note{Conversation: conversation, Kind: teller.Briefing, Request: new(int), Label: day.String()}); err != nil {
				return nil, err
			}
		}
	}
	return entry, b.file.put(day.String(), entry)
}
