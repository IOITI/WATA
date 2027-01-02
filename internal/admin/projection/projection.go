// Package projection gives what a backtest run would make at its own pace over the trading days to come, up to two
// years: what the run page's "At this pace" draws. It gives the inputs; the page draws the paths, so that the start,
// a cap on the stake and the horizon change them at once.
//
// The pace is the account's, day by day: each tested day's growth A_i / A_(i-1), the account moved by the profit of the
// trades opened that day (after both commissions), from the run's capital. A position held overnight thus stays whole on
// the day it was opened.
//
// An early close keeps the morning of a day: the trades decided before its end of entries, their growth one of the
// early-close draws. A trade still held past the early sale moment counts as it ended, and is counted.
//
// What the pace leaves out: a tested day the US market was closed, a closed date of the run's own, and once the account
// guard paused entries or the account was emptied, the days after. A day of a year the US calendar does not hold is read
// by NYSE's rules.
//
// The days to come start on the weekday after today in the market's timezone and run two years, without the US market's
// closed days nor the live configuration's closed dates.
package projection

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	leastDays = 5 // fewer days than this give no drawing worth showing
	years     = 2
)

// Why a tested day is left out of the pace, and why a day to come takes no entry.
const (
	usClosed, ownClosed, afterGuard, afterEmpty = "us_closed", "closed_date", "after_guard", "after_empty"
	configClosed                                = "config_closed"
)

// Seed is the paths' seed: the same run draws the same paths. 32 bits, which a browser's numbers hold exactly.
func Seed(runID string) int64 {
	sum := sha256.Sum256([]byte("projection:" + runID))
	return int64(binary.BigEndian.Uint32(sum[:4]))
}

func objectAt(node *pyjson.Object, key string) *pyjson.Object {
	found, _ := node.Get(key).(*pyjson.Object)
	return found
}

// Check says, in words, why a run has no days of its own to draw, before its files are read; "" when it has.
func Check(run *pyjson.Object) string {
	if kind, _ := run.Get("kind").(string); kind != "run" {
		return "A sweep has no days of its own to draw: make one of its combinations a run"
	}
	if state, _ := objectAt(run, "status").Get("state").(string); state != "done" ||
		!pyjson.Truthy(objectAt(run, "summary").Get("figures")) {
		return "The run is not finished"
	}
	return ""
}

// Refused is the answer for a run that Check refuses.
func Refused(runID any, why string) *pyjson.Object {
	return pyjson.Obj("usable", false, "why_not", why, "run_id", runID)
}

// Input is what a projection is made of.
type Input struct {
	Run      *pyjson.Object // as the service gives it
	Days     []*pyjson.Object
	Trades   []*pyjson.Object
	Settings *pyjson.Object // those of its settings.json
	// Signals reads the run's signals; it is asked only when its account guard was on.
	Signals func() ([]*pyjson.Object, error)
	Rules   []any  // the live trade.rules
	Zone    string // the trading timezone
	Now     time.Time
	// Calendar is the US market's; nil leaves every year to NYSE's rules, and CalendarError says why.
	Calendar      *market.DaysCalendar
	CalendarError string
}

func moment(value any) float64 {
	text, is := value.(string)
	if !is {
		return 0
	}
	found, err := pytime.Strptime(text, "%Y-%m-%dT%H:%M:%SZ")
	if err != nil {
		return 0
	}
	return pytime.Timestamp(found)
}

func profit(trade *pyjson.Object) float64 {
	// A yes is no amount.
	held := trade.Get("profit_loss")
	if _, yes := held.(bool); yes {
		return 0
	}
	value, _ := pyjson.Real(held)
	return value
}

func profits(trades []*pyjson.Object) float64 {
	values := make([]float64, len(trades))
	for i, trade := range trades {
		values[i] = profit(trade)
	}
	return pynum.Sum(values)
}

func closedDate(text string) (pytime.Date, bool) {
	at, err := pytime.Strptime(text, "%d/%m/%Y")
	return pytime.DateOf(at), err == nil
}

func geometricPercent(growths []float64) any {
	if len(growths) == 0 {
		return nil
	}
	logs := make([]float64, len(growths))
	for i, growth := range growths {
		if growth <= 0 {
			return -100.0
		}
		logs[i] = pynum.Log(growth)
	}
	return pynum.Round(float64((pynum.Exp(pynum.Sum(logs)/float64(len(growths)))-1)*100), 4)
}

// pace is the run's day growths as the paths draw them.
type pace struct {
	object          *pyjson.Object
	growths, traded int
	partial         int
	guardDay        string
	emptied         bool
}

// early gives, on a day closing early at 13:00 New York, when entries end and when what is held is sold.
func early(day pytime.Date, chosen *settings.Settings) (entriesEnd, sale float64, err error) {
	at := pytime.Timestamp(day.Localize(13, 0, 0, pytime.MustZone("America/New_York")))
	closeAt, err := market.ParseClock(chosen.CloseAt)
	if err != nil {
		return 0, 0, err
	}
	end := chosen.EndHour.Float()
	risky := float64(chosen.RiskyHour.Float()*60) + chosen.RiskyMinute.Float()
	entriesEnd = at - float64((float64(end*60)-risky)*60)
	sale = at - float64((float64(end*60)-float64(closeAt.Hour*60+closeAt.Minute))*60)
	return entriesEnd, sale, nil
}

// guardDay is the first day the account guard refused an entry: entries stayed paused from then to the run's end.
func guardDay(signals []*pyjson.Object) string {
	first := ""
	for _, signal := range signals {
		if rule, _ := signal.Get("rule").(string); rule == rules.GuardedAccount && pyjson.Truthy(signal.Get("day")) {
			if day := pytext.Str(signal.Get("day")); first == "" || day < first {
				first = day
			}
		}
	}
	return first
}

func paced(in *Input, chosen *settings.Settings, capital float64, signals []*pyjson.Object) (*pace, error) {
	byDay := map[string][]*pyjson.Object{}
	for _, trade := range in.Trades {
		if day, is := trade.Get("day").(string); is {
			byDay[day] = append(byDay[day], trade)
		}
	}
	own := map[pytime.Date]bool{}
	for _, text := range chosen.ClosedDates {
		if day, is := closedDate(text); is {
			own[day] = true
		}
	}
	p := &pace{}
	if chosen.PauseBelow.Float() > 0 || chosen.PauseDrawdown.Float() > 0 {
		p.guardDay = guardDay(signals)
	}
	var tested []*pyjson.Object
	for _, record := range in.Days {
		if status, _ := record.Get("status").(string); status == "tested" {
			tested = append(tested, record)
		}
	}
	text := func(record *pyjson.Object) string {
		day, _ := record.Get("day").(string)
		return day
	}
	slices.SortStableFunc(tested, func(a, b *pyjson.Object) int { return cmp.Compare(text(a), text(b)) })

	us := newUSMarket(in.Calendar)
	account := capital
	growths, earlyGrowths := []float64{}, []float64{}
	used, earlyUsed := []string{}, []string{}
	leftOut := []*pyjson.Object{}
	held := 0
	for _, record := range tested {
		written := text(record)
		day, err := pytime.ParseDate(written)
		if err != nil {
			continue
		}
		found, special, estimated := us.on(day)
		leave := func(why string, name any, guessed bool) {
			leftOut = append(leftOut, pyjson.Obj("day", written, "why", why, "name", name, "estimated", guessed))
		}
		switch {
		case p.emptied:
			leave(afterEmpty, nil, false)
			continue
		case p.guardDay != "" && written > p.guardDay:
			leave(afterGuard, nil, false)
			continue
		case special && !found.early:
			leave(usClosed, found.name, estimated)
			continue
		case own[day]:
			leave(ownClosed, nil, false)
			continue
		}
		opened := byDay[written]
		before := account
		account = max(0.0, account+profits(opened))
		growth := 0.0
		if before > 0 {
			growth = account / before
		}
		p.traded += len(opened)
		if pyjson.Truthy(record.Get("partial")) {
			p.partial++
		}
		if special {
			// A day that closed early was traded as one: it is a morning as it stands.
			earlyGrowths = append(earlyGrowths, pynum.Round(growth, 8))
			earlyUsed = append(earlyUsed, written)
		} else {
			growths = append(growths, pynum.Round(growth, 8))
			used = append(used, written)
			entriesEnd, sale, err := early(day, chosen)
			if err != nil {
				return nil, err
			}
			var morning []*pyjson.Object
			for _, trade := range opened {
				if moment(objectAt(trade, "entry").Get("decided_at")) < entriesEnd {
					morning = append(morning, trade)
					if moment(objectAt(trade, "exit").Get("filled_at")) > sale {
						held++
					}
				}
			}
			kept := 0.0
			if before > 0 {
				kept = pynum.Round(max(0.0, before+profits(morning))/before, 8)
			}
			earlyGrowths = append(earlyGrowths, kept)
			earlyUsed = append(earlyUsed, written)
		}
		if account <= 0 {
			p.emptied = true
		}
	}
	var returned, guarded any
	if capital > 0 {
		returned = pynum.Round(float64((account/capital-1)*100), 4)
	}
	if p.guardDay != "" {
		guarded = p.guardDay
	}
	p.growths = len(growths)
	p.object = pyjson.Obj(
		"days_used", used, "growths", growths, "early_days_used", earlyUsed, "early_growths", earlyGrowths,
		"left_out", leftOut, "trades_used", p.traded, "partial_days", p.partial, "held_past_early_sale", held,
		"geometric_mean_percent", geometricPercent(growths), "early_geometric_mean_percent", geometricPercent(earlyGrowths),
		"account_return_percent", returned, "sample", figures.SampleSize(p.traded, len(used)), "guard_day", guarded,
		"emptied", p.emptied,
	)
	return p, nil
}

func ruleConfig(list []any, kind string) *pyjson.Object {
	for _, one := range list {
		rule, is := one.(*pyjson.Object)
		if named, _ := rule.Get("rule_type").(string); is && named == kind {
			return objectAt(rule, "rule_config")
		}
	}
	return nil
}

// closedDates are the configuration's market_closed_dates (DD/MM/YYYY, as the trader reads them), and those it cannot.
func closedDates(list []any) (days map[pytime.Date]bool, unreadable []string) {
	days, unreadable = map[pytime.Date]bool{}, []string{}
	written := ruleConfig(list, "market_closed_dates").List("market_closed_dates")
	for _, one := range written {
		text, is := one.(string)
		day, read := closedDate(text)
		if is && read {
			days[day] = true
		} else {
			unreadable = append(unreadable, pytext.Str(one))
		}
	}
	return days, unreadable
}

// daysToCome are every weekday from start to end the trader takes entries on, each full or an early close, and those it
// takes none on, each with why: the US market closed, or a closed date of the configuration, which wins over an early
// close as the trader reads it. from is the first of them whose kind is estimated, those taken before those skipped.
func daysToCome(start, end pytime.Date, calendar *market.DaysCalendar, closed map[pytime.Date]bool) (
	days, skipped []*pyjson.Object, from any) {
	us := newUSMarket(calendar)
	days, skipped = []*pyjson.Object{}, []*pyjson.Object{}
	var taken, left any
	for day := start; !day.After(end); day = day.Add(1) {
		if weekday(day) >= 5 {
			continue
		}
		found, special, estimated := us.on(day)
		into, first := &days, &taken
		var said *pyjson.Object
		switch {
		case closed[day]:
			into, first, estimated = &skipped, &left, false
			said = pyjson.Obj("day", day.String(), "why", configClosed, "name", "A closed date of WATA's", "estimated", false)
		case special && !found.early:
			into, first = &skipped, &left
			said = pyjson.Obj("day", day.String(), "why", usClosed, "name", found.name, "estimated", estimated)
		case special:
			said = pyjson.Obj("day", day.String(), "kind", "early_close", "close_new_york", found.clock, "name", found.name,
				"estimated", estimated)
		default:
			said = pyjson.Obj("day", day.String(), "kind", "full", "estimated", estimated)
		}
		*into = append(*into, said)
		if estimated && *first == nil {
			*first = day.String()
		}
	}
	if taken != nil {
		return days, skipped, taken
	}
	return days, skipped, left
}

// firstDay is the weekday after today in the zone.
func firstDay(now time.Time, zone *time.Location) pytime.Date {
	day := pytime.DateOf(now.In(zone)).Add(1)
	for weekday(day) >= 5 {
		day = day.Add(1)
	}
	return day
}

// lastDay is the day before the same date some years later: from a 29 February too, a year without one giving 1 March.
func lastDay(first pytime.Date) pytime.Date {
	year, month, day := first.Parts()
	return pytime.NewDate(year+years, month, day).Add(-1)
}

func notes(run *pyjson.Object) []string {
	found := []string{}
	owned := run.List("own_rules")
	for _, one := range []struct {
		held any
		said string
	}{
		{slices.Contains(owned, any("two_parts")), "Its positions are sold in two parts, which WATA does not do"},
		{slices.Contains(owned, any("limit")), "Its turbos are bought with a limit, which WATA does not do: how Saxo fills one is a model"},
		{run.Get("stale"), "Made with older backtest code: its days may be traded otherwise today"},
		{run.Get("forward_of"), "A forward check's run: the days after its candidate's, at the candidate's settings"},
		{run.Get("calibrated_of"), "A run made again with what WATA's live trades measured"},
		{run.Get("decomposes"), "The run without the day's caps: its days are not WATA's as configured"},
		{objectAt(run, "paper").Get("report"), "A paper report: the signals the rule raised, traded on the recorded turbos"},
	} {
		if pyjson.Truthy(one.held) {
			found = append(found, one.said)
		}
	}
	return found
}

// Project is a finished run's projection inputs; a run that has none at all (a sweep, a run not finished) is answered
// with why.
func Project(in Input) (*pyjson.Object, error) {
	runID := pytext.Str(in.Run.Get("id"))
	if why := Check(in.Run); why != "" {
		return Refused(in.Run.Get("id"), why), nil
	}
	file := in.Settings
	if file == nil {
		file = &pyjson.Object{}
	}
	chosen, err := settings.Read(file)
	if err != nil {
		return nil, err
	}
	capital, is := pyjson.Real(objectAt(objectAt(in.Run, "summary"), "money").Get("capital"))
	if !is {
		capital = chosen.Capital.Float()
	}
	var signals []*pyjson.Object
	if (chosen.PauseBelow.Float() > 0 || chosen.PauseDrawdown.Float() > 0) && in.Signals != nil {
		if signals, err = in.Signals(); err != nil {
			return nil, err
		}
	}
	p, err := paced(&in, &chosen, capital, signals)
	if err != nil {
		return nil, err
	}

	zoneName := in.Zone
	if named := ruleConfig(in.Rules, "market_hours").Get("timezone"); pyjson.Truthy(named) {
		zoneName = pytext.Str(named)
	}
	zone, err := pytime.Zone(zoneName)
	if err != nil {
		return nil, err
	}
	first := firstDay(in.Now, zone)
	last := lastDay(first)
	closed, unreadable := closedDates(in.Rules)
	days, skipped, estimatedFrom := daysToCome(first, last, in.Calendar, closed)

	said := notes(in.Run)
	if p.partial > 0 {
		said = append(said, partialSaid(p.partial))
	}
	if p.guardDay != "" {
		said = append(said, "The account guard paused its entries on "+p.guardDay+
			": the days after are left out, and the paths never pause")
	}
	if p.emptied {
		said = append(said, "The account was emptied: the days after are left out, and a path can end at nothing")
	}
	var whyNot, until, calendarError any
	if p.traded == 0 {
		whyNot = "The run made no trade: there is no pace to draw"
	} else if p.growths < leastDays {
		whyNot = counted.Of(p.growths, "day") + " to draw from: " + strconv.Itoa(leastDays) + " at least are needed, and many more to believe it"
	}
	if in.Calendar != nil && in.Calendar.Until != (pytime.Date{}) {
		until = in.Calendar.Until.String()
	}
	if in.CalendarError != "" {
		calendarError = in.CalendarError
	}
	return pyjson.Obj(
		"usable", whyNot == nil, "why_not", whyNot, "run_id", in.Run.Get("id"), "from", first.String(), "to", last.String(),
		"capital", capital, "seed", Seed(runID), "market_timezone", zoneName,
		"calendar", pyjson.Obj("until", until, "estimated_from", estimatedFrom, "error", calendarError,
			"config_unreadable", unreadable),
		"days", days, "skipped", skipped, "pace", p.object, "notes", said,
	), nil
}

// partialSaid says how many of the days a pace rests on were recorded in part.
func partialSaid(days int) string {
	if days == 1 {
		return "1 of its days was recorded for less than its whole hours"
	}
	return strconv.Itoa(days) + " of its days were recorded for less than their whole hours"
}
