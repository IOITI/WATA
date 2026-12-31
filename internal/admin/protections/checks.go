// Package protections is what keeps the account safe while a signal rule trades live (src/admin/live_safety.py): each
// protection said as on, off or to see to, with where it is set, and what the account's value buys under the live
// settings. It reads and says; it changes nothing.
package protections

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/livecheck"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	pass = "pass"
	open = "open"
	fail = "fail"
	// calendarAhead are the days before its end from which the calendar of US releases is said to need keeping ahead.
	calendarAhead = 30
	// mostEntries is the share of the entries the "most entries" figure covers, in percent.
	mostEntries = 90
	// paperDays are a rule's days on paper read for its entries when no backtest is linked to it.
	paperDays = 30
	fullLevel = "FullTradingAndChat"

	dayTrading = "day_trading"
	riskRule   = "risk_management"
	macroRule  = "macro_news"

	maxDayLoss    = "trade.rules[" + dayTrading + "].rule_config.max_day_loss_percent"
	sizeToLoss    = "trade.rules[" + riskRule + "].rule_config.size_to_day_loss"
	lossesInARow  = "trade.rules[" + riskRule + "].rule_config.max_consecutive_losses"
	floorSetting  = "trade.rules[" + riskRule + "].rule_config.pause_below_balance_eur"
	edgeSetting   = "trade.rules[" + riskRule + "].rule_config.pause_when_edge_broken"
	releases      = "trade.rules[" + macroRule + "].rule_config.minutes_before"
	sourcesPath   = "trade.config.signal_sources"
	fullSession   = "trade.config.saxo_session.full_trading_level"
	safetySetting = "trade.config.buying_power.safety_margins.bid_calculation"
)

var sourceNames = map[string]string{"tradingview": "TradingView's alerts", "engine": "WATA's engine"}

// order is the page's: what keeps entries out now first, then the guards, then alerts.
var order = []string{"signal_source", "saxo", "paused", "funds", "day_limits", "breakers", "account_guard",
	"edge_guard", "release_window", "telegram"}

func link(path string, whole bool) any {
	if found := catalog.Link(path, whole); found != nil {
		return found
	}
	return nil
}

func to(href string) any { return pyjson.Obj("href", href) }

func check(id, label, state, detail string, leads any) *pyjson.Object {
	return pyjson.Obj("id", id, "label", label, "state", state, "detail", detail, "link", leads)
}

// notRead is a protection whose facts could not be read: said, never guessed.
func notRead(id, label string, err error) *pyjson.Object {
	return check(id, label, open, "Not read: "+err.Error(), nil)
}

// ruleConfig are a trading rule's settings in the configuration, as they are written; nil when the rule is not there.
func ruleConfig(config *pyjson.Object, kind string) any {
	entries := config.In("trade").List("rules")
	for _, entry := range entries {
		rule, is := entry.(*pyjson.Object)
		if is && rule.Get("rule_type") == kind {
			if found := rule.Get("rule_config"); pyjson.Truthy(found) {
				return found
			}
			return &pyjson.Object{}
		}
	}
	return nil
}

func object(value any) *pyjson.Object {
	if found, is := value.(*pyjson.Object); is {
		return found
	}
	return &pyjson.Object{}
}

func euros(value float64) string  { return pynum.Grouped(value, 2) + " €" }
func number(value float64) string { return pynum.General(value, 6) }

// signalSource says whether the rule's indice takes the engine's signals as the web server runs.
func signalSource(rule, webhook *pyjson.Object) *pyjson.Object {
	const id, label = "signal_source", "Signal source"
	leads := link(sourcesPath, false)
	indice := "?"
	if found := rule.Get("indice"); pyjson.Truthy(found) {
		indice = pytext.Str(found)
	}
	if webhook == nil {
		return check(id, label, open, "The web server did not say where it takes each index's signals from (not "+
			"reached, or older than v0.48.0).", leads)
	}
	source := "tradingview"
	if sources := webhook.In("sources"); sources.Has(indice) {
		source = pytext.Str(sources.Get(indice))
	}
	if source == "engine" {
		return check(id, label, pass, "The web server takes "+indice+"'s signals from WATA's engine and leaves "+
			"TradingView's webhook aside.", leads)
	}
	named, known := sourceNames[source]
	if !known {
		named = source
	}
	return check(id, label, fail, "The web server takes "+indice+"'s signals from "+named+": going live is refused "+
		"until "+indice+" is set to the engine and the web server restarted.", leads)
}

// saxoCheck is Saxo's login and the level it serves the services' session at.
func saxoCheck(status, session *pyjson.Object, wantedFull bool) *pyjson.Object {
	const id, label = "saxo", "Saxo login and session"
	if status == nil {
		return check(id, label, open, "Saxo's login was not read.", to("/system"))
	}
	if status.Get("where") != "none" &&
		(!pyjson.Truthy(status.Get("has_token")) || pyjson.Truthy(status.Get("refresh_token_expired"))) {
		return check(id, label, fail, "Saxo's login needs authorising again: nothing is traded until it is.", to("/system"))
	}
	level := session.Get("trade_level")
	if !pyjson.Truthy(level) {
		return check(id, label, pass, "Authorised; the trader has not said its session's level yet.", to("/system"))
	}
	if level == fullLevel {
		return check(id, label, pass, "Authorised; WATA's session is at Saxo's full level.", to("/system"))
	}
	if wantedFull || session.Get("wanted") == fullLevel {
		refused := ""
		if why := session.Get("request_error"); pyjson.Truthy(why) {
			refused = " (" + pytext.Str(why) + ")"
		}
		return check(id, label, fail, "Saxo serves WATA's session at "+pytext.Str(level)+", though the trader asks for "+
			"the full level"+refused+": another session (SaxoTraderGO) may hold it.", link(fullSession, false))
	}
	return check(id, label, open, "Authorised; Saxo serves WATA's session at "+pytext.Str(level)+", below the full "+
		"level, at which its prices come without delay: “Real-time prices” asks for it.", link(fullSession, false))
}

// pausedCheck says whether new entries are paused now, and by whom.
func pausedCheck(since time.Time, byAccount, byEdge bool, zone *time.Location) *pyjson.Object {
	const id, label = "paused", "New entries"
	if since.IsZero() {
		return check(id, label, pass, "Not paused: each of the rule's entry signals reaches the trader's rules.", to("/"))
	}
	who := "you"
	switch {
	case byAccount:
		who = "the account guard"
	case byEdge:
		who = "the edge guard"
	}
	return check(id, label, fail, "Paused by "+who+" since "+since.In(zone).Format("02 Jan 15:04")+": the rule's entry "+
		"signals are refused until you resume entries from the dashboard.", to("/"))
}

// wholeOf is Python's int(value or 0) of a setting.
func wholeOf(value any) int {
	found, _ := pyjson.Real(value)
	return int(found)
}

// dayLimits are the loss after which no entry is taken, and the trades a day at most.
func dayLimits(config *pyjson.Object) *pyjson.Object {
	const id, label = "day_limits", "The day's limits"
	day := object(ruleConfig(config, dayTrading))
	risk := object(ruleConfig(config, riskRule))
	loss, is := pyjson.Real(day.Get("max_day_loss_percent"))
	trades := wholeOf(risk.Get("max_trades_per_day"))
	cooldown := wholeOf(risk.Get("cooldown_after_loss_minutes"))
	first := "no limit on the trades of a day"
	if trades > 0 {
		first = strconv.Itoa(trades) + " trades a day at most"
	}
	second := "no pause after a stop-loss"
	if cooldown > 0 {
		second = strconv.Itoa(cooldown) + " min without an entry after a stop-loss"
	}
	others := first + "; " + second
	if !is || loss <= -100 {
		return check(id, label, open, "No loss caps the day: entries go on whatever the day lost; "+others+".",
			link(maxDayLoss, false))
	}
	refuses := "No new entry once the day is at " + number(loss) + " %; " + others + "."
	stop, given := pyjson.Kept(config.In("trade").In("config").In("position_management").In("performance_thresholds").Get("stoploss_percent"))
	if !given {
		stop = pynum.Whole(-15) // as the trader and the position monitor read it
	}
	limit := rules.DayLimitFrom(risk, pynum.Real(loss), stop)
	if !limit.On {
		return check(id, label, pass, refuses+notSized, link(maxDayLoss, false))
	}
	return check(id, label, pass, "Each order is small enough that its stop ("+number(stop.Float())+" %, counted "+number(limit.Overshoot)+
		" points further) leaves the account's day above "+number(loss)+" %. "+refuses, link(sizeToLoss, false))
}

// notSized is said of a day's loss that only refuses the entry after it.
const notSized = " It does not hold the day there: a day just above it still puts a whole order on its next trade, as orders are not sized to it."

func breakersCheck(config *pyjson.Object) *pyjson.Object {
	const id, label = "breakers", "The day's breakers"
	risk := ruleConfig(config, riskRule)
	leads := link(lossesInARow, risk == nil)
	found := rules.DayBreakersFrom(object(risk))
	if !found.On() {
		return check(id, label, open, "Off: a run of losing trades, or a fall from the day's best, does not end the "+
			"day's entries.", leads)
	}
	var said []string
	if found.MaxLosses > 0 {
		said = append(said, "after "+strconv.Itoa(found.MaxLosses)+" losing trades in a row")
	}
	if found.MaxDrawdown > 0 {
		said = append(said, "once the day is "+number(found.MaxDrawdown)+" points under its best")
	}
	return check(id, label, pass, "No new entry for the rest of the day "+strings.Join(said, " or ")+".", leads)
}

func accountGuard(config *pyjson.Object, value *float64) *pyjson.Object {
	const id, label = "account_guard", "Account guard"
	risk := ruleConfig(config, riskRule)
	leads := link(floorSetting, risk == nil)
	guard := rules.AccountGuardFrom(object(risk))
	if !guard.On() {
		return check(id, label, open, "Off: nothing pauses new entries as the account falls.", leads)
	}
	if guard.BelowEUR > 0 && value != nil && *value < guard.BelowEUR {
		return check(id, label, fail, "Its floor ("+euros(guard.BelowEUR)+") is above the account's value ("+
			euros(*value)+"): it pauses new entries at the trader's next look.", leads)
	}
	var said []string
	if guard.BelowEUR > 0 {
		said = append(said, "under "+euros(guard.BelowEUR))
	}
	if guard.DrawdownPercent > 0 {
		said = append(said, number(guard.DrawdownPercent)+" % under its highest since entries were last resumed")
	}
	return check(id, label, pass, "Pauses new entries once the account is "+strings.Join(said, " or ")+".", leads)
}

func texts(value any) []string {
	switch found := value.(type) {
	case []string:
		return found
	case []any:
		out := make([]string, len(found))
		for i, one := range found {
			out[i] = pytext.Str(one)
		}
		return out
	}
	return nil
}

// unableOf is why the edge guard could not pause entries on this rule's judgement, whatever its verdict; "" when it could.
func unableOf(entry, track *pyjson.Object) string {
	if track == nil {
		return ""
	}
	switch track.Get("verdict") {
	case "no_model":
		why := "too few days or trades"
		if reasons := texts(track.Get("reasons")); len(reasons) > 0 {
			why = reasons[0]
		}
		return "its reference cannot be drawn from (" + why + ")"
	case "no_edge_over_random":
		return "its reference does no better than random entries: there is no edge to watch"
	}
	sample := entry.In("model").In("reference").Get("sample")
	if !pyjson.Truthy(sample) {
		sample = track.Get("sample")
	}
	if sample == "too_few" {
		return "its reference rests on too few trades or days (30 trades and 20 days at least)"
	}
	if another := edgewatch.AnotherRule(texts(track.Get("rule_differs"))); another != "" {
		return another
	}
	if differ := texts(track.Get("settings_differ")); len(differ) > 0 {
		return "the live settings are not its reference's (" + strings.Join(differ[:min(4, len(differ))], ", ") + ")"
	}
	return ""
}

// guardFacts are what the edge guard's check is said from.
type guardFacts struct {
	enabled, on, liveReference, riskRule bool
	entry                                *pyjson.Object // the rule's judgement, nil without one
	leastTrades                          int
}

func edgeGuard(rule *pyjson.Object, facts guardFacts) *pyjson.Object {
	const id, label = "edge_guard", "Edge guard"
	switched := link(edgeSetting, !facts.riskRule)
	if !facts.enabled {
		return check(id, label, open, "Edge Watch is not running: it needs the backtests switched on.", switched)
	}
	ruleID := pytext.Str(rule.Get("id"))
	stateOff := open
	if facts.on {
		stateOff = fail
	}
	entry := facts.entry
	if entry == nil {
		meanwhile := ""
		if facts.liveReference {
			meanwhile = " Meanwhile its real trades are judged with WATA's other real trades against the live " +
				"reference, a replay of the signals WATA received: maybe another strategy's."
		}
		return check(id, label, stateOff, "No reference run of the rule: its real trades cannot be judged against its "+
			"own backtest. Make a run from the rule, then set it as its reference on the run's page."+meanwhile,
			to("/backtests/new?rule="+ruleID))
	}
	tracks := entry.In("tracks")
	real := tracks.In("real")
	track := real
	if track == nil {
		track = tracks.In("paper")
	}
	unable := unableOf(entry, track)
	reference := "its reference"
	if name := entry.In("reference").Get("name"); pyjson.Truthy(name) {
		reference = pytext.Str(name)
	}
	live := rule.Get("mode") == "live"
	soFar := ""
	if track != nil && live && real != nil {
		judged := any(0)
		if track.Has("tested") {
			judged = track.Get("tested")
		} else if track.Has("n") {
			judged = track.Get("n")
		}
		soFar = " " + pytext.Str(judged) + " of the " + strconv.Itoa(facts.leastTrades) +
			" real trades it waits for so far."
	}
	if !facts.on {
		why := ""
		if unable != "" {
			why = " (and could not act on this rule yet: " + unable + ")"
		}
		whose := "paper"
		if live {
			whose = "real"
		}
		return check(id, label, open, "Off: Edge Watch judges the rule's "+whose+" trades against "+reference+
			" and says a broken verdict on Telegram, never acted on"+why+".", switched)
	}
	if unable != "" {
		leads := switched
		if run := entry.In("reference").Get("run_id"); pyjson.Truthy(run) {
			leads = to("/backtests/" + pytext.Str(run))
		}
		if track.Has("rule_differs") {
			leads = to("/backtests/new?rule=" + ruleID)
		}
		return check(id, label, fail, "On, but it cannot act on this rule: "+unable+".", leads)
	}
	when := "its real trades once it is live (paper trades meanwhile)"
	if live {
		when = "its real trades"
	}
	return check(id, label, pass, "On: a broken verdict on "+when+" against "+reference+", with "+
		strconv.Itoa(facts.leastTrades)+" real trades or more, pauses new entries."+soFar, switched)
}

// releaseWindow is the window around US releases and its calendar's last known day.
func releaseWindow(config *pyjson.Object, calendar *market.NewsCalendar, today pytime.Date) *pyjson.Object {
	const id, label = "release_window", "US releases"
	found := ruleConfig(config, macroRule)
	leads := link(releases, found == nil)
	if found == nil {
		return check(id, label, open, "Off: entries are taken through FOMC, CPI, NFP and PCE releases, and what is held "+
			"is kept through them.", leads)
	}
	news, err := market.NewsRuleFrom(found)
	if err != nil {
		return check(id, label, fail, "Its settings cannot be read: "+err.Error()+".", leads)
	}
	var events []string
	for _, event := range market.Kinds {
		if slices.Contains(news.Kinds, event) {
			events = append(events, event)
		}
	}
	held := "what is held is kept through them"
	if news.FlattenMinutesBefore > 0 {
		held = "what is held is sold " + strconv.Itoa(news.FlattenMinutesBefore) + " min before"
	}
	said := "No entry from " + strconv.Itoa(news.MinutesBefore) + " min before " + strings.Join(events, ", ") + " to " +
		strconv.Itoa(news.MinutesAfter) + " min after (" + strconv.Itoa(news.MinutesAfterFOMC) +
		" after an FOMC statement); " + held
	until, known := calendar.KnownUntil(news.Kinds)
	if !known || until.Before(today.Add(calendarAhead)) {
		last := "no day"
		if known {
			last = until.String()
		}
		return check(id, label, fail, said+". Its calendar is known until "+last+": past it, entries go on through "+
			"releases.", leads)
	}
	return check(id, label, pass, said+". Its calendar is known until "+until.String()+".", leads)
}

func telegram(set, known bool) *pyjson.Object {
	const id, label = "telegram", "Telegram"
	leads := to("/config/credentials")
	if !known {
		return check(id, label, open, "Whether a Telegram bot is set could not be told.", leads)
	}
	if !set {
		return check(id, label, fail, "No Telegram bot: the guards' pauses, refused sales and Edge Watch's verdicts reach "+
			"nobody.", leads)
	}
	return check(id, label, pass, "Set: the guards' pauses, refused sales and Edge Watch's verdicts are said there.", leads)
}

// ── what the account can buy ──

// Entry is one entry as the trader chose its turbo: the ask it was sized on, when, and the signal's confidence.
type Entry struct {
	At, Ask    float64
	Confidence *float64
}

func entryOf(at any, ask any, confidence any) (Entry, bool) {
	price, isPrice := pyjson.Real(ask)
	if !pyjson.Truthy(at) {
		return Entry{}, false
	}
	moment, isMoment := livecheck.Moment(at)
	if !isPrice || price <= 0 || !isMoment {
		return Entry{}, false
	}
	found := Entry{At: moment, Ask: price}
	if sure, is := pyjson.Real(confidence); is {
		found.Confidence = &sure
	}
	return found, true
}

// EntriesOf are a run's entries: each trade's, and each signal refused for funds with the turbo chosen; oldest first.
func EntriesOf(trades, signals []*pyjson.Object) []Entry {
	found := []Entry{}
	for _, trade := range trades {
		bought := trade.In("entry")
		ask := bought.Get("ask")
		if bought.Has("selected_ask") {
			ask = bought.Get("selected_ask")
		}
		var at any
		for _, key := range []string{"selected_at", "decided_at", "filled_at"} {
			if at = bought.Get(key); pyjson.Truthy(at) {
				break
			}
		}
		if entry, is := entryOf(at, ask, trade.Get("confidence")); is {
			found = append(found, entry)
		}
	}
	for _, signal := range signals {
		if rule := signal.Get("rule"); rule != "insufficient_funds" && rule != "funds_refused" {
			continue
		}
		var chosen *pyjson.Object
		candidates := signal.List("candidates")
		for _, one := range candidates {
			if candidate, is := one.(*pyjson.Object); is && pyjson.Truthy(candidate.Get("chosen")) {
				chosen = candidate
				break
			}
		}
		if entry, is := entryOf(signal.Get("decided_at"), chosen.Get("ask"), signal.Get("confidence")); is {
			found = append(found, entry)
		}
	}
	sortByTime(found)
	return found
}

func sortByTime(entries []Entry) {
	slices.SortStableFunc(entries, func(a, b Entry) int { return cmp.Compare(a.At, b.At) })
}

func centsUp(value float64) float64 { return math.Ceil(float64(value*100)-1e-9) / 100 }

// FundsWhatIf is what the account's value buys under the live settings: the dearest ask it pays at full scale, and of
// the entries how many it buys now, how many without the safety turbos, and the value that buys all of them and most of
// them.
func FundsWhatIf(live *settings.Settings, value *float64, entries []Entry, source any) (*pyjson.Object, error) {
	made, err := live.Rules()
	if err != nil {
		return nil, err
	}
	zone, err := pytime.Zone(live.Timezone)
	if err != nil {
		return nil, err
	}
	// The first order of a day, where orders are sized to its loss: what may be lost is then a share of the account.
	size, limit := made.Size, made.DayLimit
	if !limit.On {
		limit = rules.DayLimit{}
	}
	mayLose := limit.Left(1, 1)
	units := func(of *rules.Size, value, ask, scale float64) int {
		if !limit.On {
			return of.Units(value, ask, scale)
		}
		return min(of.Units(value, ask, scale), limit.Most(limit.Left(value, value), ask))
	}
	share := max(0, size.FundsPercent.Float()-size.ReservePercent.Float()) / 100
	safety := size.SafetyUnits.Float()
	without := size
	without.SafetyUnits = pynum.Whole(0)
	finite := []float64{}
	affordable, affordableWithout := 0, 0
	var dearest *float64
	for _, entry := range entries {
		local := pytime.FromTimestamp(entry.At, zone)
		scale := size.Scale(local.Hour()*60+local.Minute(), entry.Confidence)
		if part := share * scale; part > 0 {
			need := entry.Ask * (1 + safety) / part
			if limit.On {
				need = max(need, entry.Ask*limit.Risk()/mayLose)
			}
			if !math.IsInf(need, 0) && !math.IsNaN(need) {
				finite = append(finite, need)
			}
		}
		if value != nil {
			if units(&size, *value, entry.Ask, scale) > 0 {
				affordable++
			}
			if units(&without, *value, entry.Ask, scale) > 0 {
				affordableWithout++
			}
		}
		if dearest == nil || entry.Ask > *dearest {
			ask := entry.Ask
			dearest = &ask
		}
	}
	slices.Sort(finite)
	var held, pays, bought, boughtWithout, all, most any
	if value != nil {
		held, bought, boughtWithout = *value, affordable, affordableWithout
		dearest := size.Funds(*value, 1.0) / (1 + safety)
		if risk := limit.Risk(); limit.On && risk > 0 {
			dearest = min(dearest, max(0, *value*mayLose/risk))
		}
		pays = pynum.Round(dearest, 2)
	}
	if len(finite) > 0 {
		all = centsUp(finite[len(finite)-1])
		at := max(0, int(math.Ceil(float64(len(finite)*mostEntries)/100))-1)
		most = centsUp(finite[at])
	}
	return pyjson.Obj(
		"value", held,
		"share_percent", pynum.Round(share*100, 2),
		"safety_units", live.Object().Get("safety_units"),
		"dearest_ask", pays,
		"entries", len(entries),
		"affordable", bought,
		"affordable_without_safety", boughtWithout,
		"needed_for_all", all,
		"needed_for_most", most,
		"most_percent", mostEntries,
		"dearest_entry_ask", pyjson.OrNull(dearest),
		"source", source,
	), nil
}

// fundsCheck says whether the account buys the entries its backtest (or its paper days) took.
func fundsCheck(whatIf *pyjson.Object) *pyjson.Object {
	const id, label = "funds", "What the account buys"
	leads := link(safetySetting, false)
	if whatIf == nil {
		return check(id, label, open, "Not read.", leads)
	}
	value, known := pyjson.Real(whatIf.Get("value"))
	if !known {
		return check(id, label, open, "The account's value is not known yet: no daily report recorded it.", leads)
	}
	figure := func(name string) float64 {
		found, _ := pyjson.Real(whatIf.Get(name))
		return found
	}
	head := "At " + euros(value) + ", an order at full scale buys a turbo of " + euros(figure("dearest_ask")) + " at most"
	total := int(figure("entries"))
	if total == 0 {
		return check(id, label, open, head+". No entry to set it against: link a backtest of the rule (Live, paper, "+
			"backtest), or wait for its days on paper.", leads)
	}
	source, _ := whatIf.Get("source").(*pyjson.Object)
	named := ""
	if found := source.Get("name"); pyjson.Truthy(found) {
		named = pytext.Str(found)
	} else if source.Get("kind") == "paper" {
		named = "its days on paper"
	} else {
		named = "its backtest"
	}
	affordable := int(figure("affordable"))
	if affordable >= total {
		return check(id, label, pass, head+": every one of the "+strconv.Itoa(total)+" entries of "+named+".", leads)
	}
	withoutSaid := ""
	if figure("safety_units") > 0 {
		withoutSaid = "; with no safety turbo, " + strconv.Itoa(int(figure("affordable_without_safety")))
	}
	others := "the others"
	if total-affordable == 1 {
		others = "the other"
	}
	needed, has := pyjson.Real(whatIf.Get("needed_for_all"))
	neededSaid := ""
	if has {
		mostSaid := ""
		if most, is := pyjson.Real(whatIf.Get("needed_for_most")); is && most < needed {
			mostSaid = ", " + pytext.Str(whatIf.Get("most_percent")) + " % of them from " + euros(most)
		}
		neededSaid = " An account of " + euros(needed) + " buys them all" + mostSaid + "."
	}
	return check(id, label, fail, head+": "+strconv.Itoa(affordable)+" of the "+strconv.Itoa(total)+" entries of "+
		named+", "+others+" refused for funds"+withoutSaid+"."+neededSaid, leads)
}

// ordered are the checks in the order the page lists them.
func ordered(checks map[string]*pyjson.Object) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, id := range order {
		if one := checks[id]; one != nil {
			found = append(found, one)
		}
	}
	return found
}
