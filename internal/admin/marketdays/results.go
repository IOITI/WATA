package marketdays

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/dayrisk"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/trades"
)

const (
	mostPicked    = 6
	defaultPicked = 3
	realKind      = "real"
	paperKind     = "paper"
)

// What of a candidate is for the day map alone, and left out of the list of configurations.
var mappedKeys = []string{"modelled", "chart", "experiment", "decomposes", "runs", "script"}

var baseKeys = []string{"stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of"}

func weekdays(first, last pytime.Date, both bool) []pytime.Date {
	var days []pytime.Date
	for day := first; both && !last.Before(day); day = day.Add(1) {
		if !day.Weekend() {
			days = append(days, day)
		}
	}
	return days
}

// runsByDay are the runs a configuration's results are read from on the day map, the newest first: each only for the
// days no run before it covers.
func runsByDay(latest *pyjson.Object, lines []*pyjson.Object) []*pyjson.Object {
	experimentsOf := map[any]any{}
	for _, line := range lines {
		experimentsOf[line.Get("id")] = line.Get("experiment")
	}
	asked := []*pyjson.Object{latest}
	for _, line := range lines {
		derived := line.Get("derived")
		if line.Get("id") != latest.Get("id") && line.Get("kind") == "run" && line.Get("state") == "done" &&
			(derived == nil || derived == "forward") {
			asked = append(asked, line)
		}
	}
	covered := map[pytime.Date]bool{}
	var found []*pyjson.Object
	for i, line := range asked {
		first, one := dayOf(line.Get("from"))
		last, other := dayOf(line.Get("to"))
		days := weekdays(first, last, one && other)
		if i > 0 && !slices.ContainsFunc(days, func(d pytime.Date) bool { return !covered[d] }) {
			continue
		}
		experiment := line.Get("experiment")
		if !pyjson.Truthy(experiment) {
			if of, is := line.Get("of").(string); is {
				experiment = experimentsOf[of]
			}
		}
		found = append(found, pyjson.Obj("run", line.Get("id"), "from", line.Get("from"), "to", line.Get("to"),
			"stale", pyjson.Truthy(line.Get("stale")), "experiment", experiment))
		for _, day := range days {
			covered[day] = true
		}
	}
	return found
}

// candidates are the configurations whose runs stand for a strategy, as listed lately.
func (s *Service) candidates(ctx context.Context) ([]*pyjson.Object, error) {
	if s.Configurations == nil || s.Runs == nil {
		return []*pyjson.Object{}, nil
	}
	now := s.now()
	s.mu.Lock()
	listing := s.listing
	s.mu.Unlock()
	if listing != nil && now-listing.at <= listingSeconds {
		return listing.value, nil
	}
	answer, err := s.Configurations(ctx)
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, item := range listed(answer, "items") {
		latest := item.In("latest")
		if item.Get("kind") != "run" || latest.Get("kind") != "run" || pyjson.Truthy(latest.Get("paper")) ||
			slices.ContainsFunc(baseKeys, func(k string) bool { return pyjson.Truthy(latest.Get(k)) }) {
			continue
		}
		name := item.Get("name")
		if !pyjson.Truthy(name) {
			name = item.Get("id")
		}
		var chart any
		if asset := latest.In("chart").In("asset"); pyjson.Truthy(asset.Get("provider")) && pyjson.Truthy(asset.Get("key")) {
			chart = pytext.Str(asset.Get("provider")) + "/" + pytext.Str(asset.Get("key"))
		}
		distinct := item.Get("distinct")
		if !pyjson.Truthy(distinct) {
			distinct = []any{}
		}
		candidate := pyjson.Obj("id", item.Get("id"), "name", name, "run", latest.Get("id"), "from", latest.Get("from"),
			"to", latest.Get("to"), "stale", pyjson.Truthy(latest.Get("stale")),
			"modelled", latest.Get("turbos") == "modelled", "chart", chart, "experiment", latest.Get("experiment"),
			"decomposes", latest.Get("decomposes"), "nightly", pyjson.Truthy(item.In("nightly").Get("on")),
			"indice", item.Get("indice"), "total_percent", latest.In("headline").Get("total_percent"),
			"distinct", distinct, "runs", runsByDay(latest, listed(item, "runs")),
			"script", latest.In("source").Get("script"))
		var avoids any
		if made, err := s.Runs.SettingsOf(pytext.Str(candidate.Get("run"))); err == nil {
			avoids = pyjson.Truthy(made.Get("news_window"))
		}
		found = append(found, candidate.Set("avoids_releases", avoids))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listing = &timed[[]*pyjson.Object]{now, found}
	return found, nil
}

// strategies are the candidates but for the runs made to take another apart.
func (s *Service) strategies(ctx context.Context) ([]*pyjson.Object, error) {
	candidates, err := s.candidates(ctx)
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, c := range candidates {
		if !pyjson.Truthy(c.Get("decomposes")) {
			found = append(found, c)
		}
	}
	return found, nil
}

func picked(candidates []*pyjson.Object, asked []string) []*pyjson.Object {
	found := []*pyjson.Object{}
	if len(asked) > 0 {
		seen := map[string]bool{}
		for _, name := range asked {
			i := slices.IndexFunc(candidates, func(c *pyjson.Object) bool { return c.Get("id") == name })
			if i >= 0 && !seen[name] {
				found, seen[name] = append(found, candidates[i]), true
			}
		}
	} else {
		for _, c := range candidates {
			if pyjson.Truthy(c.Get("nightly")) {
				found = append(found, c)
			}
		}
		if len(found) == 0 {
			found = append(found, candidates[:min(defaultPicked, len(candidates))]...)
		}
	}
	return found[:min(mostPicked, len(found))]
}

// spans are the sessions of a period with the windows each has, and the day a run trades them.
func (s *Service) spans(first, last pytime.Date, windows []daykind.Window, tradingZone string) ([]dayresults.Session, error) {
	zone, err := pytime.Zone(tradingZone)
	if err != nil {
		return nil, fmt.Errorf("No time zone found with key %s", tradingZone)
	}
	var found []dayresults.Session
	for day := first; !last.Before(day); day = day.Add(1) {
		if !daykind.IsSession(day) {
			continue
		}
		_, early, _ := s.usDay(day)
		session := dayresults.Session{Day: day.String()}
		opening := 0.0
		for _, window := range windows {
			start, end, is, err := window.Bounds(day, early)
			if err != nil {
				return nil, err
			}
			if is {
				if len(session.Windows) == 0 || start < opening {
					opening = start
				}
				session.Windows = append(session.Windows, dayresults.Span{Name: window.Name, Start: start, End: end})
			}
		}
		if len(session.Windows) > 0 {
			session.RunDay = pytime.DateOf(pytime.FromTimestamp(opening, zone)).String()
			found = append(found, session)
		}
	}
	return found, nil
}

func sizeOf(results *pyjson.Object) int { return max(1, results.In("sessions").Len()) }

// keepResults keeps what a run made, however many sessions all of them hold at most.
func (s *Service) keepResults(key string, found *pyjson.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results.within(keptSessions, key, found, sizeOf)
}

// gone says whether a run is not to be read: removed, or not to be read now.
func gone(err error) bool {
	return refuse.Is(err, refuse.NotFound) || refuse.Is(err, refuse.NotPossible)
}

type trading struct {
	windows []daykind.Window
	digest  string
	zone    string
}

func (s *Service) runResults(candidate *pyjson.Object, t trading) (*pyjson.Object, error) {
	run := pytext.Str(candidate.Get("run"))
	key := fmt.Sprint(run, " ", t.digest, t.zone)
	if found, there := read(s, &s.results, key); there {
		return found, nil
	}
	found, err := s.readRun(run, candidate, t)
	if gone(err) {
		found, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.keepResults(key, found)
	return found, nil
}

func (s *Service) readRun(run string, candidate *pyjson.Object, t trading) (*pyjson.Object, error) {
	first, one := dayOf(candidate.Get("from"))
	last, other := dayOf(candidate.Get("to"))
	if !one || !other {
		return nil, nil
	}
	days, err := s.Runs.Days(run)
	if err != nil {
		return nil, err
	}
	trades, err := s.Runs.Trades(run)
	if err != nil {
		return nil, err
	}
	made, err := s.Runs.SettingsOf(run)
	if err != nil {
		return nil, err
	}
	spans, err := s.spans(first.Add(-1), last.Add(1), t.windows, t.zone)
	if err != nil {
		return nil, err
	}
	return dayresults.Results(days, trades, spans, daykind.EarlyMinutes, dayrisk.Cap(made)), nil
}

func (s *Service) joinedResults(candidate *pyjson.Object, t trading) (*pyjson.Object, error) {
	sessions := &pyjson.Object{}
	for _, run := range listed(candidate, "runs") {
		results, err := s.runResults(run, t)
		if err != nil {
			return nil, err
		}
		for day, value := range results.In("sessions").All() {
			session := value.(*pyjson.Object)
			held, there := sessions.Get(day).(*pyjson.Object)
			if !there || held.Get("status") != dayresults.Tested && session.Get("status") == dayresults.Tested {
				sessions.Set(day, session.Clone().Set("of", pyjson.Obj("run", run.Get("run"), "stale", run.Get("stale"),
					"experiment", run.Get("experiment"))))
			}
		}
	}
	if sessions.Len() == 0 {
		return nil, nil
	}
	return pyjson.Obj("sessions", sessions), nil
}

// seconds is a moment as the database or a file gives it, false when there is none.
func seconds(moment any) (float64, bool) {
	if at, is := moment.(time.Time); is {
		return pytime.Timestamp(at), true
	}
	if !pyjson.Truthy(moment) {
		return 0, false
	}
	return dayresults.MomentOf(moment)
}

// ruleRows are each live rule's rows: its real trades, and its days on paper.
func (s *Service) ruleRows() []*pyjson.Object {
	found := []*pyjson.Object{}
	if s.Rules == nil || s.Runs == nil {
		return found
	}
	rules, err := s.Rules()
	if err != nil {
		s.Log.Warn(fmt.Sprintf("Market days: the signal rules could not be read, their rows left out: %s", err))
		return found
	}
	paper := s.paperDays()
	for _, rule := range rules {
		since, is := seconds(rule.Get("mode_changed_at"))
		if rule.Get("mode") != "live" || !is {
			continue
		}
		id := pytext.Str(rule.Get("id"))
		name := rule.Get("name")
		if !pyjson.Truthy(name) {
			name = id
		}
		for _, kind := range []string{realKind, paperKind} {
			if kind == realKind && s.Positions == nil {
				continue
			}
			stale := kind == paperKind && slices.ContainsFunc(listed(paper, id), func(day *pyjson.Object) bool {
				return pyjson.Truthy(day.Get("stale"))
			})
			said := "real trades"
			if kind == paperKind {
				said = "on paper"
			}
			found = append(found, pyjson.Obj("id", kind+"-"+id, "kind", kind, "rule", rule.Get("id"),
				"name", pytext.Str(name)+", "+said, "run", nil, "from", daykind.UTCISO(since), "to", nil, "since", since,
				"stale", stale, "nightly", false, "indice", rule.Get("indice"), "total_percent", nil, "distinct", []any{}))
		}
	}
	return found
}

// paperDays are each rule's days on paper, as listed lately.
func (s *Service) paperDays() *pyjson.Object {
	now := s.now()
	s.mu.Lock()
	paper := s.paper
	s.mu.Unlock()
	if paper != nil && now-paper.at <= listingSeconds {
		return paper.value
	}
	found := &pyjson.Object{}
	for rule, entry := range s.Runs.Paper(false).In("rules").All() {
		of, _ := entry.(*pyjson.Object)
		days := of.List("days")
		if days == nil {
			if typed, is := of.Get("days").([]*pyjson.Object); is {
				found.Set(rule, typed)
				continue
			}
			days = []any{}
		}
		found.Set(rule, days)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paper = &timed[*pyjson.Object]{now, found}
	return found
}

// livedOf are the sessions of a rule's row since it went live.
func (s *Service) livedOf(row *pyjson.Object, t trading, now float64) ([]dayresults.Session, error) {
	since, _ := pyjson.Number(row.Get("since"))
	return s.lived(since, t, now)
}

// lived are the sessions whose windows a rule was live for, whole: from one moment to another.
func (s *Service) lived(since float64, t trading, now float64) ([]dayresults.Session, error) {
	zone := t.windows[0].Timezone
	first, err := daykind.SessionOf(since, zone)
	if err != nil {
		return nil, err
	}
	last, err := daykind.SessionOf(now, zone)
	if err != nil {
		return nil, err
	}
	spans, err := s.spans(first.Add(-1), last, t.windows, t.zone)
	if err != nil {
		return nil, err
	}
	var lived []dayresults.Session
	for _, session := range spans {
		session.Windows = slices.DeleteFunc(session.Windows, func(w dayresults.Span) bool {
			return !(w.Start >= since && w.End <= now)
		})
		if len(session.Windows) > 0 {
			lived = append(lived, session)
		}
	}
	return lived, nil
}

func (s *Service) realResults(ctx context.Context, row *pyjson.Object, t trading) (*pyjson.Object, error) {
	now := s.now()
	key := fmt.Sprint(row.Get("id"), row.Get("since"), t.digest, t.zone)
	if known, there := read(s, &s.real, key); there && now-known.at <= realSeconds {
		return known.value, nil
	}
	lived, err := s.livedOf(row, t, now)
	if err != nil {
		return nil, err
	}
	found := pyjson.Obj("sessions", &pyjson.Object{}, "outside", 0)
	if len(lived) > 0 {
		first, last := lived[0].Windows[0].Start, lived[0].Windows[0].End
		for _, session := range lived {
			for _, w := range session.Windows {
				first, last = min(first, w.Start, w.End), max(last, w.Start, w.End)
			}
		}
		positions, err := s.Positions(ctx, []string{pytext.Str(row.Get("rule"))},
			pytime.FromTimestamp(first, time.UTC), pytime.FromTimestamp(last, time.UTC))
		switch {
		case postgres.Failed(err):
			found = nil
		case err != nil:
			return nil, err
		default:
			found = realSessions(positions, lived, nil)
		}
	}
	keep(s, &s.real, key, timed[*pyjson.Object]{now, found})
	return found, nil
}

// realTrades are a rule's positions as a run writes its trades, and when those that are not over were bought.
func realTrades(positions []*pyjson.Object) (closed []*pyjson.Object, waiting []float64) {
	for _, position := range positions {
		opened, is := seconds(position.Get("execution_time_open"))
		result := position.Get("position_total_performance_percent")
		if !is {
			continue
		}
		if position.Get("position_status") != "Closed" || result == nil {
			waiting = append(waiting, opened)
			continue
		}
		var closedAt any
		if closed, is := seconds(position.Get("execution_time_close")); is {
			closedAt = daykind.UTCISO(closed)
		}
		reason, _ := position.Get("position_close_reason").(string)
		closed = append(closed, pyjson.Obj("id", position.Get("position_id"), "performance_percent", result,
			"min_performance_percent", position.Get("position_min_performance_percent"),
			"profit_loss", position.Get("position_profit_loss"), "direction", position.Get("action"),
			"entry", pyjson.Obj("filled_at", daykind.UTCISO(opened)),
			"exit", pyjson.Obj("filled_at", closedAt, "group", trades.ExitGroup(reason))))
	}
	return closed, waiting
}

// realSessions is what a rule's positions made of the sessions it was live for; a window with one that is not over says
// nothing. most is the day's loss limit, nil when it is not told.
func realSessions(positions []*pyjson.Object, lived []dayresults.Session, most *float64) *pyjson.Object {
	closed, waiting := realTrades(positions)
	var days []*pyjson.Object
	seen := map[string]bool{}
	for _, session := range lived {
		if !seen[session.RunDay] {
			seen[session.RunDay] = true
			days = append(days, pyjson.Obj("day", session.RunDay, "status", dayresults.Tested))
		}
	}
	found := dayresults.Results(days, closed, lived, daykind.EarlyMinutes, most)
	for _, session := range lived {
		for _, w := range session.Windows {
			if slices.ContainsFunc(waiting, func(at float64) bool { return w.Start <= at && at < w.End }) {
				found.In("sessions").In(session.Day).In("windows").Delete(w.Name)
			}
		}
	}
	return found
}

func (s *Service) paperResults(row *pyjson.Object, t trading) (*pyjson.Object, error) {
	paperListed := slices.Clone(listed(s.paperDays(), pytext.Str(row.Get("rule"))))
	slices.SortStableFunc(paperListed, func(a, b *pyjson.Object) int {
		return cmp.Compare(pytext.Str(a.Get("day")), pytext.Str(b.Get("day")))
	})
	key := fmt.Sprint(row.Get("id"), row.Get("since"), t.digest, t.zone, int64(s.now()/listingSeconds))
	for _, day := range paperListed {
		key += fmt.Sprint("|", day.Get("day"), day.Get("run_id"), day.Get("state"))
	}
	if found, there := read(s, &s.results, key); there {
		return found, nil
	}
	lived, err := s.livedOf(row, t, s.now())
	if err != nil {
		return nil, err
	}
	wanted := map[any]bool{}
	for _, session := range lived {
		wanted[session.RunDay] = true
	}
	var days, trades []*pyjson.Object
	for _, day := range paperListed {
		date, _ := day.Get("day").(string)
		if !wanted[date] {
			continue
		}
		if day.Get("state") == "no_entry" {
			days = append(days, pyjson.Obj("day", day.Get("day"), "status", dayresults.Tested))
			continue
		}
		if !pyjson.Truthy(day.Get("run_id")) {
			continue
		}
		run := pytext.Str(day.Get("run_id"))
		of, err := s.Runs.Days(run)
		if err == nil {
			days = append(days, of...)
			of, err = s.Runs.Trades(run)
			trades = append(trades, of...)
		}
		if err != nil && !gone(err) {
			return nil, err
		}
	}
	found := dayresults.Results(days, trades, lived, daykind.EarlyMinutes, nil)
	s.keepResults(key, found)
	return found, nil
}

// resultsOf is what a row made of each session, nil for none. mapped reads a configuration from all its runs.
func (s *Service) resultsOf(ctx context.Context, row *pyjson.Object, t trading, mapped bool) (*pyjson.Object, error) {
	switch {
	case row.Get("kind") == realKind:
		return s.realResults(ctx, row, t)
	case row.Get("kind") == paperKind:
		return s.paperResults(row, t)
	case mapped:
		return s.joinedResults(row, t)
	}
	return s.runResults(row, t)
}

// resultsBy are those of each row, by its id.
func (s *Service) resultsBy(ctx context.Context, rows []*pyjson.Object, t trading, mapped bool,
) (map[any]*pyjson.Object, error) {
	found := map[any]*pyjson.Object{}
	for _, row := range rows {
		results, err := s.resultsOf(ctx, row, t, mapped)
		if err != nil {
			return nil, err
		}
		found[row.Get("id")] = results
	}
	return found, nil
}

type box struct{ from, to string } // the days of the lock box; to "" for every day after from

func (s *Service) lockbox() *box {
	// The lock box is the backtests' own: without them there is none, as Python.
	if s.LockBox == nil || s.Runs == nil {
		return nil
	}
	held := s.LockBox()
	if held == nil {
		return nil
	}
	found := &box{from: held.From.String()}
	if held.To != nil {
		found.to = held.To.String()
	}
	return found
}

func (b *box) holds(day string) bool { return b != nil && day >= b.from && (b.to == "" || day <= b.to) }

// resultOf is what one window of one day made, nil when it was not tested.
func resultOf(results *pyjson.Object, day, window string) *pyjson.Object {
	session := results.In("sessions").In(day)
	if session == nil || session.Get("status") != dayresults.Tested {
		return nil
	}
	found, is := session.In("windows").Get(window).(*pyjson.Object)
	if !is {
		return nil
	}
	said := found.Clone().Set("partial", session.Get("partial"))
	for key, value := range session.In("of").All() {
		said.Set(key, value)
	}
	return said
}
