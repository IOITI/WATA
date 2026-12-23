// Package calendar lists every day that the trader takes no entry, or fewer: the US market's holidays and early closes, the
// dates the configuration says the market is closed on, and the windows around the US releases. The trader decides with the
// same calendars and the same rules; nothing here changes what it does. Weekends are not listed: its hours never open on
// them.
package calendar

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Where the closed dates and the releases are set, by the paths of the configuration's catalog.
const (
	ClosedDatesPath = "trade.rules[market_closed_dates].rule_config.market_closed_dates"
	ReleasesPath    = "trade.rules[macro_news].rule_config.minutes_before"
)

// Settings are what the configuration says of the days.
type Settings struct {
	trading    *time.Location
	hours, day *pyjson.Object // the market_hours and day_trading rules
	news       *pyjson.Object // the macro_news rule's, nil without it
	dates      []any          // the closed ones, as they are written
}

// SettingsOf reads them. trading is the zone WATA's days are counted in.
func SettingsOf(c *config.Config, trading *time.Location) Settings {
	return settingsOf(c.Rule, trading)
}

func settingsOf(rule func(kind string) *pyjson.Object, trading *time.Location) Settings {
	dates, _ := rule("market_closed_dates").Get("market_closed_dates").([]any)
	return Settings{trading: trading, hours: rule("market_hours"), day: rule("day_trading"), news: rule("macro_news"), dates: dates}
}

// Zone is the one the trader reads its hours and its closed dates in: the market_hours rule's, else the trading one.
func (s *Settings) Zone() *time.Location {
	if name, _ := s.hours.Get("timezone").(string); name != "" {
		if zone, err := pytime.Zone(name); err == nil {
			return zone
		}
	}
	return s.trading
}

// ClosedDates are the days the configuration says the market is closed on, written as 25/12/2026, and those that cannot be
// read.
func (s *Settings) ClosedDates() (days []pytime.Date, unreadable []string) {
	unreadable = []string{}
	for _, written := range s.dates {
		if day, is := readDate(written); is {
			days = append(days, day)
		} else {
			unreadable = append(unreadable, pytext.Str(written))
		}
	}
	return days, unreadable
}

func readDate(written any) (pytime.Date, bool) {
	text, is := written.(string)
	if !is {
		return pytime.Date{}, false
	}
	at, err := pytime.Strptime(text, "%d/%m/%Y")
	return pytime.DateOf(at), err == nil
}

func iso(moment float64) string { return pytime.ISO(pytime.FromTimestamp(moment, time.UTC)) }

// EarlyClose says what happens on a day the US market closes early, under the names the pages read: when it closes, when
// entries end (as long before as the risky minutes before a normal end of day) and when what is held is sold (as long
// before as close_position_time is before one), each where the settings say it.
func (s *Settings) EarlyClose(day market.Day) *pyjson.Object {
	said := pyjson.Obj("closes_at", iso(day.Close))
	ends, whole := s.hours.Get("trading_end_hour").(int64)
	hour, known := pyjson.Whole(s.hours.Get("risky_trading_start_hour"))
	minute, too := pyjson.Whole(s.hours.Get("risky_trading_start_minute"))
	if !whole || !known || !too {
		return said
	}
	said.Set("entries_end_at", iso(day.EntriesEnd(int(ends), market.Clock{Hour: int(hour), Minute: int(minute)})))
	if written, _ := s.day.Get("close_position_time").(string); written != "" {
		if sale, err := market.ParseClock(written); err == nil {
			said.Set("sale_at", iso(market.Days().SaleMoment(day.Day, sale, s.Zone(), int(ends))))
		}
	}
	return said
}

// effect is what a block does to its day, the strongest first: a day closed all day is closed whatever else it holds.
type effect int

const (
	closed     effect = iota // no entry all day
	earlyClose               // entries end early, and what is held is sold before the close
	window                   // no entry for minutes around a release
	none                     // a release that is not applied
)

var effects = [...]string{closed: "closed", earlyClose: "early_close", window: "window", none: "none"}

// block is a reason a day is blocked.
type block struct {
	effect effect
	starts float64 // of a release's window
	said   *pyjson.Object
}

// Blocked are the days blocked, the first one first, with where each kind is set and how far each calendar goes. Every
// release is there with the window it has, or would have once applied: the page shows those that are not only when asked.
// link says where a path of the configuration is set.
func Blocked(s Settings, now time.Time, link func(path string) any) *pyjson.Object {
	zone := s.Zone()
	today := pytime.DateOf(now.In(zone))
	days := map[pytime.Date][]block{}
	us, dates := s.addUSDays(days, today), s.addClosedDates(days)
	news := s.addReleases(days, today)

	listed := make([]*pyjson.Object, 0, len(days))
	for _, day := range slices.SortedFunc(maps.Keys(days), pytime.Date.Compare) {
		blocks := days[day]
		slices.SortStableFunc(blocks, func(a, b block) int { return cmp.Or(cmp.Compare(a.effect, b.effect), cmp.Compare(a.starts, b.starts)) })
		said := make([]*pyjson.Object, len(blocks))
		for i, one := range blocks {
			said[i] = one.said
		}
		weekday := int(day.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		listed = append(listed, pyjson.Obj("day", day.String(), "weekday", weekday, "effect", effects[blocks[0].effect], "blocks", said))
	}
	return pyjson.Obj(
		"today", today.String(), "timezone", s.trading.String(), "market_timezone", zone.String(), "us", us,
		"closed_dates", dates.Set("link", link(ClosedDatesPath)), "news", news.Set("link", link(ReleasesPath)), "days", listed,
	)
}

func (s *Settings) addUSDays(days map[pytime.Date][]block, today pytime.Date) *pyjson.Object {
	calendar := market.Days()
	for _, day := range calendar.All() {
		one := block{closed, 0, pyjson.Obj("kind", "us_closed", "name", day.Name)}
		if day.Close != 0 {
			one = block{earlyClose, 0, pyjson.Obj("kind", "us_early_close", "name", day.Name, "close_new_york", day.NewYork)}
			for key, moment := range s.EarlyClose(day).All() {
				one.said.Set(key, moment)
			}
		}
		days[day.Day] = append(days[day.Day], one)
	}
	return pyjson.Obj("readable", true, "until", calendar.Until.String(), "upkeep", orNull(calendar.Upkeep(today)))
}

func (s *Settings) addClosedDates(days map[pytime.Date][]block) *pyjson.Object {
	for _, written := range s.dates {
		if day, is := readDate(written); is {
			_, already := market.Days().Closed(day) // the configuration's are for what the US calendar lacks
			days[day] = append(days[day], block{closed, 0, pyjson.Obj("kind", "config_closed", "written", written, "also_us", already)})
		}
	}
	_, unreadable := s.ClosedDates()
	return pyjson.Obj("count", len(s.dates), "unreadable", unreadable)
}

func (s *Settings) addReleases(days map[pytime.Date][]block, today pytime.Date) *pyjson.Object {
	calendar, rule := market.News(), market.DefaultNewsRule()
	var wrong any
	applied := false
	why := "rule_off"
	if s.news != nil {
		read, err := market.NewsRuleFrom(s.news)
		if applied = err == nil; applied {
			rule, why = read, "not_named"
		} else {
			wrong, why = err.Error(), "rule_error"
		}
	}
	for _, release := range calendar.All() {
		around := rule.Window(release)
		applies := applied && slices.Contains(rule.Kinds, release.Kind)
		one := block{window, around.Start, pyjson.Obj(
			"kind", "release", "event", release.Kind, "covers", release.Covers, "time_new_york", release.NewYork,
			"released_at", iso(release.Moment), "start", iso(around.Start), "end", iso(around.End), "applies", applies,
		)}
		if !applies {
			one.effect = none
			one.said.Set("not_applied", why)
		}
		if rule.FlattenMinutesBefore > 0 { // from then the position monitor sells, or would sell, what is held
			one.said.Set("flat_from", iso(release.Moment-float64(rule.FlattenMinutesBefore*60)))
		}
		days[release.Day] = append(days[release.Day], one)
	}
	kinds, named := market.DefaultKinds, []string{}
	var upkeep any
	if applied {
		kinds, named, upkeep = rule.Kinds, rule.Kinds, orNull(calendar.Upkeep(today, rule.Kinds))
	}
	held := slices.DeleteFunc(slices.Clone(market.Kinds), func(kind string) bool { _, is := calendar.KnownUntil([]string{kind}); return !is })
	return pyjson.Obj(
		"on", s.news != nil, "rule_error", wrong, "events", named, "default_events", market.DefaultKinds, "readable", true, "all_events", held,
		"known_from", dated(calendar.KnownFrom(kinds)), "known_until", dated(calendar.KnownUntil(kinds)), "upkeep", upkeep,
	)
}

func orNull(words string) any {
	if words == "" {
		return nil
	}
	return words
}

func dated(day pytime.Date, known bool) any {
	if !known {
		return nil
	}
	return day.String()
}
