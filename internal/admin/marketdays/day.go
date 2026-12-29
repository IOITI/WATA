package marketdays

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

func noSessionOn(day string) error { return refuse.NotFoundf("No session of the index on %s", day) }

func names(windows []daykind.Window) []string {
	found := make([]string, len(windows))
	for i, w := range windows {
		found[i] = w.Name
	}
	return found
}

func byDay(rows []*pyjson.Object) map[string]*pyjson.Object {
	found := map[string]*pyjson.Object{}
	for _, row := range rows {
		found[dayText(row)] = row
	}
	return found
}

func rounded4(x float64) float64 { return pynum.Round(x, 4) }

func objects(found []*pyjson.Object) []*pyjson.Object {
	if found == nil {
		return []*pyjson.Object{}
	}
	return found
}

// DayAsked is what a day's page is asked.
type DayAsked struct {
	Day            pytime.Date
	Asset          string
	Configurations []string
	Every, Mapped  bool
	WithoutRules   bool
}

// Day is one day of an index: its bars, what each window was, and what each configuration did of it.
func (s *Service) Day(ctx context.Context, q DayAsked) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, q.Asset)
	if err != nil {
		return nil, err
	}
	name := q.Day.String()
	windowNames := names(found.windows)
	perWindow := map[string]map[string]*pyjson.Object{}
	for _, window := range windowNames {
		rows, err := s.rows(ctx, config, found, asset, window, nil)
		if err != nil {
			return nil, err
		}
		perWindow[window] = byDay(rows)
	}
	order := []string{}
	for _, window := range windowNames {
		if len(perWindow[window]) > 0 {
			order = slices.Sorted(maps.Keys(perWindow[window]))
			break
		}
	}
	described := &pyjson.Object{}
	for _, window := range found.windows {
		row := perWindow[window.Name][name]
		if row == nil {
			continue
		}
		described.Set(window.Name, pyjson.Obj("label", window.Label, "status", row.Get("status"),
			"features", row.Get("features"), "context", row.Get("context"), "type", row.Get("type"), "before", row.Get("before")))
	}
	if described.Len() == 0 {
		return nil, noSessionOn(name)
	}
	anyRow := perWindow[windowNames[0]][name]
	if anyRow == nil {
		return nil, noSessionOn(name)
	}
	start, end, early, err := s.span(q.Day, found.windows)
	if err != nil {
		return nil, err
	}
	bars, err := s.Reader.Minutes(ctx, asset, start, min(end, s.now()))
	if err != nil {
		return nil, err
	}
	held := s.lockbox()
	locked := held.holds(name)
	var candidates []*pyjson.Object
	if q.Mapped {
		candidates, err = s.strategies(ctx)
	} else {
		candidates, err = s.candidates(ctx)
	}
	if err != nil {
		return nil, err
	}
	taken := candidates
	if !q.Every && !q.Mapped {
		taken = picked(candidates, q.Configurations)
	}
	ofRules := []*pyjson.Object{}
	if !q.WithoutRules {
		ofRules = s.ruleRows()
	}
	ranking := map[string][]*pyjson.Object{}
	untested := []*pyjson.Object{}
	spans, err := s.spans(q.Day, q.Day, found.windows, hours.Timezone(config))
	if err != nil {
		return nil, err
	}
	var runDay any
	for _, session := range spans {
		if session.Day == name {
			runDay = session.RunDay
		}
	}
	if !locked {
		paper := &pyjson.Object{}
		if len(ofRules) > 0 {
			paper = s.paperDays()
		}
		t := trading{found.windows, found.digest(), hours.Timezone(config)}
		for _, candidate := range append(slices.Clone(ofRules), taken...) {
			results, err := s.resultsOf(ctx, candidate, t, q.Mapped)
			if err != nil {
				return nil, err
			}
			session := results.In("sessions").In(name)
			kind := candidate.Get("kind")
			if session == nil || session.Get("status") != dayresults.Tested {
				if !pyjson.Truthy(kind) {
					untested = append(untested, pyjson.Obj("configuration", candidate.Get("id"), "name", candidate.Get("name"),
						"run", candidate.Get("run"), "status", session.Get("status")))
				}
				continue
			}
			of := session.In("of")
			if of.Len() == 0 {
				of = candidate
			}
			run, stale := of.Get("run"), of.Get("stale")
			about := &pyjson.Object{}
			if pyjson.Truthy(kind) {
				about = pyjson.Obj("kind", kind, "rule", candidate.Get("rule"))
				var onPaper *pyjson.Object
				for _, day := range listed(paper, pytext.Str(candidate.Get("rule"))) {
					if day.Get("day") == runDay {
						onPaper = day
						break
					}
				}
				run = nil
				if kind == paperKind {
					run = onPaper.Get("run_id")
				}
				stale = kind == paperKind && pyjson.Truthy(onPaper.Get("stale"))
			}
			for _, window := range windowNames {
				result, is := session.In("windows").Get(window).(*pyjson.Object)
				if !is {
					continue
				}
				said := pyjson.Obj("configuration", candidate.Get("id"), "name", candidate.Get("name"), "run", run,
					"run_day", runDay)
				for key, value := range about.All() {
					said.Set(key, value)
				}
				said.Set("stale", stale).Set("partial", session.Get("partial")).
					Set("modelled", pyjson.Truthy(candidate.Get("modelled"))).Set("chart", candidate.Get("chart")).
					Set("experiment", of.Get("experiment"))
				for key, value := range result.All() {
					if key != "trade_ids" {
						said.Set(key, value)
					}
				}
				ranking[window] = append(ranking[window], said)
			}
		}
	}
	windows := []*pyjson.Object{}
	for _, window := range found.windows {
		if !described.Has(window.Name) {
			continue
		}
		said := pyjson.Obj("name", window.Name)
		for key, value := range described.In(window.Name).All() {
			said.Set(key, value)
		}
		from, to, is, err := window.Bounds(q.Day, early)
		if err != nil {
			return nil, err
		}
		var startSaid, endSaid any
		average := []any{}
		if is {
			startSaid, endSaid = daykind.UTCISO(from), daykind.UTCISO(to)
			for _, point := range daykind.AverageLine(bars, from, to) {
				average = append(average, []any{point.T, rounded4(point.Price)})
			}
		}
		windows = append(windows, said.Set("start", startSaid).Set("end", endSaid).Set("average", average))
	}
	drawn := []any{}
	for _, bar := range bars {
		drawn = append(drawn, []any{bar.T, rounded4(bar.Open), rounded4(bar.High), rounded4(bar.Low), rounded4(bar.Close)})
	}
	ranked := &pyjson.Object{}
	for _, window := range windowNames {
		ranked.Set(window, objects(dayresults.Ranking(ranking[window])))
	}
	var earlier, later any
	at, _ := slices.BinarySearch(order, name)
	if at < len(order) && order[at] == name {
		if at > 0 {
			earlier = order[at-1]
		}
		if at+1 < len(order) {
			later = order[at+1]
		}
	}
	return pyjson.Obj("day", name, "weekday", daykind.Weekday(q.Day), "asset", asset.Ref(), "us", anyRow.Get("us"),
		"us_name", anyRow.Get("us_name"), "previous", anyRow.Get("previous"),
		"market_timezone", found.windows[0].Timezone, "trading_timezone", hours.Timezone(config), "windows", windows,
		"us_open", daykind.UTCISO(daykind.USOpen(q.Day)), "bars", drawn, "releases", s.releases(name), "lockbox", locked,
		"ranking", ranked, "untested", untested, "every", q.Every, "real", !q.WithoutRules, "earlier", earlier,
		"later", later, "thresholds", found.thresholds), nil
}

// AlikeAsked is what the days resembling one are asked.
type AlikeAsked struct {
	Day                  pytime.Date
	Asset, Window        string
	Configurations       []string
	Mapped, WithoutRules bool
}

// Alike are the days resembling one, as a whole and after its first minutes, and what each configuration did of them.
func (s *Service) Alike(ctx context.Context, q AlikeAsked) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, q.Asset)
	if err != nil {
		return nil, err
	}
	chosen := windowOf(found, q.Window)
	a, err := s.analysis(ctx, config, found, asset, chosen.Name)
	if err != nil {
		return nil, err
	}
	name := q.Day.String()
	own := a.byDay[name]
	if own == nil || pyjson.Truthy(own.Get("borrowed")) {
		return nil, noSessionOn(name)
	}
	seen := daykind.EarlyOf(a.pairs, name, a.skills)
	var candidates []*pyjson.Object
	if q.Mapped {
		candidates, err = s.strategies(ctx)
	} else {
		candidates, err = s.candidates(ctx)
	}
	if err != nil {
		return nil, err
	}
	compared := []*pyjson.Object{}
	if !q.WithoutRules {
		compared = s.ruleRows()
	}
	if q.Mapped {
		compared = append(compared, candidates...)
	} else {
		compared = append(compared, picked(candidates, q.Configurations)...)
	}
	kept := []string{"percent", "trades", "wins"}
	if q.Mapped {
		kept = append(kept, "lowest", "drawdown")
	}
	t := trading{found.windows, found.digest(), hours.Timezone(config)}
	results, err := s.resultsBy(ctx, compared, t, q.Mapped)
	if err != nil {
		return nil, err
	}
	held := s.lockbox()

	described := func(twin *pyjson.Object, minutes int) *pyjson.Object {
		day := twin.Text("day")
		other := a.byDay[day]
		locked := held.holds(day)
		ofDay := &pyjson.Object{}
		if !locked {
			for _, candidate := range compared {
				result := resultOf(results[candidate.Get("id")], day, chosen.Name)
				counted := result
				if result != nil && minutes != 0 {
					counted, _ = result.In("after").Get(strconv.Itoa(minutes)).(*pyjson.Object)
				}
				if counted == nil {
					continue
				}
				said := &pyjson.Object{}
				for _, key := range kept {
					if counted.Has(key) {
						said.Set(key, counted.Get(key))
					}
				}
				if q.Mapped {
					said.Set("run", result.Get("run")).Set("experiment", result.Get("experiment"))
				}
				ofDay.Set(pytext.Str(candidate.Get("id")), said)
			}
		}
		kind := other.In("type")
		borrowed := pyjson.Truthy(other.Get("borrowed"))
		var from any
		if borrowed {
			from = other.Get("asset")
		}
		said := twin.Clone()
		return said.Set("weekday", other.Get("weekday")).Set("shape", kind.Get("shape")).
			Set("direction", kind.Get("direction")).Set("size", kind.Get("size")).Set("borrowed", borrowed).
			Set("asset", from).Set("lockbox", locked).Set("results", ofDay)
	}

	cut := 0
	for _, look := range seen {
		n, _ := pyjson.Number(look.Get("minutes"))
		cut = max(cut, int(n))
	}
	ways := &pyjson.Object{}
	for _, way := range []struct {
		name    string
		minutes int
	}{{daykind.Whole, 0}, {daykind.Start, cut}} {
		var minutes any
		if way.minutes != 0 {
			minutes = way.minutes
		}
		said := pyjson.Obj("way", way.name, "minutes", minutes, "known", false, "twins", []any{}, "compared", 0,
			"nearest", nil, "enough", false, "means", &pyjson.Object{})
		ways.Set(way.name, said)
		if way.name == daykind.Whole && !pyjson.Truthy(own.Get("type")) || way.name == daykind.Start && way.minutes == 0 {
			continue
		}
		ready, figures := s.ready(a, way.name, way.minutes)
		if figures[name] == nil || figures[name].Len() == 0 {
			continue
		}
		var given *pyjson.Object
		if _, scored := ready.Scored[name]; !scored {
			given = figures[name]
		}
		near := ready.Nearest(name, given)
		twins := []*pyjson.Object{}
		for _, twin := range listed(near, "twins") {
			twins = append(twins, described(twin, way.minutes))
		}
		var nearest any
		if one := near.In("nearest"); one.Len() > 0 {
			nearest = described(one, way.minutes)
		}
		means := &pyjson.Object{}
		for _, candidate := range compared {
			id := pytext.Str(candidate.Get("id"))
			var values []float64
			for _, twin := range twins {
				if of, there := twin.In("results").Get(id).(*pyjson.Object); there {
					value, _ := pyjson.Real(of.Get("percent"))
					values = append(values, value)
				}
			}
			var mean any
			if len(values) >= daykind.Twins {
				mean = pynum.Round(pynum.Mean(values), 3)
			}
			means.Set(id, pyjson.Obj("n", len(values), "mean", mean))
		}
		said.Set("known", true).Set("compared", near.Get("compared")).Set("enough", near.Get("enough")).
			Set("twins", twins).Set("nearest", nearest).Set("means", means)
	}
	rows := []*pyjson.Object{}
	for _, candidate := range compared {
		said := pyjson.Obj("id", candidate.Get("id"), "name", candidate.Get("name"), "run", candidate.Get("run"),
			"experiment", candidate.Get("experiment"), "modelled", pyjson.Truthy(candidate.Get("modelled")),
			"chart", candidate.Get("chart"))
		if pyjson.Truthy(candidate.Get("kind")) {
			said.Set("kind", candidate.Get("kind")).Set("rule", candidate.Get("rule"))
		}
		rows = append(rows, said)
	}
	var first any
	if len(a.reference) > 0 {
		first = a.reference[0].Get("day")
	}
	return pyjson.Obj("day", name, "asset", asset.Ref(), "window", chosen.Name, "status", own.Get("status"),
		"lockbox", held.holds(name),
		"reference", pyjson.Obj("sessions", a.sessions, "borrowed", a.borrowed, "first", first),
		"early", objects(seen), "twins", ways, "most", daykind.Twins, "rows", rows), nil
}

// KindAsked is the kind of day whose results are asked.
type KindAsked struct {
	Shape, Size, Gap, Before string
	First, Last              *pytime.Date
	Asset, Window            string
}

// ByKind is every configuration's results on the days of one kind, over every run of each.
func (s *Service) ByKind(ctx context.Context, q KindAsked) (*pyjson.Object, error) {
	kind := &pyjson.Object{}
	for _, one := range [][2]string{{"shape", q.Shape}, {"size", q.Size}, {"gap", q.Gap}, {"before", q.Before}} {
		if one[1] == "" {
			continue
		}
		kind.Set(one[0], one[1])
	}
	if kind.Len() == 0 {
		return nil, refuse.Invalidf("Name the kind of day: a shape, a size, a gap, or the size of the session before")
	}
	for name, value := range kind.All() {
		known := daykind.Sizes
		switch name {
		case "shape":
			known = daykind.Shapes
		case "gap":
			known = daykind.Gaps
		}
		if !slices.Contains(known, value.(string)) {
			return nil, refuse.Invalidf("%s is one of %s", name, strings.Join(known, ", "))
		}
	}
	if q.First != nil && q.Last != nil && q.Last.Before(*q.First) {
		return nil, refuse.Invalidf("The period ends before it starts")
	}
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, q.Asset)
	if err != nil {
		return nil, err
	}
	chosen := windowOf(found, q.Window)
	rows, err := s.rows(ctx, config, found, asset, chosen.Name, nil)
	if err != nil {
		return nil, err
	}
	matches := func(row *pyjson.Object) bool {
		if row.Get("status") != daykind.Typed || row.Get("us") == daykind.USClosed {
			return false
		}
		for name, value := range kind.All() {
			var has any
			switch name {
			case "gap":
				has = row.In("context").Get("gap")
			case "before":
				has = row.In("before").Get("size")
			default:
				has = row.In("type").Get(name)
			}
			if has != value {
				return false
			}
		}
		return true
	}
	sessions := []string{}
	for _, row := range rows {
		day := dayText(row)
		if matches(row) && (q.First == nil || day >= q.First.String()) && (q.Last == nil || day <= q.Last.String()) {
			sessions = append(sessions, day)
		}
	}
	held := s.lockbox()
	days := []string{}
	for _, day := range sessions {
		if !held.holds(day) {
			days = append(days, day)
		}
	}
	candidates, err := s.strategies(ctx)
	if err != nil {
		return nil, err
	}
	t := trading{found.windows, found.digest(), hours.Timezone(config)}
	listed := []dayresults.KindRow{}
	for _, candidate := range candidates {
		results, err := s.resultsOf(ctx, candidate, t, true)
		if err != nil {
			return nil, err
		}
		var of []dayresults.DayResult
		byRun := map[string]*pyjson.Object{}
		for _, day := range days {
			if result := resultOf(results, day, chosen.Name); result != nil {
				of = append(of, dayresults.DayResult{Day: day, Result: result})
				byRun[pytext.Str(result.Get("run"))] = result
			}
		}
		if len(of) == 0 {
			continue
		}
		runs := slices.Sorted(maps.Keys(byRun))
		slices.Reverse(runs)
		stale := false
		for _, result := range byRun {
			stale = stale || pyjson.Truthy(result.Get("stale"))
		}
		about := pyjson.Obj("configuration", candidate.Get("id"), "name", candidate.Get("name"), "run", runs[0],
			"other_runs", append([]string{}, runs[1:]...), "stale", stale,
			"modelled", pyjson.Truthy(candidate.Get("modelled")), "chart", candidate.Get("chart"),
			"experiment", byRun[runs[0]].Get("experiment"))
		listed = append(listed, dayresults.KindRow{About: about, Results: of})
	}
	table := dayresults.KindTable(listed, days, found.minimumDays)
	var from, to any
	if q.First != nil {
		from = q.First.String()
	}
	if q.Last != nil {
		to = q.Last.String()
	}
	var first, last any
	if len(days) > 0 {
		first, last = days[0], days[len(days)-1]
	}
	answer := pyjson.Obj("asset", asset.Ref(), "window", chosen.Name, "kind", kind,
		"period", pyjson.Obj("from", from, "to", to), "sessions", len(sessions), "lockbox", len(sessions)-len(days),
		"first", first, "last", last)
	return answer.Set("rows", table.Get("rows")).Set("check", table.Get("check")), nil
}

// Similar are the days like one, with what did best and worst of each.
func (s *Service) Similar(ctx context.Context, day pytime.Date, asset, window string) (*pyjson.Object, error) {
	found, err := s.Alike(ctx, AlikeAsked{Day: day, Asset: asset, Window: window, Mapped: true, WithoutRules: true})
	if err != nil {
		return nil, err
	}
	about := map[string]*pyjson.Object{}
	for _, row := range listed(found, "rows") {
		about[row.Text("id")] = pyjson.Obj("name", row.Get("name"), "run", row.Get("run"),
			"experiment", row.Get("experiment"), "modelled", row.Get("modelled"), "chart", row.Get("chart"))
	}
	var twins []*pyjson.Object
	for _, value := range found.In("twins").All() {
		way := value.(*pyjson.Object)
		of, _ := way.Get("twins").([]*pyjson.Object)
		twins = append(twins, of...)
		if nearest := way.In("nearest"); nearest != nil {
			twins = append(twins, nearest)
		}
	}
	noted := []string{day.String()}
	for _, twin := range twins {
		noted = append(noted, twin.Text("day"))
	}
	notes, err := s.Notes.OfDays(noted)
	if err != nil {
		return nil, err
	}
	for name, value := range found.In("twins").All() {
		way := value.(*pyjson.Object)
		of, _ := way.Get("twins").([]*pyjson.Object)
		if nearest := way.In("nearest"); nearest != nil {
			of = append(slices.Clone(of), nearest)
		}
		for _, twin := range of {
			results := twin.In("results")
			var listed []*pyjson.Object
			for key, value := range results.All() {
				result := value.(*pyjson.Object)
				if name == daykind.Start && !pyjson.Truthy(result.Get("trades")) {
					continue
				}
				one := pyjson.Obj("configuration", key)
				for k, v := range about[key].All() {
					one.Set(k, v)
				}
				for k, v := range result.All() {
					one.Set(k, v)
				}
				listed = append(listed, one)
			}
			ranked := dayresults.Ranking(listed)
			var bought, best, worst any
			if name == daykind.Start && results.Len() > 0 {
				bought = len(ranked)
			}
			if len(ranked) > 0 {
				best = ranked[0]
			}
			if len(ranked) > 1 {
				worst = ranked[len(ranked)-1]
			}
			twin.Set("tested_by", results.Len()).Set("bought_after", bought).Set("best", best).Set("worst", worst).
				Set("notes", objects(notes[twin.Text("day")]))
		}
	}
	return found.Set("notes", objects(notes[day.String()])), nil
}

// DayNotes are what was written of days.
func (s *Service) DayNotes(q daynotes.Query) (*pyjson.Object, error) { return s.Notes.Read(q) }

// NoteAsked is a note to write.
type NoteAsked struct {
	daynotes.Note
	Asset string
}

// AddNote writes a note of a session that is kept and is not of the lock box.
func (s *Service) AddNote(ctx context.Context, q NoteAsked) (*pyjson.Object, error) {
	config, found, err := s.current()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, q.Asset)
	if err != nil {
		return nil, err
	}
	if q.Window == "" {
		q.Window = "day"
	}
	windowNames := names(found.windows)
	if !slices.Contains(windowNames, q.Window) {
		return nil, refuse.Invalidf("window is one of %s", strings.Join(windowNames, ", "))
	}
	rows, err := s.rows(ctx, config, found, asset, windowNames[0], nil)
	if err != nil {
		return nil, err
	}
	day := q.Day.String()
	if byDay(rows)[day] == nil {
		return nil, noSessionOn(day)
	}
	if s.lockbox().holds(day) {
		return nil, refuse.NotPossiblef("A day of the lock box is never noted: its results are kept for a candidate's last check")
	}
	if daynotes.IsAbout(q.About) {
		followed, err := s.followed(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := theStrategy(followed, q.About); err != nil {
			return nil, err
		}
	}
	return s.Notes.Add(q.Note)
}
