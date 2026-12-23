package health

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Database is where the services write what they say of themselves.
type Database struct{ *postgres.DB }

// Beats are those of the services that beat, by their entries' ids.
func (db Database) Beats(ctx context.Context) (map[string]Beat, error) {
	rows, err := db.Objects(ctx, "SELECT service, beat_at, figures FROM service_heartbeat")
	beats := make(map[string]Beat, len(rows))
	for _, row := range rows {
		service, _ := row.Get("service").(string)
		at, _ := row.Get("beat_at").(time.Time)
		figures, _ := row.Get("figures").(*pyjson.Object)
		beats[service] = Beat{at, figures}
	}
	return beats, err
}

// Recorded is when the last ten seconds that the price recorder wrote began, and how many bars they had: the zero moment
// when it never wrote any.
func (db Database) Recorded(ctx context.Context) (at time.Time, bars int, err error) {
	last, err := db.Object(ctx, "SELECT ts, bars FROM price_recorder_coverage ORDER BY ts DESC LIMIT 1")
	at, _ = last.Get("ts").(time.Time)
	many, _ := last.Get("bars").(int64)
	return at, int(many), err
}

// Feed and Engine are what the Capital.com feed and the TA engine last wrote, nil before they first did.
func (db Database) Feed(ctx context.Context) (*Sign, error) {
	return db.sign(ctx, "SELECT updated_at, state, detail, figures FROM capital_feed_state WHERE id = 1")
}

// Engine is Feed's of the TA engine.
func (db Database) Engine(ctx context.Context) (*Sign, error) {
	return db.sign(ctx, "SELECT updated_at, state, detail, figures FROM ta_engine_state WHERE id = 1")
}

func (db Database) sign(ctx context.Context, sql string) (*Sign, error) {
	row, err := db.Object(ctx, sql)
	if row == nil {
		return nil, err
	}
	last := &Sign{}
	last.At, _ = row.Get("updated_at").(time.Time)
	last.State, _ = row.Get("state").(string)
	last.Detail, _ = row.Get("detail").(string)
	last.Figures, _ = row.Get("figures").(*pyjson.Object)
	return last, nil
}

const noDatabase = "The database is unavailable"

// AtFeed looks at the Capital.com feed, once its settings say whether it is on.
func AtFeed(on func() (bool, error), db Database) Look { return ofSigned(feed, on, db.Feed, FeedState) }

// AtEngine looks at the TA engine. watched says what its monitor found wrong while it runs, "" for nothing.
func AtEngine(on func() (bool, error), db Database, watched func(context.Context) string) Look {
	look := ofSigned(engine, on, db.Engine, EngineState)
	return func(ctx context.Context) (Entry, bool) {
		entry, is := look(ctx)
		if is && entry.Status == OK {
			if wrong := watched(ctx); wrong != "" {
				entry = entry.is(Warning, wrong)
			}
		}
		return entry, is
	}
}

func ofSigned(entry Entry, on func() (bool, error), last func(context.Context) (*Sign, error), judge func(bool, *Sign, time.Time) (Status, string)) Look {
	return func(ctx context.Context) (Entry, bool) {
		if is, err := on(); err != nil {
			return entry.is(Down, "Invalid configuration: "+err.Error()), true
		} else if !is {
			return Entry{}, false
		}
		sign, err := last(ctx)
		if err != nil {
			return entry.is(Unknown, noDatabase), true
		}
		status, detail := judge(true, sign, pytime.Now())
		if status == Disabled {
			status = Down // it is on in the configuration, and says that it is off
		}
		return entry.is(status, detail), true
	}
}

// AtRecorder looks at the price recorder, whose settings say whether it is on, and at a moment, whether prices are
// expected.
func AtRecorder(settings func() (on bool, trading func(time.Time) bool, err error), db Database) Look {
	return func(ctx context.Context) (Entry, bool) {
		on, trading, err := settings()
		if err != nil {
			return recorder.is(Down, "Invalid configuration: "+err.Error()), true
		}
		if !on {
			return Entry{}, false
		}
		at, bars, err := db.Recorded(ctx)
		if err != nil {
			return recorder.is(Unknown, noDatabase), true
		}
		now := pytime.Now()
		return recorder.is(RecorderState(at, bars, trading(now), now)), true
	}
}

// AtNews looks at the calendar of the US releases, when the trader keeps entries away from them.
func AtNews(c *config.Config, zone *time.Location) Look {
	set := c.Rule("macro_news")
	return func(context.Context) (Entry, bool) {
		if set == nil {
			return Entry{}, false
		}
		kinds := market.DefaultKinds
		if rule, err := market.NewsRuleFrom(set); err == nil {
			kinds = rule.Kinds
		}
		return newsEntry(market.News(), pytime.DateOf(time.Now().In(zone)), kinds), true
	}
}

// AtDays looks at the calendar of the US market's days.
func AtDays(zone *time.Location) Look {
	return func(context.Context) (Entry, bool) {
		return daysEntry(market.Days(), pytime.DateOf(time.Now().In(zone))), true
	}
}

// AtBackups looks at what the night's dump of the database left in its folder.
func AtBackups(folder string, zone *time.Location) Look {
	return func(context.Context) (Entry, bool) {
		last, err := jsonfile.Object(filepath.Join(folder, "last.json"))
		if err != nil && !os.IsNotExist(err) {
			last = &pyjson.Object{}
		}
		return backupsEntry(last, time.Now(), zone), true
	}
}
