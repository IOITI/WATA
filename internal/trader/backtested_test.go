package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	backtest "github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// The trader and the backtests share the checks on an entry (internal/rules), and each goes through them by itself: the trader
// by its list, for it reads WATA's rows between two of them, a backtest by rules.Entry.Check. Whatever is wrong with an entry,
// one thing or several, both must refuse it for the same reason. With a check on one side alone, or in another place, the
// backtests would no longer trade as WATA does.
func TestABacktestRefusesAnEntryForTheTradersReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, 10, 14, 12, 30, 0, 0, time.UTC))) // a Wednesday, as the CPI comes out
		refusals := map[string]int{}
		for wrong := range 1 << len(troubles) {
			asked, set := fine(), []string{}
			for i, trouble := range troubles {
				if wrong>>i&1 == 1 {
					trouble.set(asked)
					set = append(set, trouble.check)
				}
			}
			by, live, stands := asked.ofTheTrader(t)
			refusals[by]++
			backtested := asked.rule.Check(&asked.moment)
			if (live == nil) != (backtested == nil) || live != nil && *live != *backtested {
				t.Fatalf("with %q wrong, the trader's answer is %v, a backtest's %v", set, live, backtested)
			}
			if m := &asked.moment; stands != asked.rule.SignalStands(m.Now, m.SignalAt, m.Indice, m.Confidence) {
				t.Fatalf("with %q wrong, the trader says whether the signal stands (%v), and a backtest the other way", set, stands)
			}
			if wrong == 0 && by != "" || len(set) == 1 && by != set[0] {
				t.Errorf("with %q wrong, the check that refuses is %q", set, by)
			}
			if len(set) == len(troubles) {
				for _, given := range []any{asked.moment, asked.rule, asked.rule.Limits} {
					value := reflect.ValueOf(given)
					for i := range value.NumField() {
						if value.Field(i).IsZero() {
							t.Errorf("%s: %s is never set here. If a rule reads it, make it a trouble of this test, and see that the trader checks it too",
								value.Type(), value.Type().Field(i).Name)
						}
					}
				}
			}
		}
		for _, one := range (&checks{}).all() {
			// A backtest has no login at Saxo.
			if refusals[one.name] == 0 && one.name != "Saxo's login" {
				t.Errorf("the trader checks %q, which refuses nothing here: rules.Entry.Check goes through it too, or this test says why not", one.name)
			}
		}
	})
}

// entryAsked is an entry with where the account stands: as the trader reads it, and as a backtest does.
type entryAsked struct {
	rule   rules.Entry
	moment rules.Moment
	signal *pyjson.Object
	rows   *standing
	worth  float64
}

// standing are WATA's rows of the day.
type standing struct {
	account
	open    []postgres.OpenPosition
	percent float64
	results []float64
	trades  int
}

func (s *standing) OpenPositions(context.Context) ([]postgres.OpenPosition, error) {
	return s.open, nil
}
func (s *standing) PercentToday(context.Context) (float64, error)   { return s.percent, nil }
func (s *standing) TradesToday(context.Context) (int, error)        { return s.trades, nil }
func (s *standing) ResultsToday(context.Context) ([]float64, error) { return s.results, nil }

// fine is an entry that nothing refuses, now.
func fine() *entryAsked {
	now, paris := pytime.Now(), pytime.MustZone("Europe/Paris")
	return &entryAsked{
		rule: rules.Entry{
			MaxAge: 3600, Indices: []string{"us100"}, Trading: paris, Releases: market.News(),
			Hours:      rules.Hours{Zone: paris, Start: 8, End: 22, Risky: market.Clock{Hour: 21, Minute: 54}, Days: market.Days()},
			Guard:      rules.AccountGuard{BelowEUR: 500},
			Confidence: rules.Confidence{On: true, Least: 0.3},
			Limits: rules.Limits{
				NoEntryAbove: pynum.Real(1.25), MaxLoss: pynum.Whole(-25), CooldownMinutes: pynum.Whole(10), MaxTrades: pynum.Whole(8),
				Breakers: rules.DayBreakers{MaxLosses: 3},
			},
		},
		moment: rules.Moment{
			Now: epoch(now), SignalAt: epoch(now), Direction: turbo.Long, Indice: "us100", Confidence: new(0.9), Value: 1000, Peak: 1000, ValueKnown: true,
		},
		signal: pyjson.Obj("signal_uuid", "u1", "action", "long", "indice", "us100", "confidence", 0.9,
			"signal_timestamp", now.Format(pytime.Zulu), "alert_timestamp", now.Format(pytime.Zulu)),
		rows: &standing{}, worth: 1000,
	}
}

// troubles are what may be wrong with it, each with the check of the trader's that refuses for it.
var troubles = []struct {
	check string
	set   func(a *entryAsked)
}{
	{"the signal's age", func(a *entryAsked) {
		raised := pytime.Now().Add(-2 * time.Hour)
		a.signal.Set("alert_timestamp", raised.Format(pytime.Zulu))
		a.moment.SignalAt = epoch(raised)
	}},
	{"market hours", func(a *entryAsked) { a.rule.Hours.Closed = []string{"14/10/2026"} }},
	{"US releases", func(a *entryAsked) { a.rule.News = new(market.DefaultNewsRule()) }},
	{"the index", func(a *entryAsked) {
		a.signal.Set("indice", "de40")
		a.moment.Indice = "de40"
	}},
	{"the pause", func(a *entryAsked) {
		since := pytime.Now().Add(-time.Hour)
		a.rows.state.PausedSince, a.rows.state.PausedByAccountGuard = since, since
		a.moment.GuardedSince = epoch(since)
	}},
	{"the account guard", func(a *entryAsked) { a.worth, a.moment.Value = 400, 400 }},
	{"open positions", func(a *entryAsked) {
		a.rows.open = []postgres.OpenPosition{{Direction: "long"}}
		a.moment.Open = []turbo.Direction{turbo.Long}
	}},
	{"the day's result", func(a *entryAsked) { a.rows.percent, a.moment.Day = 1.5, 1.5 }},
	{"the cooldown after a loss", func(a *entryAsked) {
		lost := pytime.Now().Add(-4 * time.Minute)
		a.rows.state.LastLoss, a.moment.LastLoss = lost, epoch(lost)
	}},
	{"the day's trades", func(a *entryAsked) { a.rows.trades, a.moment.Trades = 8, 8 }},
	{"the day's breakers", func(a *entryAsked) {
		lost := []float64{-1, -2, -1}
		a.rows.results, a.moment.Results = lost, slices.Clone(lost)
	}},
	{"the signal's confidence", func(a *entryAsked) {
		a.signal.Set("confidence", 0.1)
		a.moment.Confidence = new(0.1)
	}},
}

// ofTheTrader is the check that refuses it at the trader and its refusal, "" and nil for none, and whether the signal itself
// stands whatever refused it.
func (a *entryAsked) ofTheTrader(t *testing.T) (by string, no *rules.Refusal, stands bool) {
	t.Helper()
	guard, _ := guarding(a.rule.Guard, &a.rows.account)
	c := &checks{
		rules: &a.rule, indices: pyjson.Obj("us100", 1909050), rows: a.rows, guard: guard,
		worth: func(context.Context) *float64 { return &a.worth }, login: func() string { return "" },
	}
	e := entryOf(a.signal, slog.New(slog.DiscardHandler))
	for _, one := range c.all() {
		if err := one.run(t.Context(), e); err != nil {
			if no = refusalIn(err); no == nil {
				t.Fatalf("%s: %v", one.name, err)
			}
			by = one.name
			break
		}
	}
	return by, no, c.stands(t.Context(), e)
}

// What an entry does is written twice, for the trader and for the backtests. It sells what is held before it buys, or after when
// cash is kept aside; refused, it sells what is held the other way; and an order that Saxo refuses for funds is sent again with
// fewer turbos. Whatever is held, set or wrong, both must sell and order the same turbos, and refuse in the same words. The
// size of an order also says whether the sale came before it, and it is held to what the day may still lose where it is set so.
func TestABacktestTradesAnEntryAsTheTraderDoes(t *testing.T) {
	seen := map[string]int{}
	for _, held := range []turbo.Direction{"", turbo.Long, turbo.Short} {
		for _, direction := range turbo.Directions {
			for _, wrong := range []string{"nothing", "the day's trades", "its age", "its index", "its confidence", "no turbo", "a dearer turbo", "a far dearer turbo"} {
				for set := range 8 * len(dayLimits) {
					one := &turning{held: held, direction: direction, wrong: wrong, reserves: set&1 > 0, sells: set&2 > 0, retries: set&4 > 0, limit: dayLimits[set/8]}
					backtested, before := one.backtested(t)
					if traded := one.traded(t, before); traded != backtested {
						t.Errorf("%+v:\n the trader: %s\n a backtest: %s", *one, traded, backtested)
					}
					if one.limit != 0 {
						switch _, orders, _ := strings.Cut(backtested, "ordered "); {
						case strings.Contains(backtested, rules.KindNoRoom):
							seen["no room left"]++
						case strings.Contains(orders, " ") && one.limit > -60:
							seen["held, and ordered again"]++
						}
					}
					outcome, _, _ := strings.Cut(backtested, " ")
					seen[outcome]++
					if strings.Contains(backtested, "Explicit Close") {
						seen[outcome+", and sold what was held"]++
					}
					if _, orders, _ := strings.Cut(backtested, "ordered "); strings.Contains(orders, " ") {
						seen[outcome+", ordered again"]++
					}
				}
			}
		}
	}
	for _, way := range []string{
		executed + ", and sold what was held", failed + ", and sold what was held", refused + ", and sold what was held",
		executed + ", ordered again", failed + ", ordered again", "no room left", "held, and ordered again",
	} {
		if seen[way] == 0 {
			t.Errorf("no entry is %s here, and this test says nothing of it: %v", way, seen)
		}
	}
}

// turning is an entry at 9:00:31 on 14 October 2026, with a position bought at 8:30, "" for none, and one thing wrong.
type turning struct {
	held, direction turbo.Direction
	wrong           string
	// A fifth of the cash is kept aside; a refused entry sells the other side; an order refused for funds is sent again.
	reserves, sells, retries bool
	// What the day may lose in percent, orders being sized to it; 0 when they are not.
	limit float64
}

// dayLimits leave the order whole, a little smaller, much smaller, and nothing to buy: a turbo is counted to lose 57 %.
var dayLimits = []float64{0, -60, -56, -30, -0.2}

const (
	turned = 9*3600 + 31 // the moment of the entry, in seconds of the day
	spread = 0.05
)

var (
	turningDay = time.Date(2026, 10, 14, 0, 0, 0, 0, pytime.MustZone("Europe/Paris"))
	uics       = map[turbo.Direction]int64{turbo.Long: 5001, turbo.Short: 5002}
	asks       = map[turbo.Direction]float64{turbo.Long: 5.05, turbo.Short: 6.05}
)

// ask is what a turbo costs at a second of the day.
func (o *turning) ask(direction turbo.Direction, at int) float64 {
	switch {
	case direction != o.direction:
	case o.wrong == "no turbo" && at > 8*3600+45*60:
		return 3.05 // under the prices bought
	case o.wrong == "a dearer turbo" && at > turned+9: // as the order comes, and not as it is sized
		return pynum.Round(asks[direction]*1.06, 2)
	case o.wrong == "a far dearer turbo" && at > turned+9:
		return pynum.Round(asks[direction]*1.5, 2)
	}
	return asks[direction]
}

// play is the configuration, with what WATA's rows hold. No price sells anything.
func (o *turning) play(managed ...any) *pyjson.Object {
	trades, aside, again := 8, 0, 0
	if o.wrong == "the day's trades" {
		trades = 1
	}
	if o.reserves {
		aside = 20
	}
	if o.retries {
		again = 2
	}
	loss, stop := -99.0, -99
	if o.limit != 0 {
		loss, stop = o.limit, -55
	}
	return pyjson.Obj("login", []any{[]any{0, nil, 2400000}}, "managed", managed, "trades", len(managed), "before", 1000.0,
		"rules", pyjson.Obj(
			"allowed_indices", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050")),
			"signal_validation", pyjson.Obj("max_signal_age_seconds", 60),
			"market_hours", pyjson.Obj("risky_trading_start_hour", 21, "risky_trading_start_minute", 54),
			"risk_management", pyjson.Obj("max_trades_per_day", trades, "size_to_day_loss", o.limit != 0),
			"day_trading", pyjson.Obj("percent_profit_wanted_per_days", 100.0, "max_day_loss_percent", loss,
				"dont_enter_trade_if_day_profit_is_more_than", 100.0, "close_position_time", "21:55")),
		"set", pyjson.Obj(
			"trade.config.position_management", pyjson.Obj("close_on_refused_entry", o.sells,
				"performance_thresholds", pyjson.Obj("stoploss_percent", stop, "max_profit_percent", 900)),
			"trade.config.position_sizing", pyjson.Obj("confidence_scaling", pyjson.Obj("enabled", true, "min_confidence_threshold", 0.5)),
			"trade.config.buying_power", pyjson.Obj("max_account_funds_to_use_percentage", 100, "reserve_cash_percent", aside,
				"safety_margins", pyjson.Obj("bid_calculation", 1, "funds_retry_percent", 4, "funds_retries", again))))
}

// signal is what is known of the entry: its indice, its confidence and how old it is.
func (o *turning) signal() (indice string, confidence float64, age time.Duration) {
	indice, confidence, age = "us100", 0.9, time.Second
	switch o.wrong {
	case "its age":
		age = time.Hour
	case "its index":
		indice = "de40"
	case "its confidence":
		confidence = 0.4
	}
	return indice, confidence, age
}

// dealt is what became of an entry: its outcome, why when it was refused, the sales it made and the size of each of its orders.
func dealt(outcome, reason string, sold []string, ordered []int) string {
	if outcome != refused && !strings.HasPrefix(reason, rules.KindNoRoom) { // why else it fails is said by each in its own words
		reason = ""
	}
	return fmt.Sprintf("%s %q, sold %q, ordered %v", outcome, reason, sold, ordered)
}

// backtested has a backtest go through it, and gives the position held before too.
func (o *turning) backtested(t *testing.T) (deal string, before *simulated.Trade) {
	c := brokertest.Configured(t, o.play(), t.TempDir())
	s := backtest.Live(pyjson.Obj("trade", c.Section("trade")), new(1000.0))
	fills, err := simulated.FillsFor(&s, &s, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	account, err := simulated.NewAccount(&s, fills)
	if err != nil {
		t.Fatal(err)
	}
	var turbos []*recorded.Series
	for _, direction := range turbo.Directions {
		one := &recorded.Series{Turbo: recorded.Turbo{UIC: new(uics[direction]), AssetType: "WarrantKnockOut", Direction: direction}}
		for at := 8 * 3600; at < 10*3600; at += recorded.Step {
			opens, closes := o.ask(direction, at), o.ask(direction, at+recorded.Step)
			one.Bars = append(one.Bars, recorded.Bar{
				At: turningDay.Unix() + int64(at), Open: opens - spread, High: max(opens, closes) - spread, Low: min(opens, closes) - spread,
				Close: closes - spread, AskOpen: opens, AskClose: closes,
			})
		}
		turbos = append(turbos, one)
	}
	var signals []simulated.Event
	comes := func(direction turbo.Direction, at int, indice string, confidence float64, age time.Duration) {
		moment := float64(turningDay.Unix() + int64(at))
		signals = append(signals, simulated.Event{ID: len(signals) + 1, Source: simulated.FromPine, Action: string(direction), Detail: &pyjson.Object{},
			ArrivedAt: moment, AlertAt: moment - age.Seconds(), Indice: indice, Confidence: &confidence})
	}
	if o.held != "" {
		comes(o.held, 8*3600+30*60, "us100", 0.9, 0)
	}
	indice, confidence, age := o.signal()
	comes(o.direction, turned, indice, confidence, age)
	account.Trade(recorded.NewDay(pytime.DateOf(turningDay), turningDay.Unix(), turningDay.Unix()+24*3600, "us100", turbos, nil), signals)

	entry := account.Signals[len(signals)-1]
	var sold []string
	var ordered []int
	for _, one := range entry.Refusals {
		ordered = append(ordered, one.Units)
	}
	if entry.Rule == simulated.FundsRefused && len(ordered) == 0 { // refused at once and not sent again: its reason alone says it
		var units int
		if _, err := fmt.Sscanf(entry.Reason, "Order rejected: %d turbos", &units); err != nil {
			t.Fatalf("%q does not say what was ordered: %v", entry.Reason, err)
		}
		ordered = append(ordered, units)
	}
	for _, one := range account.Trades {
		if one.SignalID == entry.ID {
			ordered = append(ordered, one.Units)
		} else {
			before = one
		}
		if one.Exit.SignalID == entry.ID {
			sold = append(sold, fmt.Sprintf("%d %s, %s", one.Units, one.Direction, one.Exit.Reason))
		}
	}
	return dealt(entry.Fate, entry.Reason, sold, ordered), before
}

// traded has the trader go through it, with a Saxo that holds what the backtest held.
func (o *turning) traded(t *testing.T, before *simulated.Trade) (deal string) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(turningDay.Add(turned * time.Second)))
		x := &venue{turning: o, cash: 1000}
		var managed []any
		if before != nil {
			x.cash -= before.Cost
			x.opens(before.Direction, before.Units)
			managed = append(managed, pyjson.Obj("position_id", "1", "action", string(before.Direction)))
		}
		x.floor = newFloor(t, o.play(managed...), &pyjson.Object{})
		x.Answer = x.answer
		trader, _ := over(t, x.floor, x, folder)
		trader.buyer.turbos = x
		indice, confidence, age := o.signal()
		now := time.Now().UTC()
		if err := trader.handle(t.Context(), pyjson.Obj("action", string(o.direction), "indice", indice, "confidence", confidence, "signal_uuid", "u2",
			"signal_timestamp", now.Add(-age).Format(pytime.Zulu), "alert_timestamp", now.Add(-age).Format(pytime.Zulu),
			"received_timestamp", now.Format(pytime.Zulu))); err != nil {
			t.Error(err)
		}
		trader.finish()
		kept := func(kind string) (rows []*pyjson.Object) {
			for _, one := range x.Told(kind) {
				event, _ := pyjson.UnmarshalString(one)
				rows = append(rows, event.([]any)[1].(*pyjson.Object))
			}
			return rows
		}
		var sold []string
		for _, one := range kept("request") {
			if one.Text("purpose") == "close" {
				sold = append(sold, fmt.Sprintf("%s, %s", x.sold, one.Text("reason")))
			}
		}
		decided := kept("journal")
		if len(decided) != 1 {
			t.Fatalf("%+v: journaled %v", *o, decided)
		}
		deal = dealt(decided[0].Text("outcome"), decided[0].Text("reason"), sold, x.ordered)
	})
	return deal
}

// venue is Saxo and the watchlist as the entry comes.
type venue struct {
	*turning
	*floor

	mu      sync.Mutex
	cash    float64
	open    []any // the positions held
	sold    string
	ordered []int // the size of each order to buy
}

func (x *venue) best(context.Context, any, turbo.Direction, *slog.Logger) (*pyjson.Object, error) {
	if x.wrong == "no turbo" {
		return nil, nil
	}
	return pyjson.Obj("selected_instrument", pyjson.Obj("uic", uics[x.direction], "asset_type", "WarrantKnockOut", "description", "a turbo", "symbol", "T",
		"currency", "EUR", "latest_ask", asks[x.direction], "latest_bid", asks[x.direction]-spread)), nil
}

func (x *venue) Find(context.Context, finder.Search) (*pyjson.Object, error) {
	return nil, &raised{"NoTurbosAvailableException", "No turbos in price range."}
}

func (x *venue) Details(context.Context, int, string) (*pyjson.Object, error) {
	return nil, errors.New("no stop is placed")
}

// opens gives the position of the last order, the one held before being the first's: both have the order's number.
func (x *venue) opens(direction turbo.Direction, units int) {
	id := strconv.Itoa(len(x.ordered) + 1)
	x.open = append(x.open, pyjson.Obj("PositionId", id, "PositionBase", pyjson.Obj("SourceOrderId", "order "+id, "Amount", units, "Uic", uics[direction],
		"AssetType", "WarrantKnockOut", "OpenPrice", asks[direction], "CanBeClosed", true, "Status", "Open")))
}

func (x *venue) answer(ctx context.Context, kind, path string, asked any) (*pyjson.Object, error) {
	x.mu.Lock()
	var answer *pyjson.Object
	switch kind {
	case "balance":
		worth := x.cash
		for _, one := range x.open {
			base := one.(*pyjson.Object).In("PositionBase")
			units, _ := pyjson.Real(base.Get("Amount"))
			price, _ := pyjson.Real(base.Get("OpenPrice"))
			worth += units * (price - spread)
		}
		answer = pyjson.Obj("SpendingPower", x.cash, "TotalValue", worth)
	case "positions":
		answer = pyjson.Obj("Data", slices.Clone(x.open))
	case "place":
		answer = x.takes(asked.(*pyjson.Object))
	default:
		answer = pyjson.Obj("Data", []any{})
	}
	x.mu.Unlock()
	if answer == nil {
		return x.Given(ctx, path, pyjson.Obj("status", 400, "reason", "Bad Request", "body", `{"ErrorInfo": {"ErrorCode": "InsufficientFunds", "Message": "No."}}`))
	}
	return x.Given(ctx, path, pyjson.Obj("status", 200, "body", answer))
}

// takes fills an order, nil when the cash does not cover it.
func (x *venue) takes(order *pyjson.Object) *pyjson.Object {
	uic, _ := pyjson.Whole(order.Get("Uic"))
	units, _ := pyjson.Whole(order.Get("Amount"))
	direction := turbo.Long
	if uic == uics[turbo.Short] {
		direction = turbo.Short
	}
	if order.Text("BuySell") == "Sell" {
		x.open = slices.DeleteFunc(x.open, func(one any) bool { return one.(*pyjson.Object).In("PositionBase").Get("Uic") == any(uic) })
		x.cash += float64(units) * (asks[direction] - spread)
		x.sold += fmt.Sprintf("%d %s", units, direction)
		return pyjson.Obj("OrderId", "a sale")
	}
	x.ordered = append(x.ordered, int(units))
	cost := float64(units) * x.ask(direction, turned+10)
	if cost > x.cash {
		return nil
	}
	x.cash -= cost
	x.opens(direction, int(units))
	return pyjson.Obj("OrderId", "order "+strconv.Itoa(len(x.ordered)+1))
}
