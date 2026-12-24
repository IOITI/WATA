// Package livecheck sets a signal rule's days side by side: what WATA really traded on its signals once it is live,
// what its paper day made of the same signals, and what the backtest configuration linked to it made of the same days,
// with that configuration's calibrated run.
//
// Every path keeps a signal's bar and its alert: the engine's journal is unique on them, and a Pine replay's signals
// and a paper run's keep bar_time and alert.title. A signal is known by both (its key), a trade by its entry signal's.
// A signal the replay raised at another bar than the engine is paired with it within the rule's tolerance, and said to
// be at another bar.
//
// The bridge says where a result went, in points: the sum of the trades' results (% of the turbo), which adds up
// exactly from one track to the next, each trade in one bucket. The day's compounded result is shown beside it, never
// mixed in.
//
//   - From the backtest to paper (the signals): not raised by the engine, raised by the engine only, traded on one side
//     only (a rule of WATA refused it on the other), the same signal at another bar, and the same signal filled
//     otherwise (the delay, the account, the slippage).
//   - From paper to live (the execution): not traded live (refused, failed, never sent), traded live only, another
//     turbo, and on the same turbo: the entry price, the moment of the exit (the price the live sale was decided on
//     against paper's exit) and the exit's fill.
//
// It reads nothing, and is not a part of a backtest: nothing here is in a run's code digest.
package livecheck

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/trades"
)

// The tracks of a day, in the order they are said.
const (
	Backtest   = "backtest"
	Calibrated = "calibrated"
	Paper      = "paper"
	Live       = "live"
)

var allTracks = []string{Backtest, Calibrated, Paper, Live}

// The script replayed on the recorded bars, and the engine's signals as they were raised live.
var (
	replayed = []string{Backtest, Calibrated}
	raised   = []string{Paper, Live}
)

func entry(action string) bool { return action == "long" || action == "short" }

func closing(action string) bool {
	return action == "close-position" || action == "close-long" || action == "close-short"
}

// Moment is a moment as epoch seconds: a time, ISO text (UTC when it names no zone) or a number.
func Moment(value any) (float64, bool) {
	switch v := value.(type) {
	case nil, bool:
		return 0, false
	case time.Time:
		return pytime.Timestamp(v), true
	default:
		if x, is := pyjson.Number(v); is {
			return x, finite(x)
		}
	}
	found, _, err := pytime.Parse(strings.ReplaceAll(pytext.Str(value), "Z", "+00:00"))
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(found), true
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// iso is a moment as a time of UTC, to the second; nil when it is none.
func iso(value any) *string {
	found, is := Moment(value)
	if !is {
		return nil
	}
	text := time.Unix(pynum.RoundInt(found), 0).UTC().Format("2006-01-02T15:04:05Z")
	return &text
}

// An underscore between two digits: what is left after it is taken out is no number where there were two.
var betweenDigits = regexp.MustCompile(`([0-9])_([0-9])`)

// number is float(value) when it can be one that is finite.
func number(value any) *float64 {
	x, is := pyjson.Number(value)
	if text, textual := value.(string); textual {
		written := pytext.Strip(text)
		// float() takes an underscore between two digits, and no hexadecimal.
		if !strings.ContainsAny(written, "xX") {
			var err error
			for betweenDigits.MatchString(written) {
				written = betweenDigits.ReplaceAllString(written, "$1$2")
			}
			x, err = strconv.ParseFloat(written, 64)
			is = err == nil
		}
	}
	if !is || !finite(x) {
		return nil
	}
	return &x
}

func rounded(x float64, digits int) *float64 {
	if !finite(x) {
		return nil
	}
	x = pynum.Round(x, digits)
	return &x
}

// seconds is the time from earlier to later, to the tenth; nil without either.
func seconds(later, earlier any) *float64 {
	first, has := Moment(later)
	second, too := Moment(earlier)
	if !has || !too {
		return nil
	}
	between := pynum.Round(first-second, 1)
	return &between
}

// keyOf is a signal's key whatever path it took, its bar's open to the second and its alert's title; "" without both.
func keyOf(barTime any, title string) string {
	at, is := Moment(barTime)
	if !is || title == "" {
		return ""
	}
	return strconv.FormatInt(pynum.RoundInt(at), 10) + "|" + title
}

func secondOf(key string) int64 {
	at, _, _ := strings.Cut(key, "|")
	n, _ := strconv.ParseInt(at, 10, 64)
	return n
}

// compounded is the results one after the other, each on the whole stake, to the thousandth.
func compounded(results []float64) float64 {
	level := 1.0
	for _, result := range results {
		level = float64(level * max(0.0, 1+result/100))
	}
	return pynum.Round((level-1)*100, 3)
}

// Signal is a signal of one track. What only a run keeps (Rule, ArrivedAt, DecidedAt, TradeID) is nil on the live
// track, and the other way round.
type Signal struct {
	Key             string
	At, ClosedAt    *string
	Action, Title   string
	Fate, Reason    any
	live            bool
	Rule, TradeID   any
	ArrivedAt       *string
	DecidedAt       *string
	Mode            any
	Engine, Trader  *pyjson.Object // Trader is nil when the trader journaled nothing
	PositionID, Ref any
}

// said is what a day says of a signal of one track.
func (s *Signal) said() any {
	if s == nil {
		return nil
	}
	o := &pyjson.Object{}
	set := func(name string, value any) {
		if value != nil {
			o.Set(name, value)
		}
	}
	set("fate", s.Fate)
	set("reason", s.Reason)
	set("rule", s.Rule)
	if s.Engine != nil {
		o.Set("engine", s.Engine)
	}
	if s.Trader != nil {
		o.Set("trader", s.Trader)
	}
	set("position_id", s.PositionID)
	set("mode", s.Mode)
	return o
}

// Trade is a trade of one track, simulated or real.
type Trade struct {
	Key                         string // "" for a run's trade whose signal has none
	ID, Direction               any
	UIC, Description            any // of its turbo
	DecidedAt, FilledAt, ExitAt *string
	EntryPrice, ExitPrice       *float64
	ExitReason, ExitGroup       any
	Result, Best, Worst         *float64 // in percent
	Units                       any
	Flags                       []any
	// Real is what the execution ledger measured of a real position, nil for a simulated trade.
	Real *Measured
}

// Measured is what the execution ledger measured of a real trade.
type Measured struct {
	// DecidedPrice is the price the sale was decided on (Saxo's bid, or the index's estimate between quotes).
	DecidedPrice *float64
	DecidedOn    *string
	AskDecided   *float64 // the ask the order was sized on
	// OrderSeconds are those from the bar's close to the purchase leaving (the signal's way to WATA, then WATA's
	// decision): what a Pine backtest's signal delay stands for.
	OrderSeconds                       *float64
	EntrySlippage, ExitSlippage, Delay *float64
}

// Object is the trade as the comparison shows it; nil without one.
func (t *Trade) Object() *pyjson.Object {
	if t == nil {
		return nil
	}
	var key any
	if t.Key != "" {
		key = t.Key
	}
	o := pyjson.Obj(
		"key", key, "id", t.ID, "direction", t.Direction,
		"turbo", pyjson.Obj("uic", t.UIC, "description", t.Description),
		"decided_at", pyjson.OrNull(t.DecidedAt), "filled_at", pyjson.OrNull(t.FilledAt),
		"entry_price", pyjson.OrNull(t.EntryPrice), "exit_at", pyjson.OrNull(t.ExitAt),
		"exit_price", pyjson.OrNull(t.ExitPrice), "exit_reason", t.ExitReason, "exit_group", t.ExitGroup,
		"result", pyjson.OrNull(t.Result), "best", pyjson.OrNull(t.Best), "worst", pyjson.OrNull(t.Worst),
		"units", t.Units, "flags", t.Flags)
	if m := t.Real; m != nil {
		o.Set("decided_price", pyjson.OrNull(m.DecidedPrice)).Set("decided_on", pyjson.OrNull(m.DecidedOn))
		o.Set("ask_decided", pyjson.OrNull(m.AskDecided)).Set("order_seconds", pyjson.OrNull(m.OrderSeconds))
		o.Set("entry_slippage_percent", pyjson.OrNull(m.EntrySlippage))
		o.Set("exit_slippage_percent", pyjson.OrNull(m.ExitSlippage)).Set("delay_percent", pyjson.OrNull(m.Delay))
	}
	return o
}

// orNull is the trade's object, or a JSON null.
func (t *Trade) orNull() any {
	if t == nil {
		return nil
	}
	return t.Object()
}

// Track is what one path made of a day: its signals and their trades by key, and the trades of no signal.
type Track struct {
	Signals map[string]*Signal
	Trades  map[string]*Trade
	Order   []string // the keys of a live track's trades, in the order their signals were raised
	Unkeyed []*Trade
}

func newTrack() *Track {
	return &Track{Signals: map[string]*Signal{}, Trades: map[string]*Trade{}}
}

func simulatedTrade(trade *pyjson.Object, key string) *Trade {
	of := func(name string) *pyjson.Object {
		o, _ := trade.Get(name).(*pyjson.Object)
		return o
	}
	bought, sold, turbo := of("entry"), of("exit"), of("turbo")
	reason := sold.Get("reason")
	// The simulator writes the price a sale was filled at as the exit's bid.
	price := sold.Get("price")
	if sold.Has("bid") {
		price = sold.Get("bid")
	}
	group := sold.Get("group")
	if !pyjson.Truthy(group) {
		text, _ := reason.(string)
		group = trades.ExitGroup(text)
	}
	flags, _ := trade.Get("flags").([]any)
	return &Trade{
		Key: key, ID: trade.Get("id"), Direction: trade.Get("direction"), UIC: turbo.Get("uic"),
		Description: turbo.Get("description"), DecidedAt: iso(bought.Get("decided_at")),
		FilledAt: iso(bought.Get("filled_at")), EntryPrice: number(bought.Get("price")),
		ExitAt: iso(sold.Get("filled_at")), ExitPrice: number(price), ExitReason: reason, ExitGroup: group,
		Result: number(trade.Get("performance_percent")), Best: number(trade.Get("max_performance_percent")),
		Worst: number(trade.Get("min_performance_percent")), Units: trade.Get("units"), Flags: append([]any{}, flags...),
	}
}

// identity is a signal's id as a key of a Python dict: 7, 7.0 are one, "7" is another.
func identity(id any) any {
	if x, is := pyjson.Real(id); is {
		return x
	}
	return id
}

// RunTrack is a run's signals and trades of a day, by key: those of a Pine replay or of a paper run, as their files
// hold them (both keep the bar and the alert); the scheduler's closes and a journal's signals have neither and are left
// out.
func RunTrack(signals, traded []*pyjson.Object) *Track {
	track := newTrack()
	keyOfSignal := map[any]string{}
	for _, record := range signals {
		action, _ := record.Get("action").(string)
		if !entry(action) && !closing(action) {
			continue
		}
		alert, _ := record.Get("alert").(*pyjson.Object)
		title, _ := alert.Get("title").(string)
		key := keyOf(record.Get("bar_time"), title)
		if key == "" {
			continue
		}
		keyOfSignal[identity(record.Get("id"))] = key
		if track.Signals[key] != nil {
			continue
		}
		track.Signals[key] = &Signal{
			Key: key, At: iso(record.Get("bar_time")), ClosedAt: iso(record.Get("bar_closed_at")), Action: action,
			Title: title, Fate: record.Get("fate"), Reason: record.Get("reason"), Rule: record.Get("rule"),
			ArrivedAt: iso(record.Get("arrived_at")), DecidedAt: iso(record.Get("decided_at")),
			TradeID: record.Get("trade_id"),
		}
	}
	for _, trade := range traded {
		key := keyOfSignal[identity(trade.Get("signal_id"))]
		found := simulatedTrade(trade, key)
		if key == "" || track.Trades[key] != nil {
			track.Unkeyed = append(track.Unkeyed, found)
		} else {
			track.Trades[key] = found
		}
	}
	return track
}

// realTrade is a real position as the comparison reads it, with what the execution ledger measured of it, if it did.
func realTrade(position *pyjson.Object, measured *ledger.Trade, key string) *Trade {
	text, _ := position.Get("position_close_reason").(string)
	found := &Measured{}
	if measured != nil {
		of := func(x *float64) *float64 {
			if x == nil || !finite(*x) {
				return nil
			}
			return x
		}
		found = &Measured{
			DecidedPrice: of(measured.PriceDecided), DecidedOn: measured.DecidedOn, AskDecided: of(measured.AskDecided),
			EntrySlippage: of(measured.EntrySlippage), ExitSlippage: of(measured.ExitSlippage), Delay: of(measured.Delay),
		}
		if to, order := measured.SignalToReceived, measured.ReceivedToOrder; to != nil && order != nil {
			found.OrderSeconds = rounded(pynum.Sum([]float64{*to, *order}), 1)
		}
	}
	return &Trade{
		Key: key, ID: pytext.Str(position.Get("position_id")), Direction: position.Get("action"),
		UIC: position.Get("instrument_uic"), Description: position.Get("instrument_name"),
		FilledAt: iso(position.Get("execution_time_open")), EntryPrice: number(position.Get("position_open_price")),
		ExitAt: iso(position.Get("execution_time_close")), ExitPrice: number(position.Get("position_close_price")),
		ExitReason: position.Get("position_close_reason"), ExitGroup: trades.ExitGroup(text),
		Result: number(position.Get("position_total_performance_percent")),
		Best:   number(position.Get("position_max_performance_percent")),
		Worst:  number(position.Get("position_min_performance_percent")), Flags: []any{}, Real: found,
	}
}

// LiveTrack is the signals a rule raised on a day (the engine's journal, each row with what the trader made of it as
// "trader") and the real positions they opened, by key.
func LiveTrack(rows, positions []*pyjson.Object, measured []*ledger.Trade) *Track {
	byPosition := map[string]*pyjson.Object{}
	for _, position := range positions {
		if id := position.Get("position_id"); id != nil {
			byPosition[pytext.Str(id)] = position
		}
	}
	ledgers := map[string]*ledger.Trade{}
	for _, trade := range measured {
		ledgers[trade.ID] = trade
	}
	ordered := slices.Clone(rows)
	at := func(row *pyjson.Object) (float64, float64) {
		moment, _ := Moment(row.Get("raised_at"))
		id, _ := pyjson.Real(row.Get("id"))
		return moment, id
	}
	slices.SortStableFunc(ordered, func(a, b *pyjson.Object) int {
		first, one := at(a)
		second, other := at(b)
		return cmp.Or(cmp.Compare(first, second), cmp.Compare(one, other))
	})
	track := newTrack()
	for _, row := range ordered {
		title, _ := row.Get("alert_title").(string)
		key := keyOf(row.Get("bar_time"), title)
		if key == "" || track.Signals[key] != nil {
			continue
		}
		trader, _ := row.Get("trader").(*pyjson.Object)
		if trader.Len() == 0 {
			trader = nil
		}
		var position, told any
		id := ""
		if held := trader.Get("position_id"); held != nil {
			id = pytext.Str(held)
			position = id
		}
		fate, reason := book.Fate(row, trader)
		closedAt := row.Get("bar_closed_at")
		if trader != nil {
			told = pyjson.Obj("outcome", trader.Get("outcome"), "reason", trader.Get("reason"),
				"decided_seconds", pyjson.OrNull(seconds(trader.Get("decided_at"), closedAt)))
		}
		action, _ := row.Get("action").(string)
		uuid := ""
		if held := row.Get("signal_uuid"); pyjson.Truthy(held) {
			uuid = pytext.Str(held)
		}
		signal := &Signal{
			Key: key, At: iso(row.Get("bar_time")), ClosedAt: iso(closedAt), Action: action, Title: title, live: true,
			Mode: row.Get("mode"), Fate: fate, Reason: reason,
			Engine: pyjson.Obj("outcome", row.Get("outcome"),
				"raised_seconds", pyjson.OrNull(seconds(row.Get("raised_at"), closedAt)),
				"sent_seconds", pyjson.OrNull(seconds(row.Get("sent_at"), closedAt))),
			PositionID: position,
			// The address of its own page.
			Ref: book.AddressOf(uuid, row.Get("id")),
		}
		if told != nil {
			signal.Trader = told.(*pyjson.Object)
		}
		track.Signals[key] = signal
		if found := byPosition[id]; entry(action) && position != nil && found != nil {
			track.Trades[key] = realTrade(found, ledgers[id], key)
			track.Order = append(track.Order, key)
		}
	}
	return track
}
