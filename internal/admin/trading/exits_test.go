package trading

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

func hundredths(x float64) pynum.Number { return pynum.Real(pynum.Round(x, 2)) }

// Where a position is said to be sold is where the position monitor sells it: whatever the settings, its best and the day,
// its rule asked at each hundredth of a percent keeps the position between the two results said, and sells it at each of
// them for the reason said.
func TestAPositionIsSaidSoldWhereTheMonitorSellsIt(t *testing.T) {
	draw := rand.New(rand.NewPCG(20261217, 1))
	crossed, byReason := 0, map[string]int{}
	for range 400 {
		s := &sales{
			exits: rules.Exits{
				StopLoss: hundredths(-1 - 24*draw.Float64()), TakeProfit: hundredths(2 + 58*draw.Float64()),
				Trailing: rules.TrailingStop{
					On: draw.IntN(3) > 0, Activation: hundredths(1 + 9*draw.Float64()), Drawdown: hundredths(0.5 + 9*draw.Float64()),
				},
				DayTarget: hundredths(0.5 + 30*draw.Float64()),
			},
			day: pynum.Round(-12+24*draw.Float64(), 2),
		}
		var best *float64
		if draw.IntN(4) > 0 {
			reached := pynum.Round(-2+16*draw.Float64(), 2)
			best = &reached
		}
		falls, rises := s.nearest(s.trailing(best), s.dayTarget())
		if falls == nil || rises == nil {
			t.Fatalf("%+v, best %v: nothing said of one side", s, best)
		}
		byReason[falls.why]++
		byReason[rises.why]++
		if falls.percent >= rises.percent {
			crossed++ // it has reached both: sold whatever its result is
			for result := rises.percent - 1; result <= falls.percent+1; result += 0.01 {
				if _, sold := s.exits.Decide(pynum.Round(result, 2), best, &s.day); !sold {
					t.Fatalf("%+v, best %v: kept at %v", s, best, result)
				}
			}
			continue
		}
		for _, said := range []*level{falls, rises} {
			exit, sold := s.exits.Decide(said.percent, best, &s.day)
			if !sold || exit.Kind != said.why {
				t.Fatalf("%+v, best %v: said sold at %v (%s), the monitor: %v %+v", s, best, said.percent, said.why, sold, exit)
			}
		}
		for result := falls.percent + 0.01; pynum.Round(result, 2) < rises.percent; result += 0.01 {
			if exit, sold := s.exits.Decide(pynum.Round(result, 2), best, &s.day); sold {
				t.Fatalf("%+v, best %v: said kept between %v and %v, sold at %v: %s", s, best, falls.percent, rises.percent, result, exit.Reason)
			}
		}
	}
	for _, why := range []string{rules.StopLoss, rules.TakeProfit, rules.Trailing, rules.DayTarget} {
		if byReason[why] < 20 {
			t.Errorf("%s is the nearest in %d cases alone: %v", why, byReason[why], byReason)
		}
	}
	if crossed == 0 {
		t.Error("no case where a position has reached both")
	}
}

func said(t *testing.T, s *sales, position *pyjson.Object) *pyjson.Object {
	t.Helper()
	exits := s.of(position)
	if exits == nil {
		t.Fatal("nothing is said")
	}
	return exits
}

func usual() *sales {
	return &sales{exits: rules.Exits{
		StopLoss: pynum.Whole(-15), TakeProfit: pynum.Whole(60), DayTarget: pynum.Real(1.7),
		Trailing: rules.TrailingStop{On: true, Activation: pynum.Whole(5), Drawdown: pynum.Real(2.5)},
	}}
}

func TestTheDaysTargetCountsWhatTheDayHasMade(t *testing.T) {
	s := usual()
	s.day = 0.8
	exits := said(t, s, pyjson.Obj("position_open_price", 9.46, "position_max_performance_percent", 0.6))
	rises := exits.In("rises_to")
	if rises.Get("why") != rules.DayTarget || rises.Get("percent") != 0.89 || rises.Get("price") != 9.5442 {
		t.Errorf("sold at %v", rises)
	}
	if falls := exits.In("falls_to"); falls.Get("why") != rules.StopLoss || falls.Get("percent") != -15.0 || falls.Get("price") != 8.041 {
		t.Errorf("sold at %v", falls)
	}
	// The day already past its target: the position is sold as soon as it no longer takes the day back under it.
	s.day = 2
	if at := said(t, s, pyjson.Obj("position_open_price", 9.46)).In("rises_to").Get("percent"); at != -0.3 && at != -0.29 {
		t.Errorf("sold at %v", at)
	}
}

func TestTheTrailingStopSellsOnceItIsArmed(t *testing.T) {
	position := func(best any) *pyjson.Object {
		return pyjson.Obj("position_open_price", 10.0, "position_max_performance_percent", best)
	}
	s := usual()
	for _, best := range []any{nil, -1.0, 4.99} {
		if trailing := said(t, s, position(best)).In("trailing"); trailing.Get("sells_at") != nil || trailing.Get("on") != true {
			t.Errorf("best %v: %v", best, trailing)
		}
	}
	exits := said(t, s, position(6.2))
	if at := exits.In("trailing").In("sells_at"); at.Get("percent") != 3.7 || at.Get("price") != 10.37 {
		t.Errorf("armed, it sells at %v", at)
	}
	if exits.In("falls_to").Get("why") != rules.Trailing {
		t.Errorf("armed, it is not what a falling position meets first: %v", exits.In("falls_to"))
	}
	s.exits.Trailing.On = false
	if trailing := said(t, s, position(6.2)).In("trailing"); trailing.Get("sells_at") != nil || trailing.Get("on") != false {
		t.Errorf("off: %v", trailing)
	}
}

// What cannot be said is not made up.
func TestAPositionWithoutAPriceHasNoLevel(t *testing.T) {
	for _, paid := range []any{nil, 0.0, -1.0} {
		if exits := usual().of(pyjson.Obj("position_open_price", paid)); exits != nil {
			t.Errorf("paid %v: %v", paid, exits)
		}
	}
	var unread *sales
	if unread.of(pyjson.Obj("position_open_price", 10.0)) != nil {
		t.Error("levels without settings")
	}
}

func TestTheKnockOutIsReadFromTheTurbosName(t *testing.T) {
	s, at := usual(), time.Date(2026, 12, 17, 15, 42, 0, 0, time.UTC)
	s.index = &indexPrice{price: 24331.8, at: at}
	of := func(name, action string) *pyjson.Object {
		return said(t, s, pyjson.Obj("position_open_price", 9.5, "instrument_name", name, "action", action)).In("knock_out")
	}
	if long := of("NASDAQ 100 TurboXL Long 24149.6342 Saxo", "long"); long.Get("level") != 24149.6342 || long.Get("points") != 182.2 ||
		long.Get("percent") != 0.75 || long.Get("index") != 24331.8 || long.Get("index_at") != at {
		t.Errorf("long: %v", long)
	}
	if short := of("NASDAQ 100 Turbo Short 25900 BNP", "short"); short.Get("points") != 1568.2 || short.Get("percent") != 6.45 {
		t.Errorf("short: %v", short)
	}
	if past := of("NASDAQ 100 Turbo Long 24400 BNP", "long"); past.Get("points") != -68.2 {
		t.Errorf("past its level: %v", past)
	}
	for _, name := range []string{"NASDAQ 100 certificate", "Citigroup Long 23000 NASDAQ 100 Turbo", "NASDAQ 100 Turbo Short 25900 BNP", ""} {
		if other := of(name, "long"); other != nil {
			t.Errorf("%q says no level of a long: %v", name, other)
		}
	}
	s.index = nil
	if unknown := of("NASDAQ 100 Turbo Long 24150 BNP", "long"); unknown.Get("level") != 24150.0 || unknown.Get("points") != nil {
		t.Errorf("the index not known: %v", unknown)
	}
}

func TestWhatSellsByTheClock(t *testing.T) {
	paris, err := pytime.Zone("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	entry := rules.Entry{Hours: rules.Hours{Zone: paris, Start: 8, End: 22, Days: market.Days()}, Releases: market.News()}
	cpi := market.DefaultNewsRule()
	cpi.Kinds, cpi.FlattenMinutesBefore = []string{"CPI"}, 10
	kept := cpi
	kept.FlattenMinutesBefore = 0
	for _, c := range []struct {
		now, at, why string
		release      any
		due          bool
		news         *market.NewsRule
	}{
		{"2026-12-17 16:42", "2026-12-17 21:55", endOfDay, nil, false, nil},
		{"2026-12-17 21:55", "2026-12-17 21:55", endOfDay, nil, true, nil},
		{"2026-12-18 03:00", "2026-12-17 21:55", endOfDay, nil, true, nil}, // the night belongs to the day before
		{"2026-12-18 08:00", "2026-12-18 21:55", endOfDay, nil, false, nil},
		{"2026-11-27 15:00", "2026-11-27 18:55", endOfDay, nil, false, nil}, // the US market closes at 13:00 in New York
		{"2026-12-10 10:00", "2026-12-10 14:20", beforeRelease, "CPI", false, &cpi},
		{"2026-12-10 14:20", "2026-12-10 14:20", beforeRelease, "CPI", true, &cpi},
		{"2026-12-10 14:50", "2026-12-10 21:55", endOfDay, nil, false, &cpi}, // the release is over
		{"2026-12-10 10:00", "2026-12-10 21:55", endOfDay, nil, false, &kept},
	} {
		entry.News = c.news
		now, err := time.ParseInLocation("2006-01-02 15:04", c.now, paris)
		if err != nil {
			t.Fatal(err)
		}
		sold := byClock(&entry, market.Clock{Hour: 21, Minute: 55}, now).said().(*pyjson.Object)
		at := sold.Get("at").(time.Time).In(paris).Format("2006-01-02 15:04")
		if at != c.at || sold.Get("why") != c.why || sold.Get("release") != c.release || sold.Get("due") != c.due {
			t.Errorf("at %s: %s, %v", c.now, at, sold)
		}
		if c.news != nil {
			if _, flat := c.news.FlatWindowAt(entry.Releases, pytime.Timestamp(now)); flat != (c.due && c.why == beforeRelease) {
				t.Errorf("at %s: the monitor sells before a release: %v", c.now, flat)
			}
		}
	}
}

func TestWhatTheDayWouldMakeIfSoldNow(t *testing.T) {
	now := time.Date(2026, 12, 17, 15, 42, 0, 0, time.UTC)
	seen := func(result any, ago time.Duration) *pyjson.Object {
		return pyjson.Obj("live_performance_percent", result, "live_observed_at", now.Add(-ago))
	}
	for _, c := range []struct {
		held []*pyjson.Object
		want any
	}{
		{nil, nil},
		{[]*pyjson.Object{seen(0.42, 0)}, 1.22},
		{[]*pyjson.Object{seen(0.42, 0), seen(-2.0, valueStands)}, -0.8},
		{[]*pyjson.Object{seen(0.42, 0), pyjson.Obj("live_performance_percent", nil, "live_observed_at", nil)}, nil}, // one without a price yet
		// The position monitor, or the stream it reads, is silent: what the position made then is not what it makes now.
		{[]*pyjson.Object{seen(0.42, 0), seen(-2.0, valueStands+time.Second)}, nil},
	} {
		if got := ifSoldNow(0.8, c.held, now); got != c.want {
			t.Errorf("%v: %v, want %v", c.held, got, c.want)
		}
	}
}

// written is a config.json with these thresholds, its day's sale at 17:30 on the clock of its hours.
func written(thresholds, feed *pyjson.Object) *pyjson.Object {
	return pyjson.Obj("trade", pyjson.Obj(
		"rules", []any{
			pyjson.Obj("rule_type", "day_trading", "rule_config", pyjson.Obj("percent_profit_wanted_per_days", 2.5, "close_position_time", "17:30")),
			pyjson.Obj("rule_type", "market_hours", "rule_config", pyjson.Obj("trading_start_hour", 9, "trading_end_hour", 18)),
			pyjson.Obj("rule_type", "allowed_indices", "rule_config", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050"))),
		},
		"config", pyjson.Obj("position_management", pyjson.Obj("performance_thresholds", thresholds), "capital_feed", feed),
	))
}

func TestTheExitsAreThoseConfigJSONSays(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	s, epic := configuredSales(written(
		pyjson.Obj("stoploss_percent", -9, "max_profit_percent", 21, "trailing_stop", pyjson.Obj("enabled", true, "activation_percent", 4, "drawdown_percent", 1.5)),
		pyjson.Obj("enabled", true, "instruments", []any{pyjson.Obj("epic", "US100", "label", "us100")})), now)
	if s == nil {
		t.Fatal("nothing read")
	}
	exits := said(t, s, pyjson.Obj("position_open_price", 10.0, "position_max_performance_percent", 4.0))
	for _, c := range []struct {
		got  any
		want float64
	}{
		{exits.In("stop_loss").Get("percent"), -9}, {exits.In("take_profit").Get("percent"), 21},
		{exits.In("trailing").In("sells_at").Get("percent"), 2.5}, {exits.In("day_target").In("sells_at").Get("percent"), 2.5},
	} {
		if c.got != c.want {
			t.Errorf("%v, want %v, in %v", c.got, c.want, exits)
		}
	}
	if at := exits.In("by_clock").Get("at"); !at.(time.Time).Equal(time.Date(2026, 12, 17, 16, 30, 0, 0, time.UTC)) {
		t.Errorf("sold by the clock at %v", at)
	}
	if epic != "US100" {
		t.Errorf("the index followed is %q", epic)
	}
	// Without thresholds the position monitor has its own.
	s, epic = configuredSales(written(nil, nil), now)
	if exits = said(t, s, pyjson.Obj("position_open_price", 10.0)); exits.In("stop_loss").Get("percent") != -15.0 || exits.In("take_profit").Get("percent") != 60.0 || epic != "" {
		t.Errorf("by default: %v, the index %q", exits, epic)
	}
}

// The position monitor takes any clock for its hours, where a backtest has three to choose from: the day's sale is said at the
// hour it is made at.
func TestTheDaysSaleIsSaidOnTheClockOfTheHours(t *testing.T) {
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC) // within the hours on each of these clocks
	for clock, want := range map[any]time.Time{
		nil:                time.Date(2026, 12, 17, 16, 30, 0, 0, time.UTC), // the trading one: Paris
		"UTC":              time.Date(2026, 12, 17, 17, 30, 0, 0, time.UTC),
		"Europe/London":    time.Date(2026, 12, 17, 17, 30, 0, 0, time.UTC),
		"America/New_York": time.Date(2026, 12, 17, 22, 30, 0, 0, time.UTC),
	} {
		config := written(nil, nil)
		ruleOf(config, "market_hours").Set("timezone", clock)
		s, _ := configuredSales(config, now)
		if s == nil {
			t.Fatalf("%v: nothing read", clock)
		}
		if at := said(t, s, pyjson.Obj("position_open_price", 10.0)).In("by_clock").Get("at"); !at.(time.Time).Equal(want) {
			t.Errorf("hours of %v: sold by the clock at %v, not %v", clock, at, want)
		}
	}
	unknown := written(nil, nil)
	ruleOf(unknown, "market_hours").Set("timezone", "Mars/Olympus")
	if s, _ := configuredSales(unknown, now); s != nil {
		t.Errorf("hours of no clock: %+v", s)
	}
}

// Where a position is sold is by the exits the position monitor started with, whatever was saved since: that is said beside them.
func TestTheExitsAreThoseThePositionMonitorRunsWith(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	exits := func(stop, activation any, trailing bool) *sales {
		s, _ := configuredSales(written(pyjson.Obj("stoploss_percent", stop, "max_profit_percent", 21,
			"trailing_stop", pyjson.Obj("enabled", trailing, "activation_percent", activation, "drawdown_percent", 1.5)), nil), now)
		if s == nil {
			t.Fatal("nothing read")
		}
		return s
	}
	started := exits(-15, 4, false)
	later := exits(-15, 4, false)
	later.clock.at += 60
	for name, c := range map[string]struct {
		s     selling
		since any
	}{
		"nothing saved since":                              {selling{now: started, saved: exits(-15.0, 4, false), known: true}, false},
		"another stop-loss":                                {selling{now: started, saved: exits(-9, 4, false), known: true}, true},
		"the trailing stop switched on":                    {selling{now: started, saved: exits(-15, 4, true), known: true}, true},
		"where it arms, while it is off":                   {selling{now: started, saved: exits(-15, 6, false), known: true}, false},
		"another hour for the day's sale":                  {selling{now: started, saved: later, known: true}, true},
		"what the position monitor runs with is not known": {selling{now: started, saved: started}, nil},
	} {
		said := c.s.of(pyjson.Obj("position_open_price", 10.0))
		if said.Get("saved_since") != c.since || said.In("stop_loss").Get("percent") != -15.0 {
			t.Errorf("%s: %v", name, said)
		}
	}
}

func TestTheStopThatRestsAtSaxoIsSaidAsAResult(t *testing.T) {
	position := pyjson.Obj("position_id", "p1", "position_open_price", 10.0)
	if said := stopAtSaxo(position, map[string]float64{"p1": 8.04, "p2": 1}).(*pyjson.Object); said.Get("percent") != -19.6 || said.Get("price") != 8.04 {
		t.Errorf("%v", said)
	}
	if said := stopAtSaxo(position, map[string]float64{"p2": 1}); said != nil {
		t.Errorf("another position's: %v", said)
	}
}
