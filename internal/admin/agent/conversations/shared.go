package conversations

// What the operator shares at a conversation's start, as the agent's tools read it.

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/transcript"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	luxalgoWriteUpChars  = 6_000
	sharedRows           = 200 // of each list of a day
	liveRulesShared      = 3   // whose real trades a day shares
	runDayRows           = 120 // of chart_view's table: a day run whole, the rest asked for by zooming
	incidentChangesHours = 2
	briefingChangesHours = 18
	briefingDebriefChars = 3000
)

// logOf is the file of each entry of the health (the queues and Saxo are told in the logs of who uses them).
var logOf = map[string]string{
	"trader": "wata-trader-async", "saxo": "wata-trader-async", "position_monitor": "wata-position-monitor",
	"web_server": "wata-api", "scheduler": "wata-scheduler", "telegram": "wata-telegram",
	"watchlist_manager": "wata-watchlist-manager", "capital_feed": "wata-capital-feed", "ta_engine": "wata-ta-engine",
	"admin": "wata-admin", "edge_watch": "wata-admin", "account_guard": "wata-trader-async", "backups": "wata-admin",
}

// What a day shares of its session: its types, why, and what was known at its open.
var (
	sessionShared = []string{"day", "weekday", "us", "us_name", "window", "windows", "type", "status", "why",
		"known_at_open", "lockbox"}
	sessionFigures = []string{"change_percent", "range_percent", "efficiency_walk", "close_location", "gap_percent"}
	sessionAgainst = []string{"relative_range", "median_range_percent", "sessions_before", "borrowed"}
	lookShared     = []string{"shape", "size", "direction"}
	// The views a typed session's usual results are read by: what it was, once over.
	usualBy = []string{"shape", "size"}
)

var (
	compactStyle = pyjson.Style{Compact: true, Unicode: true}
	spacedStyle  = pyjson.Style{Unicode: true}
)

func dumped(value any, style pyjson.Style) string { return string(pyjson.MustMarshal(value, style)) }

// reader calls the tools of a request's opening.
type reader struct {
	ctx     context.Context
	session loop.Session
	request int
}

func (r reader) offers(tool string) bool {
	offering, is := r.session.(interface{ Offers(string) bool })
	return is && offering.Offers(tool)
}

func (r reader) call(tool string, arguments *pyjson.Object) (*loop.Answer, error) {
	return r.session.Call(r.ctx, tool, arguments, r.request, func(string) {}, func() bool { return false })
}

// read is what a tool answered, or that it could not be read.
func (r reader) read(tool string, arguments *pyjson.Object) (string, error) {
	answer, err := r.call(tool, arguments)
	if err != nil {
		return "", err
	}
	if answer.IsError {
		return "(not read: " + answer.Text + ")", nil
	}
	return answer.Text, nil
}

type part struct{ name, text string }

func joined(parts []part) string {
	said := make([]string, len(parts))
	for i, one := range parts {
		said[i] = one.name + ":\n" + one.text
	}
	return strings.Join(said, "\n\n")
}

// opening is a request not yet sent.
func (a *Agent) opening(meta *pyjson.Object, request int, settings admin.Settings) (*loop.Opening, error) {
	id := meta.Text("id")
	activity, err := a.Store.Read(id, store.Activity)
	if err != nil {
		return nil, err
	}
	asked := newest(activity, "request", request)
	// A task under way: not the operator's question about one Claude concluded.
	inTask := meta.In("task").Get("state") == taskWorking
	var attached []*pyjson.Object
	for _, entry := range meta.Objects("attached") {
		if ofRequest(entry, request) {
			attached = append(attached, entry)
		}
	}
	if !meta.Has("attached") && request == 0 && meta.In("subject").Len() > 0 {
		// A conversation begun before things could be attached: its subject alone.
		attached = []*pyjson.Object{meta.In("subject")}
	}
	for i, entry := range attached {
		attached[i] = entry.Clone()
		attached[i].Delete("request")
	}
	opening := &loop.Opening{
		Prompt: asked.Text("prompt"), Told: asked.Text("told"), Attached: attached,
		Limits: prompts.Limits(settings.ToolCalls, settings.Backtests, settings.Dollars),
		Shared: func(ctx context.Context, session loop.Session, entry *pyjson.Object, request int) (string, []loop.Picture, error) {
			return a.shared(reader{ctx, session, request}, id, entry)
		},
	}
	if deadline := meta.In("task").Text("deadline"); inTask && (request == 0 || asked.Get("by") == "task") &&
		!strings.Contains(opening.Prompt, deadline) {
		// Its prompt names the deadline that it had before the pause held it.
		opening.Prompt += "\n\n" + prompts.TaskHeld(deadline)
	}
	if a.Brief != nil && request == 0 && inTask {
		// A research task's first request: what the research did so far.
		opening.Brief = func(ctx context.Context) (string, error) { return a.Brief(ctx, meta) }
	}
	if a.Memory != nil {
		opening.Memory = func() (string, any, error) { return a.memorySaid(id, request) }
	}
	return opening, nil
}

// memorySaid is what a request is told of the memory as it starts, and the change it saw last: the list at a
// conversation's first request (or at the first since it has a memory), then what the operator or other conversations
// changed.
func (a *Agent) memorySaid(id string, request int) (string, any, error) {
	meta, err := a.Store.Meta(id)
	if err != nil {
		return "", nil, err
	}
	seen := meta.Get("memory_seq")
	seq, err := a.Memory.Seq()
	if err != nil {
		return "", nil, err
	}
	if request == 0 || seen == nil {
		entries, err := a.Memory.Entries("")
		if err != nil {
			return "", nil, err
		}
		pause, err := a.Memory.Pause()
		if err != nil {
			return "", nil, err
		}
		paused, _ := pause.(*pyjson.Object)
		return prompts.MemoryIndex(entries, paused), seq, nil
	}
	number, _ := pyjson.Whole(seen)
	changes, err := a.Memory.ChangesSince(number, id)
	if err != nil {
		return "", nil, err
	}
	return prompts.MemoryChanges(changes), seq, nil
}

// shared is one subject of a conversation as the tools read it, with the pictures it comes with.
func (a *Agent) shared(r reader, conversation string, subject *pyjson.Object) (string, []loop.Picture, error) {
	kind, id := subject.Text("kind"), pytext.Str(subject.Get("id"))
	label := pytext.Str(subject.Get("label"))
	named := label
	if !pyjson.Truthy(subject.Get("label")) {
		named = id
	}
	named += " (" + id + ")"
	var text string
	var err error
	switch kind {
	case kindLuxAlgo:
		text, err = sharedLuxAlgo(r, subject)
	case kindBriefing:
		text, err = a.sharedBriefing(r, subject)
	case kindChange:
		text = prompts.Subject("a change, to review before it is saved:", label, dumped(subject.Get("change"), spacedStyle))
	case kindDraft:
		text, err = a.sharedDraft(r, conversation, subject)
	case kindCause:
		strategy, cause, _ := strings.Cut(id, "/")
		text, err = r.read("day_map", pyjson.Obj("part", "causes", "about", strategy, "cause", cause))
		text = prompts.Subject("a cause noted on a strategy's sessions,", named, text)
	case kindSizes:
		text, err = r.read("backtest_result", pyjson.Obj("run_id", id, "part", "sizes"))
		text = prompts.Subject("one backtest on bars of several sizes,", named, text)
	case kindTogether:
		text, err = r.read("portfolio", pyjson.Obj("part", "one", "portfolio_id", id))
		text = prompts.Subject("a portfolio, several configurations on one account,", named, text)
	case kindDoc:
		text, err = r.read("docs_read", pyjson.Obj("page", id))
		text = prompts.Subject("a page of WATA's documentation,", named, text)
	case kindRule:
		var listed *loop.Answer
		if listed, err = r.call("rule_list", &pyjson.Object{}); err == nil {
			text = prompts.Subject("the signal rule", named, ruleLine(listed.Text, subject.Get("id")))
		}
	case kindPosition, kindSignal, kindDay, kindIncident:
		var paper *string
		if kind == kindDay {
			said := a.paperDay(id)
			paper = &said
		}
		text, err = a.sharedTrading(r, subject, paper)
	case kindRun:
		return a.sharedRun(r, subject, named)
	default:
		arguments := pyjson.Obj("script_id", subject.Get("id"))
		if pyjson.Truthy(subject.Get("version")) {
			arguments.Set("version", subject.Get("version"))
		}
		var answer *loop.Answer
		if answer, err = r.call("pine_get", arguments); err == nil {
			text = prompts.Subject("the Pine script", named, answer.Text)
		}
	}
	return text, nil, err
}

// ruleLine is the rule's line as rule_list says it.
func ruleLine(listed string, id any) string {
	found, err := pyjson.UnmarshalString(listed)
	if whole, is := found.(*pyjson.Object); err == nil && is {
		for _, one := range whole.List("rules") {
			rule, is := one.(*pyjson.Object)
			if !is {
				break
			}
			if pyjson.Equal(rule.Get("id"), id) {
				return dumped(rule, spacedStyle)
			}
		}
	}
	return "(not read: " + pytext.Head(listed, 500) + "; read it with rule_list)"
}

func (a *Agent) sharedRun(r reader, subject *pyjson.Object, named string) (string, []loop.Picture, error) {
	id := subject.Get("id")
	settings, err := r.call("backtest_result", pyjson.Obj("run_id", id, "part", "settings"))
	if err != nil {
		return "", nil, err
	}
	summary, err := r.call("backtest_result", pyjson.Obj("run_id", id, "part", "summary"))
	if err != nil {
		return "", nil, err
	}
	said := summary.Text
	if summary.IsError {
		said = "(not shared: " + summary.Text + "; read it with backtest_result)"
	}
	shared := "Its settings:\n" + settings.Text + "\n\nIts summary:\n" + said
	if pyjson.Truthy(subject.Get("day")) {
		return a.sharedRunDay(r, subject, named, shared)
	}
	return prompts.Subject("the backtest run", named, shared), nil, nil
}

// sharedDraft is an unsaved draft of the operator's script: what changed from its version, and whether it compiles.
func (a *Agent) sharedDraft(r reader, conversation string, subject *pyjson.Object) (string, error) {
	draft, _, err := a.Store.ReadFile(conversation, store.Draft)
	if err != nil {
		return "", err
	}
	script, version := subject.Text("script_id"), subject.Get("base_version")
	number, _ := pyjson.Whole(version)
	base, err := a.Scripts.Source(script, int(number))
	if err != nil {
		return "", err
	}
	diff := strings.Join(pytext.Diff(pytext.SplitLines(base), pytext.SplitLines(draft), "version "+pytext.Str(version),
		"the draft", 3), "\n")
	if utf8.RuneCountInString(diff) > maxDiffChars {
		diff = pytext.Head(diff, maxDiffChars) + "\n… (cut: read the whole draft below)"
	}
	checked := "(the draft is empty)"
	if draft != "" {
		answer, err := r.call("pine_check", pyjson.Obj("source", draft))
		if err != nil {
			return "", err
		}
		checked = answer.Text
	}
	if diff == "" {
		diff = "(nothing: the draft is that version)"
	}
	return prompts.Subject("an unsaved draft of the script,", pytext.Str(subject.Get("label")), strings.Join([]string{
		"What changed from version " + pytext.Str(version) + " of script " + script + ":\n" + diff,
		"Its check:\n" + checked,
		"The whole draft:\n" + draft,
	}, "\n\n")), nil
}

// sharedBriefing is the day ahead, before its trading starts.
func (a *Agent) sharedBriefing(r reader, subject *pyjson.Object) (string, error) {
	var parts []part
	for _, one := range []struct {
		name, tool string
		arguments  *pyjson.Object
	}{
		{"Trading now", "ops_trading_now", &pyjson.Object{}},
		{"The admin's health", "ops_health", &pyjson.Object{}},
		{"The signal rules", "rule_list", &pyjson.Object{}},
		{"What changed in the last " + pytext.Str(briefingChangesHours) + " hours", "ops_changes",
			pyjson.Obj("hours", briefingChangesHours)},
	} {
		if !r.offers(one.tool) {
			continue
		}
		text, err := r.read(one.tool, one.arguments)
		if err != nil {
			return "", err
		}
		parts = append(parts, part{one.name, text})
	}
	before, err := a.debriefBefore(subject.Text("id"))
	if err != nil {
		return "", err
	}
	parts = append(parts, part{"The day before, as its debrief told it", before})
	return prompts.Subject("the day ahead", subject.Text("id"), joined(parts)), nil
}

// debriefBefore is the answer of the newest daily debrief of a day before this one, or why there is none.
func (a *Agent) debriefBefore(day string) (string, error) {
	metas, err := a.Store.Metas()
	if err != nil {
		return "", err
	}
	var newest *pyjson.Object
	of := ""
	for _, meta := range metas {
		// Only the debriefs: every other conversation has no day, which would read as before any.
		told, is := meta.In("debrief").Get("day").(string)
		if is && told < day && !isUnderWay(meta.Get("status")) && (newest == nil || told > of) {
			newest, of = meta, told
		}
	}
	if newest == nil {
		return "No debrief of a day before it.", nil
	}
	activity, err := a.Store.Read(newest.Text("id"), store.Activity)
	if err != nil {
		return "", err
	}
	said := "It was not written."
	for _, request := range transcript.Project(newest, activity, &pyjson.Object{}, nil).Objects("requests") {
		if answer := request.In("answer"); answer.Len() > 0 {
			if text := answer.Text("text"); text != "" {
				said = text
			}
			break
		}
	}
	return "The debrief of " + of + ":\n" + pytext.Head(said, briefingDebriefChars), nil
}

func signed(value float64) string {
	if math.Signbit(value) {
		return pynum.Fixed(value, 2)
	}
	return "+" + pynum.Fixed(value, 2)
}

// paperDay is the signals received that day traded on paper under the live settings.
func (a *Agent) paperDay(day string) string {
	if a.Backtests == nil {
		return "Not known: backtests are switched off."
	}
	live := a.Backtests.Paper(false).In("live")
	var found *pyjson.Object
	for _, entry := range live.Objects("days") {
		if entry.Get("day") == day {
			found = entry
			break
		}
	}
	if found == nil {
		return "Not traded on paper: a day is, once it is over and the market closed."
	}
	if found.Get("state") == "no_entry" {
		return "No entry signal that day: nothing was traded on paper."
	}
	said := "Run " + pytext.Str(found.Get("run_id")) + " (" + pytext.Str(found.Get("state")) + ")"
	if percent, is := pyjson.Number(found.Get("day_percent")); is {
		trades := found.Get("trades")
		if !pyjson.Truthy(trades) {
			trades = 0
		}
		said += ": " + signed(percent) + " % on " + pytext.Str(trades) + " trades"
	}
	if reference := live.In("reference"); pyjson.Truthy(reference.Get("run_id")) {
		name := reference.Get("name")
		if !pyjson.Truthy(name) {
			name = "unnamed"
		}
		said += "; the live reference is run " + pytext.Str(reference.Get("run_id")) + " (" + pytext.Str(name) + "): " +
			"edge_watch says whether the live trades are what it led to expect"
	}
	return said + ". Its trades: backtest_trades of that run."
}

// liveRules are the rules live now, as rule_list says them: whose real trades a day shares.
func liveRules(r reader) ([][2]string, error) {
	if !r.offers("rule_live_check") {
		return nil, nil
	}
	answer, err := r.call("rule_list", &pyjson.Object{})
	if err != nil || answer.IsError {
		return nil, err
	}
	found, _ := pyjson.UnmarshalString(answer.Text)
	whole, _ := found.(*pyjson.Object)
	var live [][2]string
	for _, rule := range whole.Objects("rules") {
		if rule.Get("mode") == "live" && pyjson.Truthy(rule.Get("id")) {
			name := rule.Get("name")
			if !pyjson.Truthy(name) {
				name = rule.Get("id")
			}
			live = append(live, [2]string{pytext.Str(rule.Get("id")), pytext.Str(name)})
		}
	}
	return live, nil
}

func only(from *pyjson.Object, keys []string) *pyjson.Object {
	kept := &pyjson.Object{}
	for _, key := range keys {
		if from.Has(key) {
			kept.Set(key, from.Get(key))
		}
	}
	return kept
}

// usual is each row's cell of one kind of session, with the row's every session beside it: a cell is never read alone.
func usual(table *pyjson.Object, column string) []any {
	var rows []any
	for _, row := range table.Objects("rows") {
		if cell := row.In("cells").Get(column); cell != nil {
			rows = append(rows, pyjson.Obj("id", row.Get("id"), "name", row.Get("name"), "on_such_sessions", cell,
				"on_all_its_sessions", row.Get("all")))
		}
	}
	return rows
}

// sessionSaid is the session a day was, as the Market days page reads it; nil for an agent without the tool.
func sessionSaid(r reader, day string, results bool) (*string, error) {
	if !r.offers("market_days") {
		return nil, nil
	}
	read, err := r.call("market_days", pyjson.Obj("part", "session", "day", day))
	if err != nil {
		return nil, err
	}
	if read.IsError {
		said := "(not read: " + read.Text + ")"
		return &said, nil
	}
	parsed, err := pyjson.UnmarshalString(read.Text)
	found, is := parsed.(*pyjson.Object)
	if err != nil || !is {
		return &read.Text, nil //nolint:nilerr // shared as it is told
	}
	said := only(found, sessionShared)
	said.Set("figures", only(found.In("figures"), sessionFigures))
	against := &pyjson.Object{}
	for key, value := range found.In("against_the_sessions_before").All() {
		if slices.Contains(sessionAgainst, key) {
			against.Set(key, value)
		}
	}
	said.Set("against_the_sessions_before", against)
	early := []any{}
	for _, one := range found.Objects("after_its_first_minutes") {
		if look := one.In("look"); look.Len() > 0 {
			shown := &pyjson.Object{}
			for _, key := range lookShared {
				shown.Set(key, look.Get(key))
			}
			early = append(early, pyjson.Obj("minutes", one.Get("minutes"), "look", shown))
		}
	}
	said.Set("after_its_first_minutes", early)
	if results {
		for _, key := range []string{"results", "untested"} {
			value := found.Get(key)
			if !pyjson.Truthy(value) {
				value = []any{}
			}
			said.Set(key, value)
		}
	}
	kind := found.In("type")
	kept := &pyjson.Object{}
	for key, value := range said.All() {
		if !empty(value) {
			kept.Set(key, value)
		}
	}
	text := dumped(kept, compactStyle)
	if !results || !pyjson.Truthy(kind.Get("shape")) {
		return &text, nil
	}
	views := &pyjson.Object{}
	for _, by := range usualBy {
		table, err := r.call("market_days", pyjson.Obj("part", "table", "by", by))
		if err != nil {
			return nil, err
		}
		if table.IsError || !kind.Has(by) {
			continue
		}
		parsed, err := pyjson.UnmarshalString(table.Text)
		whole, is := parsed.(*pyjson.Object)
		if err != nil || !is {
			continue
		}
		if rows := usual(whole, pytext.Str(kind.Get(by))); len(rows) > 0 {
			views.Set(by+"_"+pytext.Str(kind.Get(by)), rows)
		}
	}
	if views.Len() > 0 {
		text += "\n\nWhat each row made on the sessions of that shape and of that size (mean of the sessions' results, " +
			"n how many sessions, too_few when they are too few to call usual; this session is among them once " +
			"its result is in):\n" + dumped(views, compactStyle)
	}
	return &text, nil
}

// empty says a value is None, [] or {}.
func empty(value any) bool {
	switch kept := value.(type) {
	case nil:
		return true
	case []any:
		return len(kept) == 0
	case *pyjson.Object:
		return kept.Len() == 0
	}
	return false
}

// sharedTrading is a position, a signal, a day or an incident; a day with how it traded on paper, which no tool gives.
func (a *Agent) sharedTrading(r reader, subject *pyjson.Object, paper *string) (string, error) {
	kind, id := subject.Text("kind"), subject.Get("id")
	said := pytext.Str(id)
	label := said
	if pyjson.Truthy(subject.Get("label")) {
		label = pytext.Str(subject.Get("label"))
	}
	switch kind {
	case kindPosition:
		text, err := r.read("data_position", pyjson.Obj("position_id", id))
		return prompts.Subject("the position", label+" ("+said+")", text), err
	case kindDay:
		return a.sharedDay(r, said, paper)
	case kindSignal:
		listed, err := r.call("data_signals", pyjson.Obj("start_day", subject.Get("day"), "kind", "received", "limit", 500))
		if err != nil {
			return "", err
		}
		var row *pyjson.Object
		parsed, _ := pyjson.UnmarshalString(listed.Text)
		whole, _ := parsed.(*pyjson.Object)
		for _, one := range whole.List("items") {
			item, is := one.(*pyjson.Object)
			if !is {
				break
			}
			if pyjson.Equal(item.Get("signal_uuid"), id) {
				row = item
				break
			}
		}
		var written any
		if row != nil {
			written = row
		}
		shared := "Its row of the journal:\n" + dumped(written, spacedStyle)
		if pyjson.Truthy(row.Get("position_id")) {
			position, err := r.read("data_position", pyjson.Obj("position_id", pytext.Str(row.Get("position_id"))))
			if err != nil {
				return "", err
			}
			shared += "\n\nThe position it opened:\n" + position
		}
		return prompts.Subject("the signal", label+" ("+said+")", shared), nil
	}
	health, err := r.read("ops_health", &pyjson.Object{})
	if err != nil {
		return "", err
	}
	shared := "The admin's health now:\n" + health
	at := pytext.Str(subject.Get("at"))
	if service := logOf[said]; service != "" && r.offers("ops_logs") {
		lines, err := r.read("ops_logs", pyjson.Obj("service", service, "around", subject.Get("at"), "minutes", 15))
		if err != nil {
			return "", err
		}
		shared += "\n\nThe lines of " + service + " around " + at + " (UTC):\n" + lines
	}
	if r.offers("ops_changes") {
		changes, err := r.read("ops_changes", pyjson.Obj("until", subject.Get("at"), "hours", incidentChangesHours))
		if err != nil {
			return "", err
		}
		shared += "\n\nWhat changed in the " + pytext.Str(incidentChangesHours) + " hours before it:\n" + changes
	}
	return prompts.Subject("the incident", label, shared), nil
}

func (a *Agent) sharedDay(r reader, day string, paper *string) (string, error) {
	var parts []part
	for _, one := range []struct {
		name, tool string
		arguments  *pyjson.Object
	}{
		{"Its trades", "data_trades", pyjson.Obj("start_day", day, "limit", sharedRows)},
		{"The signals it received", "data_signals", pyjson.Obj("start_day", day, "kind", "received", "limit", sharedRows)},
		{"What Saxo refused", "data_orders", pyjson.Obj("start_day", day)},
	} {
		text, err := r.read(one.tool, one.arguments)
		if err != nil {
			return "", err
		}
		parts = append(parts, part{one.name, text})
	}
	if paper != nil {
		parts = append(parts, part{"The signals it received, traded on paper under the live settings", *paper})
	}
	live, err := liveRules(r)
	if err != nil {
		return "", err
	}
	for _, rule := range live[:min(len(live), liveRulesShared)] {
		text, err := r.read("rule_live_check", pyjson.Obj("rule_id", rule[0], "part", "day", "day", day))
		if err != nil {
			return "", err
		}
		parts = append(parts, part{"The live rule " + pytext.Repr(rule[1]) + " (" + rule[0] +
			"): its real trades beside its paper day and its backtest", text})
	}
	kindOfDay, err := sessionSaid(r, day, true)
	if err != nil {
		return "", err
	}
	if kindOfDay != nil {
		parts = append(parts, part{"The session it was (market_days: its type is known once it is over, and explains; " +
			"only what was known at its open could have been acted on)", *kindOfDay})
	}
	return prompts.Subject("the trading day", day, joined(parts)), nil
}

// sharedLuxAlgo is an indicator of LuxAlgo's Library: its write-up and concepts, whether its source comes whole and
// under which licence (the source itself is taken with luxalgo_save_script), and what WATA already knows of it.
func sharedLuxAlgo(r reader, subject *pyjson.Object) (string, error) {
	slug := subject.Text("id")
	read := func(tool string, arguments *pyjson.Object) (any, error) {
		answer, err := r.call(tool, arguments)
		if err != nil {
			return nil, err
		}
		if answer.IsError {
			return "(not read: " + pytext.Head(answer.Text, 500) + ")", nil
		}
		if value, err := pyjson.UnmarshalString(answer.Text); err == nil {
			return value, nil
		}
		return answer.Text, nil
	}
	library := func(tool string) (any, error) {
		return read("luxalgo_call", pyjson.Obj("tool", tool, "arguments", pyjson.Obj("slug", slug)))
	}
	found, err := library("library_get_indicator")
	if err != nil {
		return "", err
	}
	if indicator, is := found.(*pyjson.Object); is {
		writeUp := ""
		if body := indicator.Get("body_markdown"); pyjson.Truthy(body) {
			writeUp = pytext.Str(body)
		}
		if utf8.RuneCountInString(writeUp) > luxalgoWriteUpChars {
			writeUp = pytext.Head(writeUp, luxalgoWriteUpChars) + "… (cut: read it whole with luxalgo_call)"
		}
		found = picked(indicator, "slug", "name", "author", "family", "date_displayed", "url", "concepts").
			Set("write_up", writeUp)
	}
	source, err := library("library_get_source_code")
	if err != nil {
		return "", err
	}
	if given, is := source.(*pyjson.Object); is {
		text := ""
		if said := given.Get("source"); pyjson.Truthy(said) {
			text = pytext.Str(said)
		}
		lines := len(pytext.SplitLines(text))
		total := given.Get("total_lines")
		if !pyjson.Truthy(total) {
			total = lines
		}
		licence, owner := indicators.LicenceOf(text)
		source = pyjson.Obj("available", given.Get("available"), "complete", given.Get("complete"), "lines", lines,
			"total_lines", total, "licence", licence, "owner", pyjson.OrNull(owner), "chart_url", given.Get("chart_url"))
	}
	parts := []part{}
	said := func(name string, value any) {
		text, is := value.(string)
		if !is {
			text = dumped(value, spacedStyle)
		}
		parts = append(parts, part{name, text})
	}
	said("The indicator", found)
	said("Its source (take it whole with luxalgo_save_script)", source)
	if r.offers("luxalgo_known") {
		known, err := read("luxalgo_known", pyjson.Obj("slugs", []any{slug}))
		if err != nil {
			return "", err
		}
		said("What WATA already knows of it", known)
	}
	label := slug
	if pyjson.Truthy(subject.Get("label")) {
		label = pytext.Str(subject.Get("label"))
	}
	return prompts.Subject("the indicator of LuxAlgo's Library", label+" ("+slug+")", joined(parts)), nil
}

// losingSaid is a run's losing trades of a day, from chart_view's answer, each with the hours to zoom on (a quarter of
// an hour either side, in the trading timezone); empty when there is none.
func losingSaid(viewed string) string {
	parsed, err := pyjson.UnmarshalString(viewed)
	answer, is := parsed.(*pyjson.Object)
	if err != nil || !is {
		return ""
	}
	name := answer.In("view").Text("timezone")
	if name == "" {
		name = "Europe/Paris"
	}
	zone, err := pytime.Zone(name)
	if err != nil {
		return ""
	}
	// The minutes are added on the zone's clock, whatever it does meanwhile: 02:50 and a quarter of an hour is 03:05.
	local := func(moment any, shift int) string {
		at, _, err := pytime.Parse(pytext.Str(moment))
		if err != nil {
			return ""
		}
		hour, minute, _ := at.In(zone).Clock()
		return time.Date(2000, 1, 2, hour, minute+shift, 0, 0, time.UTC).Format("15:04")
	}
	or := func(said, otherwise string) string {
		if said == "" {
			return otherwise
		}
		return said
	}
	var lines []string
	for _, trade := range answer.Objects("trades") {
		result, is := pyjson.Real(trade.Get("result_percent"))
		if !is || result >= 0 {
			continue
		}
		opened, closed := local(trade.Get("in"), 0), local(trade.Get("out"), 0)
		out := trade.Get("out")
		if !pyjson.Truthy(out) {
			out = trade.Get("in")
		}
		start, end := local(trade.Get("in"), -15), local(out, 15)
		reason := ""
		if said := trade.Get("exit_reason"); pyjson.Truthy(said) {
			reason = ", " + pytext.Str(said)
		}
		lines = append(lines, "- #"+pytext.Str(trade.Get("id"))+" "+pytext.Str(trade.Get("direction"))+" "+
			or(opened, "None")+"-"+or(closed, "?")+", "+pynum.Fixed(result, 2)+" %"+reason+": zoom with start "+
			or(start, "None")+", end "+or(end, "None"))
	}
	if len(lines) == 0 {
		return ""
	}
	return "Its losing trades, each to explain before changing anything (chart_view with the run_id, the day and the " +
		"hours given):\n" + strings.Join(lines, "\n")
}

// sharedRunDay is a day of a run: the run's settings and summary, the day among its days, and the day as the run ran
// it (chart_view), with its picture.
func (a *Agent) sharedRunDay(r reader, subject *pyjson.Object, named, run string) (string, []loop.Picture, error) {
	id, day := subject.Get("id"), pytext.Str(subject.Get("day"))
	line, err := r.call("backtest_days", pyjson.Obj("run_id", id, "day", subject.Get("day")))
	if err != nil {
		return "", nil, err
	}
	parts := []string{run, "The day among its days:\n" + line.Text}
	var pictures []loop.Picture
	if r.offers("chart_view") {
		viewed, err := r.call("chart_view", pyjson.Obj("run_id", id, "day", subject.Get("day"), "rows", runDayRows))
		if err != nil {
			return "", nil, err
		}
		said := viewed.Text
		if viewed.IsError {
			said = "(not read: " + viewed.Text + "; read it with chart_view)"
		}
		parts = append(parts, "The day as the run ran it (chart_view, its trading hours; zoom with start and end, run "+
			"other inputs or scripts on it):\n"+said)
		if !viewed.IsError {
			if losing := losingSaid(viewed.Text); losing != "" {
				parts = append(parts, losing)
			}
		}
		if viewed.Picture != nil {
			pictures = append(pictures, loop.Picture{PNG: viewed.Picture, Title: viewed.PictureTitle, Tool: "chart_view"})
		}
	}
	kindOfDay, err := sessionSaid(r, day, false)
	if err != nil {
		return "", nil, err
	}
	if kindOfDay != nil {
		parts = append(parts, "The session that day was (market_days: its type through each window and why, what was "+
			"known at its open; part session gives the sessions most like it):\n"+*kindOfDay)
	}
	parts = append(parts, "A verdict on this day goes on the run (run:"+pytext.Str(id)+"): the day is not one of "+
		"WATA's own trading days.")
	return prompts.Subject("a day of the backtest run", named, strings.Join(parts, "\n\n")), pictures, nil
}
