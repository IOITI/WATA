package monitor

import (
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// closeGrace is how many seconds the day's own sale, which the scheduler asks for, has before the monitor sells what is
// still held.
const closeGrace = 60

// settings are what the operator decided of the positions held, as WATA's rules take it.
type settings struct {
	exits    rules.Exits
	hours    rules.Hours
	trading  *time.Location   // the clock of the messages, and of the days
	sale     market.Clock     // when what is held is sold at the end of a day, on the clock of the hours
	news     *market.NewsRule // nil when nothing is sold before a US release
	releases *market.NewsCalendar

	waits   bool   // a position just bought is judged from Saxo's next quote alone
	between bool   // positions are judged on the index between Saxo's quotes
	epic    string // that index, "" when there is none to follow

	enough   pynum.Number // the day's result, in percent, its report is asked early at
	cooldown pynum.Number // how many minutes no position is opened for after a loss: only said here

	pace pace
}

// pace is how often things come round (trade.config.general.streaming).
type pace struct {
	prices             time.Duration // Saxo tells what changed
	login              time.Duration // the stream is given a new token
	again, againAtMost time.Duration // the stream, lost, is opened again, a longer wait each time
	reconcile          time.Duration // the rows are set against Saxo
	values             time.Duration // the prices are copied for the admin; 0 for never
}

func settingsOf(c *config.Config) (*settings, error) {
	for _, name := range [...]string{"allowed_indices", "market_closed_dates", "day_trading", "signal_validation", "market_hours"} {
		if c.Rule(name) == nil {
			return nil, fmt.Errorf("Rule with type '%s' not found in the configuration.", name) //nolint:staticcheck // the services' sentence
		}
	}
	trading, err := pytime.Zone(c.Text("trade.config.general.timezone", "Europe/Paris"))
	if err != nil {
		return nil, err
	}
	day, held := c.Rule("day_trading"), c.Section("trade.config.position_management")
	s := &settings{
		exits: exitsFrom(held, day), trading: trading, releases: market.News(),
		waits: turbo.WaitForFreshQuote(held), between: turbo.IndexBetweenQuotes(held),
		epic:   turbo.FollowedEpic(c.Section("trade.config.capital_feed"), c.Rule("allowed_indices").In("indice_ids")),
		enough: kept(day, "dont_enter_trade_if_day_profit_is_more_than", pynum.Whole(0)), cooldown: kept(c.Rule("risk_management"), "cooldown_after_loss_minutes", pynum.Whole(0)),
	}
	if s.hours, err = rules.HoursFrom(c.Rule("market_hours"), c.Rule("market_closed_dates"), trading); err != nil {
		return nil, err
	}
	if s.sale, err = market.ParseClock(day.Text("close_position_time")); err != nil {
		return nil, err
	}
	if news := c.Rule("macro_news"); news != nil {
		window, err := market.NewsRuleFrom(news)
		if err != nil {
			return nil, err
		}
		s.news = &window
	}
	s.pace = paceFrom(c)
	return s, nil
}

func paceFrom(c *config.Config) pace {
	every := func(key string, otherwise float64, unit time.Duration) time.Duration {
		return time.Duration(c.Number("trade.config.general.streaming."+key, otherwise) * float64(unit))
	}
	return pace{
		prices: every("refresh_rate_ms", 1000, time.Millisecond), login: every("reauth_interval_seconds", 900, time.Second),
		again: every("reconnect_delay_seconds", 1, time.Second), againAtMost: every("max_reconnect_delay_seconds", 30, time.Second),
		reconcile: every("reconcile_interval_seconds", 30, time.Second), values: every("live_value_interval_seconds", 5, time.Second),
	}
}

func exitsFrom(held, day *pyjson.Object) rules.Exits {
	levels := held.In("performance_thresholds")
	trailing := levels.In("trailing_stop")
	return rules.Exits{
		StopLoss: kept(levels, "stoploss_percent", pynum.Whole(-15)), TakeProfit: kept(levels, "max_profit_percent", pynum.Whole(60)),
		Trailing: rules.TrailingStop{
			On:         pyjson.Truthy(trailing.Get("enabled")),
			Activation: kept(trailing, "activation_percent", pynum.Whole(5)), Drawdown: kept(trailing, "drawdown_percent", pynum.Whole(8)),
		},
		DayTarget: kept(day, "percent_profit_wanted_per_days", pynum.Real(1)),
	}
}

// kept is a number of a section, whole or not as it is written, or otherwise when there is none.
func kept(of *pyjson.Object, key string, otherwise pynum.Number) pynum.Number {
	if n, is := pyjson.Kept(of.Get(key)); is {
		return n
	}
	return otherwise
}

// saleMoment is when what is held is sold on the day of a moment: earlier on a day the US market closes early.
func (s *settings) saleMoment(now float64) float64 {
	return s.hours.Days.SaleMoment(pytime.DateOf(pytime.FromTimestamp(now, s.hours.Zone)), s.sale, s.hours.Zone, s.hours.End)
}

// closed says whether a day is over: its sale is past, with its grace, or the hours of the next one have not begun.
func (s *settings) closed(now float64) bool {
	return now-s.saleMoment(now) >= closeGrace || pytime.FromTimestamp(now, s.hours.Zone).Hour() < s.hours.Start
}

// flat is why nothing is held at a moment, a US release ahead; "" when positions are held through it, or none is.
func (s *settings) flat(now float64) string {
	if s.news == nil || s.releases == nil {
		return ""
	}
	window, ahead := s.news.FlatWindowAt(s.releases, now)
	if !ahead {
		return ""
	}
	return window.FlatReason(s.trading)
}

// clock is a moment as the messages say it.
func (s *settings) clock(moment float64, layout string) string {
	return pytime.FromTimestamp(moment, s.trading).Format(layout)
}
