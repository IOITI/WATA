package rules

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// The names of what refuses an entry, which the backtests count by. The day's breakers have two more.
const (
	SignalAge      = "signal_age"
	ClosedDate     = "closed_date"
	MarketHours    = "market_hours"
	RiskyHours     = "risky_hours"
	MacroNews      = "macro_news"
	UnknownIndice  = "indice"
	GuardedAccount = "account_guard"
	Duplicate      = "duplicate"
	DayProfit      = "day_profit"
	DayLoss        = "day_loss"
	Cooldown       = "cooldown"
	MaxTrades      = "max_trades"
	LowConfidence  = "confidence"
)

// Refusal is what refuses an entry: the name of the rule, and the trader's words.
type Refusal struct{ Rule, Reason string }

func (r *Refusal) Error() string { return r.Reason }

func refuse(rule, format string, values ...any) *Refusal {
	return &Refusal{rule, fmt.Sprintf(format, values...)}
}

// Hours are when a new position may be opened on a day of the market: the market_hours and market_closed_dates rules,
// and the US market's own days.
type Hours struct {
	Zone       *time.Location // the clock these hours are read on
	Start, End int            // from an hour of the day until another
	Risky      market.Clock   // and none from this one to the end of the day
	Closed     []string       // the days without trading the operator set, DD/MM/YYYY
	Days       *market.DaysCalendar
}

// Entry is what an entry is checked against, whatever asks for it. Its checks are apart, for the trader reads what each
// one needs between two of them; Check goes through them in its order.
type Entry struct {
	MaxAge     int // of a signal, in seconds
	Hours      Hours
	News       *market.NewsRule // nil when no window is kept around the US releases
	Releases   *market.NewsCalendar
	Indices    []string // those the trader takes
	Guard      AccountGuard
	Limits     Limits
	Confidence Confidence
	Trading    *time.Location // the zone the words give an hour in
}

// Limits are what the day may still take.
type Limits struct {
	NoEntryAbove    pynum.Number // the day's result, in percent, no position is opened above
	MaxLoss         pynum.Number // nor below
	CooldownMinutes pynum.Number // after a losing trade; 0 for none
	MaxTrades       pynum.Number // a day; 0 for no limit
	Breakers        DayBreakers
}

// Moment is where the account stands as a signal comes: what Check reads.
type Moment struct {
	Now        float64
	SignalAt   float64 // the signal's own time, which its age is counted from
	Direction  turbo.Direction
	Indice     string
	Confidence *float64
	Open       []turbo.Direction // of the positions held
	Day        float64           // the day's result, in percent
	Results    []float64         // of its closed trades, in the order they closed
	Trades     int               // the day's entries
	LastLoss   float64           // when a trade last lost; 0 when none did
	// The account's value and the highest it had, read when the guard watches; and since when it paused entries, 0 when
	// it did not.
	Value, Peak  float64
	ValueKnown   bool
	GuardedSince float64
}

// Check is what refuses an entry, or nil: the first of the trader's checks that does.
func (e *Entry) Check(m *Moment) *Refusal {
	if refused := e.Age(m.Now, m.SignalAt); refused != nil {
		return refused
	}
	if refused := e.Market(m.Now); refused != nil {
		return refused
	}
	if refused := e.Release(m.Now); refused != nil {
		return refused
	}
	if refused := e.Indice(m.Indice); refused != nil {
		return refused
	}
	if m.GuardedSince != 0 {
		return Paused("the account guard", pytime.FromTimestamp(m.GuardedSince, time.UTC))
	}
	if m.ValueKnown {
		if refused := e.Account(m.Value, m.Peak); refused != nil {
			return refused
		}
	}
	if slices.Contains(m.Open, m.Direction) {
		return AlreadyOpen(m.Direction)
	}
	if refused := e.DayResult(m.Day); refused != nil {
		return refused
	}
	if refused := e.AfterLoss(m.Now, m.LastLoss); refused != nil {
		return refused
	}
	if refused := e.TradesToday(m.Trades); refused != nil {
		return refused
	}
	if refused := e.Breakers(m.Results); refused != nil {
		return refused
	}
	return e.Confident(m.Confidence)
}

// SignalStands says whether a signal's own checks pass (its age, its index, its confidence), whatever refused it first.
// A refused entry sells the positions held the other way only then: a signal that is not believed sells nothing.
func (e *Entry) SignalStands(now, signalAt float64, indice string, confidence *float64) bool {
	return e.Age(now, signalAt) == nil && e.Indice(indice) == nil && e.Confident(confidence) == nil
}

// Age refuses a signal too old. A signal's time is to the second.
func (e *Entry) Age(now, signalAt float64) *Refusal {
	if now-math.Trunc(signalAt) > float64(e.MaxAge) {
		return &Refusal{SignalAge, "Signal timestamp is too old"}
	}
	return nil
}

// Market refuses an entry when the market is closed, or soon will be, by the clock of the decision.
func (e *Entry) Market(now float64) *Refusal {
	hours := &e.Hours
	local := pytime.FromTimestamp(now, hours.Zone)
	if len(hours.Closed) > 0 && slices.Contains(hours.Closed, local.Format("02/01/2006")) {
		return refuse(ClosedDate, "Breaking trading rule : Today, %s, is a market closed date.", pytime.Text(local))
	}
	today := pytime.DateOf(local)
	if hours.Days != nil {
		if closed, is := hours.Days.Closed(today); is {
			return &Refusal{ClosedDate, closed.ClosedRefusal()}
		}
	}
	hour, minute, _ := local.Clock()
	if hour < hours.Start || hour >= hours.End {
		return &Refusal{MarketHours, "Signal is outside of market hours."}
	}
	if hour > hours.Risky.Hour || hour == hours.Risky.Hour && minute >= hours.Risky.Minute {
		return &Refusal{RiskyHours, "Signal is refused due to risky market hours."}
	}
	if hours.Days != nil {
		if early, is := hours.Days.EarlyClose(today); is {
			if last := early.EntriesEnd(hours.End, hours.Risky); now >= last {
				return &Refusal{RiskyHours, early.EarlyCloseRefusal(last, e.Trading)}
			}
		}
	}
	return nil
}

// Release refuses an entry in the window kept around a US release. Without its calendar none is kept: the window is a
// filter, not a safeguard.
func (e *Entry) Release(now float64) *Refusal {
	if e.News == nil || e.Releases == nil {
		return nil
	}
	if window, in := e.News.WindowAt(e.Releases, now); in {
		return &Refusal{MacroNews, window.Refusal(e.Trading)}
	}
	return nil
}

// Indice refuses an index the trader does not take.
func (e *Entry) Indice(indice string) *Refusal {
	if slices.Contains(e.Indices, indice) {
		return nil
	}
	return refuse(UnknownIndice, "Breaking trading rule : Indice '%s' does not exist in the provided dictionary.", indice)
}

// Paused is the refusal of any entry while new ones are paused: by the operator, or by a guard.
func Paused(by string, since time.Time) *Refusal {
	return refuse(GuardedAccount, "Breaking trading rule: New entries are paused by %s since %s.", by, pytime.Text(since))
}

// Account refuses an entry when the account guard trips at the account's value, given its highest.
func (e *Entry) Account(value, peak float64) *Refusal {
	if !e.Guard.On() {
		return nil
	}
	if reason := e.Guard.Trip(value, peak); reason != "" {
		return Tripped(reason)
	}
	return nil
}

// Tripped is the refusal of the entry at which the account guard tripped, for the reason it gave.
func Tripped(reason string) *Refusal {
	return refuse(GuardedAccount, "Breaking trading rule: %s: new entries are paused until the operator resumes them.", reason)
}

// AlreadyOpen is the refusal of an entry while a position of its direction is held.
func AlreadyOpen(direction turbo.Direction) *Refusal {
	return refuse(Duplicate, "Duplicate signal: %s position already open", direction)
}

// DayResult refuses an entry once the day has gained enough, or lost enough.
func (e *Entry) DayResult(percent float64) *Refusal {
	if percent >= e.Limits.NoEntryAbove.Float() {
		return refuse(DayProfit, "Breaking trading rule : The current profit percentage (%s) is more than the "+
			"allowed percentage (%s), so no more trade are allowed for today.", pynum.Repr(percent), e.Limits.NoEntryAbove)
	}
	if percent <= e.Limits.MaxLoss.Float() {
		return refuse(DayLoss, "Breaking trading rule : The current loss percentage (%s) has reached the "+
			"maximum allowed loss (%s), so no more trade are allowed for today.", pynum.Repr(percent), e.Limits.MaxLoss)
	}
	return nil
}

// AfterLoss refuses an entry too soon after a losing trade, sold at lastLoss (0: none lost).
func (e *Entry) AfterLoss(now, lastLoss float64) *Refusal {
	minutes := e.Limits.CooldownMinutes
	if minutes.Float() <= 0 || lastLoss == 0 {
		return nil
	}
	end := lastLoss + float64(minutes.Float()*60)
	if now >= end {
		return nil
	}
	return refuse(Cooldown, "Breaking trading rule: Cooldown active after last loss. Remaining: %ss (cooldown: %smin)",
		pynum.Fixed(end-now, 0), minutes)
}

// TradesToday refuses an entry once the day had its trades.
func (e *Entry) TradesToday(count int) *Refusal {
	if most := e.Limits.MaxTrades; most.Float() > 0 && float64(count) >= most.Float() {
		return refuse(MaxTrades, "Breaking trading rule: Maximum trades per day reached (%d/%s).", count, most)
	}
	return nil
}

// Breakers refuses an entry once the day's breakers are open, after its closed results.
func (e *Entry) Breakers(results []float64) *Refusal {
	if !e.Limits.Breakers.On() {
		return nil
	}
	if name, words := e.Limits.Breakers.Refusal(results); name != "" {
		return &Refusal{name, words}
	}
	return nil
}

// Confident refuses a signal under the confidence asked of it. One that says none passes.
func (e *Entry) Confident(confidence *float64) *Refusal {
	if e.Confidence.On && confidence != nil && *confidence < e.Confidence.Least {
		return refuse(LowConfidence, "Breaking trading rule: Signal confidence (%.2f) is below minimum threshold (%.2f).",
			*confidence, e.Confidence.Least)
	}
	return nil
}
