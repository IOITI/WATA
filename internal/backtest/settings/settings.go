// Package settings holds what a backtest runs with: the live configuration's rules, read where the trading services read
// them, and the changes a run asked for.
//
// A run keeps its settings with it and is read again years later: a setting added has, for the runs made before it, the
// value that changes nothing, which is not always the one a new run takes.
package settings

import (
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/rules/entrylimit"
	"github.com/IOITI/wata/internal/rules/twoparts"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// Fixed fills take the settings' own times and prices for every order, Measured ones draw them from WATA's orders.
	Fixed, Measured = "fixed", "measured"
	// WorstFill sells on the bid that crossed a stop, LevelFill at the stop's own price.
	WorstFill, LevelFill = "worst", "level"
	// Standing prices an order at the quote standing as it is filled, Next at the next one Saxo sends the turbo, which is
	// nearer to what WATA pays: Saxo quotes a turbo about every 30 seconds and fills an order at its live price.
	Standing, Next = "standing", "next"
	// TradingTimezone says that the market's hours are read in the trading timezone.
	TradingTimezone = "trading"
)

const (
	// DefaultCapital is the account a run starts with unless it says another: one that pays for a turbo at each entry.
	DefaultCapital = 1000.0
	// exitSlippage is what the monitor's exits fill under the bid that decided them, in percent, for a new run: the
	// median of WATA's own in October 2026.
	exitSlippage = 0.1
)

// Settings are the rules and settings a run trades with.
type Settings struct {
	Timezone       string // the trading timezone: the days' and the words'
	MarketTimezone string // the one the trading hours and the close are read in, or TradingTimezone

	// What an entry is refused on.
	MaxSignalAge    pynum.Number // seconds
	StartHour       pynum.Number
	EndHour         pynum.Number
	RiskyHour       pynum.Number
	RiskyMinute     pynum.Number
	ClosedDates     []string // DD/MM/YYYY
	Indices         []string
	CooldownMinutes pynum.Number
	MaxTrades       pynum.Number
	MaxLosses       pynum.Number // the day's breakers and the account guard: off at 0
	MaxDayDrawdown  pynum.Number
	PauseBelow      pynum.Number
	PauseDrawdown   pynum.Number
	LeastConfidence pynum.Number

	// The window around the US releases, in minutes.
	News                                    bool
	NewsBefore, NewsAfter, NewsAfterFOMC    pynum.Number
	NewsFOMC, NewsCPI, NewsNFP, NewsPCE     bool
	NewsPPI, NewsRetail, NewsGDP, NewsJOLTS bool
	NewsFlatten                             pynum.Number // from when what is held is sold before one; 0 to keep it

	// Bought with a limit, LimitPercent over LimitReference ("off" for a market order). WATA sends no such order: only a
	// backtest does.
	LimitReference string
	LimitPercent   pynum.Number
	LimitWait      pynum.Number // seconds
	LimitUnfilled  string
	LimitPaid      string

	// The day.
	NoEntryAbove pynum.Number
	MaxDayLoss   pynum.Number
	DayTarget    pynum.Number
	CloseAt      string // everything is sold at, "21:55"
	// Orders are sized so that no stop takes the day past MaxDayLoss, a position being counted to be sold StopOvershoot
	// points past its stop.
	SizeToDayLoss bool
	StopOvershoot pynum.Number

	// A position's exits.
	StopLoss            pynum.Number
	TakeProfit          pynum.Number
	Trailing            bool
	TrailingActivation  pynum.Number
	TrailingDrawdown    pynum.Number
	WaitForFreshQuote   bool
	IndexBetweenQuotes  bool
	IndexEpic           string // the Capital.com instrument the monitor follows between quotes; "" for none
	CloseOnRefusedEntry bool
	// Sold in two parts: FirstShare percent of its turbos at FirstTarget, 0 for a position sold whole, then the rest, whose
	// stop goes to RestStop. WATA has no such exit: only a backtest does.
	FirstTarget pynum.Number
	FirstShare  pynum.Number
	RestStop    string
	RestStopAt  pynum.Number

	// The turbo bought.
	MinPrice, MaxPrice pynum.Number
	MaxSpread          pynum.Number // percent of its ask; 0 for no limit

	// How much of it.
	FundsPercent      pynum.Number
	ReservePercent    pynum.Number
	SafetyUnits       pynum.Number
	FundsRetryPercent pynum.Number
	FundsRetries      pynum.Number
	ScaleByHour       bool
	Periods           []rules.Period
	ScaleByConfidence bool
	DefaultConfidence pynum.Number
	Bands             []rules.Band

	// The backtest's own: the account, and how its orders are filled. Times are in seconds.
	Capital            pynum.Number
	Execution          string
	SignalDelay        pynum.Number
	OrderTime          pynum.Number
	CloseWait          pynum.Number // from a sale to the purchase that waited for it
	StopFill           string
	FillPrice          string
	Slippage           pynum.Number // a turbo, on each fill
	ExitSlippage       pynum.Number // percent, on the monitor's exits
	FillNoise          pynum.Number // percent
	FillNoiseSeed      pynum.Number
	CommissionPerOrder pynum.Number
	CommissionPercent  pynum.Number

	// How a Pine script is run, as the TA engine runs it.
	HistoryDays pynum.Number
	RestartTime string // UTC
}

// Default are the settings of a run that says nothing.
func Default() Settings {
	return Settings{
		Timezone:           "Europe/Paris",
		MarketTimezone:     "trading",
		MaxSignalAge:       pynum.Whole(3600),
		StartHour:          pynum.Whole(8),
		EndHour:            pynum.Whole(22),
		RiskyHour:          pynum.Whole(21),
		RiskyMinute:        pynum.Whole(54),
		Indices:            []string{"us100"},
		MaxDayDrawdown:     pynum.Real(0.0),
		PauseBelow:         pynum.Real(0.0),
		PauseDrawdown:      pynum.Real(0.0),
		LeastConfidence:    pynum.Real(0.0),
		NewsBefore:         pynum.Whole(5),
		NewsAfter:          pynum.Whole(15),
		NewsAfterFOMC:      pynum.Whole(45),
		NewsFOMC:           true,
		NewsCPI:            true,
		NewsNFP:            true,
		NewsPCE:            true,
		LimitReference:     entrylimit.Off,
		LimitWait:          pynum.Whole(30),
		LimitUnfilled:      entrylimit.Nothing,
		LimitPaid:          entrylimit.Live,
		NoEntryAbove:       pynum.Real(1.25),
		MaxDayLoss:         pynum.Real(-25.0),
		DayTarget:          pynum.Real(1.7),
		CloseAt:            "21:55",
		StopOvershoot:      pynum.Real(rules.DefaultOvershoot),
		StopLoss:           pynum.Whole(-15),
		TakeProfit:         pynum.Whole(60),
		TrailingActivation: pynum.Whole(5),
		TrailingDrawdown:   pynum.Whole(8),
		FirstShare:         pynum.Whole(50),
		RestStop:           twoparts.PricePaid,
		MinPrice:           pynum.Whole(4),
		MaxPrice:           pynum.Whole(15),
		MaxSpread:          pynum.Real(0.0),
		FundsPercent:       pynum.Whole(100),
		SafetyUnits:        pynum.Whole(1),
		FundsRetryPercent:  pynum.Real(0.0),
		DefaultConfidence:  pynum.Real(1.0),
		Capital:            pynum.Real(1000.0),
		Execution:          "fixed",
		SignalDelay:        pynum.Real(3.0),
		OrderTime:          pynum.Real(1.0),
		CloseWait:          pynum.Real(0.5),
		StopFill:           "worst",
		FillPrice:          "standing",
		Slippage:           pynum.Real(0.0),
		ExitSlippage:       pynum.Real(0.0),
		FillNoise:          pynum.Real(0.0),
		FillNoiseSeed:      pynum.Whole(1),
		CommissionPerOrder: pynum.Real(0.0),
		CommissionPercent:  pynum.Real(0.0),
		HistoryDays:        pynum.Whole(1),
		RestartTime:        "21:15",
	}
}

// columns are the settings by the name a run's files give them, in their order there.
var columns = []struct {
	name string
	of   func(*Settings) any
}{
	{"timezone", func(s *Settings) any { return &s.Timezone }},
	{"market_timezone", func(s *Settings) any { return &s.MarketTimezone }},
	{"max_signal_age_seconds", func(s *Settings) any { return &s.MaxSignalAge }},
	{"trading_start_hour", func(s *Settings) any { return &s.StartHour }},
	{"trading_end_hour", func(s *Settings) any { return &s.EndHour }},
	{"risky_start_hour", func(s *Settings) any { return &s.RiskyHour }},
	{"risky_start_minute", func(s *Settings) any { return &s.RiskyMinute }},
	{"closed_dates", func(s *Settings) any { return &s.ClosedDates }},
	{"allowed_indices", func(s *Settings) any { return &s.Indices }},
	{"cooldown_after_loss_minutes", func(s *Settings) any { return &s.CooldownMinutes }},
	{"max_trades_per_day", func(s *Settings) any { return &s.MaxTrades }},
	{"max_consecutive_losses", func(s *Settings) any { return &s.MaxLosses }},
	{"max_drawdown_from_day_best_percent", func(s *Settings) any { return &s.MaxDayDrawdown }},
	{"pause_below_balance_eur", func(s *Settings) any { return &s.PauseBelow }},
	{"pause_after_drawdown_percent", func(s *Settings) any { return &s.PauseDrawdown }},
	{"min_confidence", func(s *Settings) any { return &s.LeastConfidence }},
	{"news_window", func(s *Settings) any { return &s.News }},
	{"news_minutes_before", func(s *Settings) any { return &s.NewsBefore }},
	{"news_minutes_after", func(s *Settings) any { return &s.NewsAfter }},
	{"news_minutes_after_fomc", func(s *Settings) any { return &s.NewsAfterFOMC }},
	{"news_fomc", func(s *Settings) any { return &s.NewsFOMC }},
	{"news_cpi", func(s *Settings) any { return &s.NewsCPI }},
	{"news_nfp", func(s *Settings) any { return &s.NewsNFP }},
	{"news_pce", func(s *Settings) any { return &s.NewsPCE }},
	{"news_ppi", func(s *Settings) any { return &s.NewsPPI }},
	{"news_retail", func(s *Settings) any { return &s.NewsRetail }},
	{"news_gdp", func(s *Settings) any { return &s.NewsGDP }},
	{"news_jolts", func(s *Settings) any { return &s.NewsJOLTS }},
	{"news_flatten_minutes_before", func(s *Settings) any { return &s.NewsFlatten }},
	{"limit_reference", func(s *Settings) any { return &s.LimitReference }},
	{"limit_percent", func(s *Settings) any { return &s.LimitPercent }},
	{"limit_wait_seconds", func(s *Settings) any { return &s.LimitWait }},
	{"limit_unfilled", func(s *Settings) any { return &s.LimitUnfilled }},
	{"limit_paid", func(s *Settings) any { return &s.LimitPaid }},
	{"no_entry_above_day_profit", func(s *Settings) any { return &s.NoEntryAbove }},
	{"max_day_loss", func(s *Settings) any { return &s.MaxDayLoss }},
	{"day_profit_target", func(s *Settings) any { return &s.DayTarget }},
	{"close_position_time", func(s *Settings) any { return &s.CloseAt }},
	{"size_to_day_loss", func(s *Settings) any { return &s.SizeToDayLoss }},
	{"stop_overshoot_percent", func(s *Settings) any { return &s.StopOvershoot }},
	{"stoploss_percent", func(s *Settings) any { return &s.StopLoss }},
	{"max_profit_percent", func(s *Settings) any { return &s.TakeProfit }},
	{"trailing_enabled", func(s *Settings) any { return &s.Trailing }},
	{"trailing_activation_percent", func(s *Settings) any { return &s.TrailingActivation }},
	{"trailing_drawdown_percent", func(s *Settings) any { return &s.TrailingDrawdown }},
	{"wait_for_fresh_quote", func(s *Settings) any { return &s.WaitForFreshQuote }},
	{"index_between_quotes", func(s *Settings) any { return &s.IndexBetweenQuotes }},
	{"index_epic", func(s *Settings) any { return &s.IndexEpic }},
	{"close_on_refused_entry", func(s *Settings) any { return &s.CloseOnRefusedEntry }},
	{"first_target_percent", func(s *Settings) any { return &s.FirstTarget }},
	{"first_share_percent", func(s *Settings) any { return &s.FirstShare }},
	{"rest_stop", func(s *Settings) any { return &s.RestStop }},
	{"rest_stop_percent", func(s *Settings) any { return &s.RestStopAt }},
	{"turbo_min_price", func(s *Settings) any { return &s.MinPrice }},
	{"turbo_max_price", func(s *Settings) any { return &s.MaxPrice }},
	{"max_spread_percent", func(s *Settings) any { return &s.MaxSpread }},
	{"funds_percent", func(s *Settings) any { return &s.FundsPercent }},
	{"reserve_cash_percent", func(s *Settings) any { return &s.ReservePercent }},
	{"safety_units", func(s *Settings) any { return &s.SafetyUnits }},
	{"funds_retry_percent", func(s *Settings) any { return &s.FundsRetryPercent }},
	{"funds_retries", func(s *Settings) any { return &s.FundsRetries }},
	{"time_scaling_enabled", func(s *Settings) any { return &s.ScaleByHour }},
	{"time_periods", func(s *Settings) any { return &s.Periods }},
	{"confidence_enabled", func(s *Settings) any { return &s.ScaleByConfidence }},
	{"default_confidence", func(s *Settings) any { return &s.DefaultConfidence }},
	{"confidence_bands", func(s *Settings) any { return &s.Bands }},
	{"capital", func(s *Settings) any { return &s.Capital }},
	{"execution", func(s *Settings) any { return &s.Execution }},
	{"signal_delay_seconds", func(s *Settings) any { return &s.SignalDelay }},
	{"order_seconds", func(s *Settings) any { return &s.OrderTime }},
	{"close_wait_seconds", func(s *Settings) any { return &s.CloseWait }},
	{"stop_fill", func(s *Settings) any { return &s.StopFill }},
	{"fill_price", func(s *Settings) any { return &s.FillPrice }},
	{"slippage", func(s *Settings) any { return &s.Slippage }},
	{"exit_slippage_percent", func(s *Settings) any { return &s.ExitSlippage }},
	{"fill_noise_percent", func(s *Settings) any { return &s.FillNoise }},
	{"fill_noise_seed", func(s *Settings) any { return &s.FillNoiseSeed }},
	{"commission_per_order", func(s *Settings) any { return &s.CommissionPerOrder }},
	{"commission_percent", func(s *Settings) any { return &s.CommissionPercent }},
	{"history_days", func(s *Settings) any { return &s.HistoryDays }},
	{"restart_time", func(s *Settings) any { return &s.RestartTime }},
}

// writtenWhen says when a setting that came after the runs that are kept is written in a run's file: only while it is on.
// The file of a run without it is then the one it always was, and is read as such.
var writtenWhen = map[string]func(*Settings) bool{
	"size_to_day_loss":       func(s *Settings) bool { return s.SizeToDayLoss },
	"stop_overshoot_percent": func(s *Settings) bool { return s.SizeToDayLoss },
	"first_target_percent":   inTwoParts,
	"first_share_percent":    inTwoParts,
	"rest_stop":              inTwoParts,
	"rest_stop_percent":      func(s *Settings) bool { return inTwoParts(s) && s.RestStop == twoparts.AResult },
	"limit_reference":        withALimit,
	"limit_percent":          withALimit,
	"limit_wait_seconds":     withALimit,
	"limit_unfilled":         withALimit,
	"limit_paid":             withALimit,
}

func withALimit(s *Settings) bool { return s.LimitReference != entrylimit.Off }

func inTwoParts(s *Settings) bool { return s.FirstTarget.Float() > 0 }

// of is where the setting of that name is kept, nil when there is none.
func (s *Settings) of(name string) any {
	for _, column := range columns {
		if column.name == name {
			return column.of(s)
		}
	}
	return nil
}

// Value is the setting of that name, as its file has it.
func (s *Settings) Value(name string) any {
	switch at := s.of(name).(type) {
	case *pynum.Number:
		return *at
	case *bool:
		return *at
	case *string:
		return *at
	case *[]string:
		return *at
	case *[]rules.Period:
		periods := make([]*pyjson.Object, len(*at))
		for i, one := range *at {
			periods[i] = pyjson.Obj("start_minute", one.Start, "end_minute", one.End, "scale_percent", one.Percent, "label", one.Label)
		}
		return periods
	case *[]rules.Band:
		bands := make([]*pyjson.Object, len(*at))
		for i, one := range *at {
			bands[i] = pyjson.Obj("least", one.From, "below", one.Below, "scale_percent", one.Percent, "label", one.Label)
		}
		return bands
	}
	return nil
}

// Object are the settings as a run's file has them.
func (s *Settings) Object() *pyjson.Object {
	all := &pyjson.Object{}
	for _, column := range columns {
		if written := writtenWhen[column.name]; written == nil || written(s) {
			all.Set(column.name, s.Value(column.name))
		}
	}
	return all
}

// Read reads the settings of a run's file: those it does not have are those of a run that says nothing, and those not
// known are passed over.
func Read(file *pyjson.Object) (Settings, error) {
	s := Default()
	for name, value := range file.All() {
		if err := s.set(name, value); err != nil {
			return s, err
		}
	}
	return s, nil
}

func (s *Settings) set(name string, value any) error {
	right := true
	switch at := s.of(name).(type) {
	case nil:
	case *pynum.Number:
		*at, right = pyjson.Kept(value)
	case *bool:
		*at, right = value.(bool)
	case *string:
		*at, right = value.(string)
	case *[]string:
		*at, right = texts(value)
	case *[]rules.Period:
		*at = nil
		right = each(value, func(one *pyjson.Object) bool {
			start, starts := pyjson.Kept(one.Get("start_minute"))
			end, ends := pyjson.Kept(one.Get("end_minute"))
			percent, scales := pyjson.Kept(one.Get("scale_percent"))
			label, _ := one.Get("label").(string)
			*at = append(*at, rules.Period{Start: start, End: end, Percent: percent, Label: label})
			return starts && ends && scales
		})
	case *[]rules.Band:
		*at = nil
		right = each(value, func(one *pyjson.Object) bool {
			from, starts := pyjson.Kept(one.Get("least"))
			below, ends := pyjson.Kept(one.Get("below"))
			percent, scales := pyjson.Kept(one.Get("scale_percent"))
			label, _ := one.Get("label").(string)
			*at = append(*at, rules.Band{From: from, Below: below, Percent: percent, Label: label})
			return starts && ends && scales
		})
	}
	if !right {
		return fmt.Errorf("the setting %s cannot be a %s", name, pyjson.TypeName(value))
	}
	return nil
}

func texts(value any) ([]string, bool) {
	list, is := value.([]any)
	var found []string
	for _, one := range list {
		text, isText := one.(string)
		found, is = append(found, text), is && isText
	}
	return found, is
}

func each(value any, take func(*pyjson.Object) bool) bool {
	list, right := value.([]any)
	for _, one := range list {
		object, is := one.(*pyjson.Object)
		right = right && is && take(object)
	}
	return right
}

// MarketZone is the timezone the trading hours and the close are read in.
func (s *Settings) MarketZone() string {
	if s.MarketTimezone == TradingTimezone {
		return s.Timezone
	}
	return s.MarketTimezone
}

// NewsRule is the window kept around the US releases, nil when there is none.
func (s *Settings) NewsRule() *market.NewsRule {
	if !s.News {
		return nil
	}
	rule := market.NewsRule{
		MinutesBefore: whole(s.NewsBefore), MinutesAfter: whole(s.NewsAfter), MinutesAfterFOMC: whole(s.NewsAfterFOMC),
		FlattenMinutesBefore: whole(s.NewsFlatten),
	}
	on := []bool{s.NewsFOMC, s.NewsCPI, s.NewsNFP, s.NewsPCE, s.NewsPPI, s.NewsRetail, s.NewsGDP, s.NewsJOLTS}
	for i, kind := range market.Kinds {
		if on[i] {
			rule.Kinds = append(rule.Kinds, kind)
		}
	}
	if len(rule.Kinds) == 0 {
		return nil
	}
	return &rule
}

func whole(n pynum.Number) int { return int(n.Float()) }

// Rules are the settings as WATA's rules take them.
type Rules struct {
	Entry      rules.Entry
	Size       rules.Size
	DayLimit   rules.DayLimit
	Exits      rules.Exits
	TwoParts   twoparts.Rule
	Limit      entrylimit.Rule
	Retry      rules.FundsRetry
	Preference turbo.Preference
}

// Rules gives the settings as WATA's rules take them, or says which timezone is not one.
func (s *Settings) Rules() (*Rules, error) {
	trading, err := pytime.Zone(s.Timezone)
	if err != nil {
		return nil, fmt.Errorf("the timezone %s: %w", s.Timezone, err)
	}
	var hours *time.Location
	if hours, err = pytime.Zone(s.MarketZone()); err != nil {
		return nil, fmt.Errorf("the timezone %s: %w", s.MarketZone(), err)
	}
	confidence := rules.Confidence{
		On: s.ScaleByConfidence, Least: s.LeastConfidence.Float(), Default: s.DefaultConfidence.Float(), Bands: s.Bands,
	}
	return &Rules{
		Entry: rules.Entry{
			MaxAge: whole(s.MaxSignalAge),
			Hours: rules.Hours{
				Zone: hours, Start: whole(s.StartHour), End: whole(s.EndHour),
				Risky: market.Clock{Hour: whole(s.RiskyHour), Minute: whole(s.RiskyMinute)}, Closed: s.ClosedDates, Days: market.Days(),
			},
			News: s.NewsRule(), Releases: market.News(), Indices: s.Indices,
			Guard: rules.AccountGuard{BelowEUR: s.PauseBelow.Float(), DrawdownPercent: s.PauseDrawdown.Float()},
			Limits: rules.Limits{
				NoEntryAbove: s.NoEntryAbove, MaxLoss: s.MaxDayLoss, CooldownMinutes: s.CooldownMinutes, MaxTrades: s.MaxTrades,
				Breakers: rules.DayBreakers{MaxLosses: whole(s.MaxLosses), MaxDrawdown: s.MaxDayDrawdown.Float()},
			},
			Confidence: confidence, Trading: trading,
		},
		Size: rules.Size{
			FundsPercent: s.FundsPercent, ReservePercent: s.ReservePercent, SafetyUnits: s.SafetyUnits,
			ByHour: s.ScaleByHour, Periods: s.Periods, Confidence: confidence,
		},
		DayLimit: rules.DayLimit{On: s.SizeToDayLoss, MaxLoss: s.MaxDayLoss, StopLoss: s.StopLoss, Overshoot: s.StopOvershoot.Float()},
		Exits: rules.Exits{
			StopLoss: s.StopLoss, TakeProfit: s.TakeProfit, DayTarget: s.DayTarget,
			Trailing: rules.TrailingStop{On: s.Trailing, Activation: s.TrailingActivation, Drawdown: s.TrailingDrawdown},
		},
		Limit: entrylimit.Rule{Reference: s.LimitReference, Percent: s.LimitPercent, Wait: s.LimitWait, Unfilled: s.LimitUnfilled,
			Paid: s.LimitPaid},
		TwoParts:   twoparts.Rule{Target: s.FirstTarget, Share: s.FirstShare, Stop: s.RestStop, StopAt: s.RestStopAt},
		Retry:      rules.FundsRetry{Percent: s.FundsRetryPercent.Float(), Retries: whole(s.FundsRetries)},
		Preference: turbo.Preference{MinPrice: s.MinPrice, MaxPrice: s.MaxPrice, MaxSpread: s.MaxSpread},
	}, nil
}
