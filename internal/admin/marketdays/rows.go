package marketdays

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// dayOf is the day a text begins with.
func dayOf(value any) (pytime.Date, bool) {
	if !pyjson.Truthy(value) {
		return pytime.Date{}, false
	}
	day, err := pytime.ParseDate(pytext.Head(pytext.Str(value), 10))
	return day, err == nil
}

// underWay is the session under way, measured on what has come; nil when there is none.
func (s *Service) underWay(ctx context.Context, asset Asset, found *settings, sessions *pyjson.Object, others []Asset,
	now float64,
) (*daykind.Kept, error) {
	session, err := daykind.SessionOf(now, found.windows[0].Timezone)
	if err != nil {
		return nil, err
	}
	if !daykind.IsSession(session) || sessions.Has(session.String()) {
		return nil, nil
	}
	start, _, _, err := s.span(session, found.windows)
	if err != nil || now < start+10*60 {
		return nil, err
	}
	s.mu.Lock()
	known, there := s.today[asset.Ref()]
	s.mu.Unlock()
	if !there || now-known.at > todaySeconds || known.value.Day != session {
		entry, err := s.entry(ctx, asset, session, found.windows, sessions, others, &now)
		if err != nil {
			return nil, err
		}
		known = timed[*daykind.Kept]{now, &daykind.Kept{Day: session, Entry: entry}}
		s.mu.Lock()
		s.today[asset.Ref()] = known
		s.mu.Unlock()
	}
	return known.value, nil
}

// seed are another index's last ranges before the first day of one.
func (s *Service) seed(others []Asset, window string, first pytime.Date, minCoverage float64) ([]float64, error) {
	for _, other := range others {
		sessions, err := s.sessionsOf(other)
		if err != nil {
			return nil, err
		}
		var ranges []float64
		for _, day := range slices.Sorted(sessions.Keys()) {
			entry := sessions.In(day)
			features := entry.In("windows").In(window)
			if day < first.String() && entry.Get("us") == daykind.USOpenDay && features != nil &&
				daykind.Complete(features, minCoverage) {
				x, _ := pyjson.Number(features.Get("range_percent"))
				ranges = append(ranges, x)
			}
		}
		if len(ranges) > 0 {
			return ranges[max(0, len(ranges)-daykind.RangeSessions):], nil
		}
	}
	return nil, nil
}

func thresholdsKey(thresholds *pyjson.Object) string {
	return string(pyjson.MustMarshal(thresholds, pyjson.Style{SortKeys: true}))
}

// rows are a window of each session of an index, typed; thresholds nil for those of the settings. What is given is not
// to be changed.
func (s *Service) rows(ctx context.Context, config *pyjson.Object, found *settings, asset Asset, window string,
	thresholds *pyjson.Object,
) ([]*pyjson.Object, error) {
	others := without(Tracked(config), asset)
	// Before what is read of the files: a session kept meanwhile is then read at the next page, never taken for read.
	tokens := s.tokens(append([]Asset{asset}, others...))
	kept, err := s.store.sessions(asset)
	if err != nil {
		return nil, err
	}
	now := s.now()
	today, err := s.underWay(ctx, asset, found, kept, others, now)
	if err != nil {
		return nil, err
	}
	if thresholds == nil {
		thresholds = found.thresholds
	}
	minuteOfToday := int64(-1)
	if today != nil {
		minuteOfToday = int64(now / todaySeconds)
	}
	key := fmt.Sprint(asset.Ref(), window, tokens, thresholdsKey(thresholds), found.minCoverage, found.digest(), minuteOfToday)
	if rows, is := read(s, &s.typed, key); is {
		return rows, nil
	}
	var sessions []daykind.Kept
	for _, day := range slices.Sorted(kept.Keys()) {
		if date, is := dayOf(day); is {
			sessions = append(sessions, daykind.Kept{Day: date, Entry: kept.In(day)})
		}
	}
	if today != nil {
		sessions = append(sessions, *today)
	}
	var seed []float64
	if len(sessions) > 0 {
		if seed, err = s.seed(others, window, sessions[0].Day, found.minCoverage); err != nil {
			return nil, err
		}
	}
	rows := daykind.Rows(sessions, window, thresholds, seed, found.minCoverage)
	for i, row := range rows {
		row.Set("us_name", sessions[i].Entry.Get("us_name")).Set("previous", sessions[i].Entry.Get("previous"))
	}
	keep(s, &s.typed, key, rows)
	return rows, nil
}

func dayText(row *pyjson.Object) string { return row.Text("day") }

// reference are the rows an index's sessions are compared with: its own, and before its first those of another, marked
// borrowed.
func (s *Service) reference(ctx context.Context, config *pyjson.Object, found *settings, asset Asset, window string,
) ([]*pyjson.Object, error) {
	own, err := s.rows(ctx, config, found, asset, window, nil)
	if err != nil {
		return nil, err
	}
	for _, other := range without(Tracked(config), asset) {
		rows, err := s.rows(ctx, config, found, other, window, nil)
		if IsUnreadable(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var earlier []*pyjson.Object
		for _, row := range rows {
			if (len(own) == 0 || dayText(row) < dayText(own[0])) && row.Get("status") != daykind.InProgress {
				earlier = append(earlier, row.Clone().Set("borrowed", true).Set("asset", other.Ref()))
			}
		}
		if len(earlier) > 0 {
			return append(earlier, own...), nil
		}
	}
	return own, nil
}

// state is what the answers computed from the reference rest on.
func (s *Service) state(config *pyjson.Object, found *settings, asset Asset, window string) string {
	return fmt.Sprint(asset.Ref(), window, s.tokens(Tracked(config)), thresholdsKey(found.thresholds), found.minCoverage,
		found.digest())
}

// tokens change when the file of one of the indexes does.
func (s *Service) tokens(assets []Asset) []int64 {
	tokens := make([]int64, len(assets))
	for i, asset := range assets {
		tokens[i] = s.store.token(asset)
	}
	return tokens
}

type analysis struct {
	state     string // of what it was read from, or of just before
	reference []*pyjson.Object
	byDay     map[string]*pyjson.Object
	pairs     map[int][]daykind.Pair
	// looks are what each day looked like after its first minutes, by the minutes; nil where it could not be told.
	looks              map[int]map[string]*pyjson.Object
	skills             map[int]*pyjson.Object
	sessions, borrowed int
}

func (s *Service) analysis(ctx context.Context, config *pyjson.Object, found *settings, asset Asset, window string,
) (*analysis, error) {
	state := s.state(config, found, asset, window)
	reference, err := s.reference(ctx, config, found, asset, window)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprint(state, " ", int64(s.now()/todaySeconds))
	if known, is := read(s, &s.analyses, key); is {
		return known, nil
	}
	a := &analysis{
		state: state, reference: reference, byDay: map[string]*pyjson.Object{}, pairs: map[int][]daykind.Pair{},
		looks: map[int]map[string]*pyjson.Object{}, skills: map[int]*pyjson.Object{},
	}
	for _, row := range reference {
		a.byDay[dayText(row)] = row
		if pyjson.Truthy(row.Get("type")) {
			a.sessions++
			if pyjson.Truthy(row.Get("borrowed")) {
				a.borrowed++
			}
		}
	}
	for _, minutes := range daykind.EarlyMinutes {
		pairs := daykind.Looks(reference, minutes, found.thresholds, found.minCoverage)
		a.pairs[minutes], a.skills[minutes] = pairs, daykind.Skills(pairs)
		a.looks[minutes] = map[string]*pyjson.Object{}
		for _, pair := range pairs {
			a.looks[minutes][pair.Day] = pair.Look
		}
	}
	keep(s, &s.analyses, key, a)
	return a, nil
}

// ready are the sessions compared one way, with each day's figures.
func (s *Service) ready(a *analysis, way string, minutes int) (*daykind.Prepared, map[string]*pyjson.Object) {
	figures := map[string]*pyjson.Object{}
	if way == daykind.Whole {
		for _, row := range a.reference {
			figures[dayText(row)] = daykind.WholeFigures(row)
		}
	} else {
		figures = daykind.StartFigures(a.reference, a.pairs[minutes], minutes)
	}
	key := fmt.Sprint(a.state, way, minutes)
	if known, is := read(s, &s.prepared, key); is {
		return known, figures
	}
	var typed []daykind.Figures
	for _, row := range a.reference {
		if pyjson.Truthy(row.Get("type")) {
			typed = append(typed, daykind.Figures{Day: dayText(row), Figures: figures[dayText(row)]})
		}
	}
	prepared := daykind.Prepare(typed, way)
	keep(s, &s.prepared, key, prepared)
	return prepared, figures
}

// KindsBetween are the types of the trading days of a period, by the day a run trades them; nil without any index.
func (s *Service) KindsBetween(ctx context.Context, first, last pytime.Date) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	type typedOf struct {
		ref  string
		rows map[string]*pyjson.Object
	}
	var typed []typedOf
	for _, asset := range Tracked(config) {
		rows, err := s.rows(ctx, config, found, asset, found.windows[0].Name, nil)
		if IsUnreadable(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		one := typedOf{asset.Ref(), map[string]*pyjson.Object{}}
		for _, row := range rows {
			one.rows[dayText(row)] = row
		}
		typed = append(typed, one)
	}
	if len(typed) == 0 {
		return nil, nil
	}
	spans, err := s.spans(first.Add(-1), last.Add(1), found.windows, hours.Timezone(config))
	if err != nil {
		return nil, err
	}
	days := &pyjson.Object{}
	for _, session := range spans {
		if session.RunDay < first.String() || session.RunDay > last.String() {
			continue
		}
		var row *pyjson.Object
		ref := ""
		for _, one := range typed {
			candidate, there := one.rows[session.Day]
			if !there || candidate.Get("status") == daykind.InProgress {
				continue
			}
			if row == nil || row.Get("status") != daykind.Typed && candidate.Get("status") == daykind.Typed {
				row, ref = candidate, one.ref
			}
		}
		if row == nil {
			continue
		}
		kind := row.In("type")
		var gap any
		if row.Get("status") == daykind.Typed {
			gap = row.In("context").Get("gap")
		}
		days.Set(session.RunDay, pyjson.Obj("session", session.Day, "status", row.Get("status"), "asset", ref,
			"shape", kind.Get("shape"), "direction", kind.Get("direction"), "size", kind.Get("size"), "gap", gap))
	}
	return pyjson.Obj("version", dayKindsVersion, "made_at", s.Clock().UTC().Format("2006-01-02T15:04:05Z"),
		"asset", typed[0].ref, "window", found.windows[0].Name, "thresholds", typingDigest(found), "days", days), nil
}

func windowOf(found *settings, name string) daykind.Window {
	if i := slices.IndexFunc(found.windows, func(w daykind.Window) bool { return w.Name == name }); i >= 0 {
		return found.windows[i]
	}
	return found.windows[0]
}

// Calibration is what thresholds the sessions kept would suggest, beside the frequencies each set gives.
func (s *Service) Calibration(ctx context.Context, ref, window string) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	var asset Asset
	if ref != "" {
		if asset, err = assetOf(config, ref); err != nil {
			return nil, err
		}
	} else {
		most := -1
		for _, one := range Tracked(config) {
			sessions, err := s.sessionsOf(one)
			if err != nil {
				return nil, err
			}
			if sessions.Len() > most {
				asset, most = one, sessions.Len()
			}
		}
	}
	chosen := windowOf(found, window)
	rows, err := s.rows(ctx, config, found, asset, chosen.Name, nil)
	if err != nil {
		return nil, err
	}
	answer := pyjson.Obj("asset", asset.Ref(), "window", chosen.Name, "least", daykind.LeastCalibration,
		"revision", found.revision,
		"current", pyjson.Obj("thresholds", found.thresholds, "frequencies", daykind.Frequencies(rows)), "suggested", nil)
	if suggested := daykind.Suggested(rows); suggested != nil {
		merged := found.thresholds.Clone()
		for name, value := range suggested.All() {
			merged.Set(name, value)
		}
		again, err := s.rows(ctx, config, found, asset, chosen.Name, merged)
		if err != nil {
			return nil, err
		}
		answer.Set("suggested", pyjson.Obj("thresholds", merged, "changes", suggested, "frequencies", daykind.Frequencies(again)))
	}
	return answer, nil
}

const (
	noSession  = "none"
	notStarted = "not_started"
	underWay   = "under_way"
	over       = "over"
)

// Today is where the day stands: its windows, what was known early of each, and its type so far.
func (s *Service) Today(ctx context.Context, ref string) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, ref)
	if err != nil {
		return nil, err
	}
	zone, now := found.windows[0].Timezone, s.now()
	session, err := daykind.SessionOf(now, zone)
	if err != nil {
		return nil, err
	}
	name := session.String()
	answer := pyjson.Obj("day", name, "asset", asset.Ref(), "market_timezone", zone, "session", noSession, "us", nil,
		"us_name", nil, "current", nil, "windows", []any{}, "at", daykind.UTCISO(now))
	if !daykind.IsSession(session) {
		return answer, nil
	}
	us, early, usName := s.usDay(session)
	answer.Set("us", us).Set("us_name", usName)
	if us == daykind.USClosed {
		return answer.Set("session", daykind.Closed), nil
	}
	entries := []*pyjson.Object{}
	states := map[string]bool{}
	for _, window := range found.windows {
		start, end, is, err := window.Bounds(session, early)
		if err != nil {
			return nil, err
		}
		if !is {
			continue
		}
		state := underWay
		if now < start {
			state = notStarted
		} else if now >= end {
			state = over
		}
		var into any
		if state == underWay {
			into = int64((now - start) / 60)
		}
		entry := pyjson.Obj("name", window.Name, "label", window.Label, "start", daykind.UTCISO(start),
			"end", daykind.UTCISO(end), "state", state, "minutes_in", into, "status", nil, "type", nil, "early", nil)
		if state != notStarted {
			a, err := s.analysis(ctx, config, found, asset, window.Name)
			if err != nil {
				return nil, err
			}
			if row := a.byDay[name]; row != nil && !pyjson.Truthy(row.Get("borrowed")) {
				entry.Set("status", row.Get("status"))
				if kind := row.In("type"); kind.Len() > 0 {
					entry.Set("type", pyjson.Obj("shape", kind.Get("shape"), "direction", kind.Get("direction"),
						"size", kind.Get("size")))
				}
				if seen := daykind.EarlyOf(a.pairs, name, a.skills); len(seen) > 0 {
					entry.Set("early", seen[len(seen)-1])
				}
			}
		}
		entries, states[state] = append(entries, entry), true
	}
	answer.Set("windows", entries)
	said := underWay
	switch kinds := strings.Join(slices.Sorted(maps.Keys(states)), ","); kinds {
	case "":
		said = noSession
	case notStarted, over:
		said = kinds
	}
	answer.Set("session", said)
	// The window under way that started last, else the one over that ended last.
	var current *pyjson.Object
	for _, state := range []string{underWay, over} {
		for _, entry := range entries {
			if entry.Get("state") != state {
				continue
			}
			later := current == nil
			if !later && state == underWay {
				later = entry.Text("start") > current.Text("start")
			} else if !later {
				later = cmpPair(entry.Text("end"), entry.Text("start"), current.Text("end"), current.Text("start"))
			}
			if later {
				current = entry
			}
		}
		if current != nil {
			answer.Set("current", current.Get("name"))
			break
		}
	}
	return answer, nil
}

func cmpPair(a1, a2, b1, b2 string) bool { return a1 > b1 || a1 == b1 && a2 > b2 }
