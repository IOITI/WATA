package marketdays

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

var (
	viewNames      = []string{"shape", "size", "gap", "before", "early_size", "early_shape", "release", "release_kind"}
	releaseFilters = []string{"all", "with", "without"}
)

const earlyCut = 60

func prefixed(prefix string, names []string) []string {
	found := make([]string, len(names))
	for i, name := range names {
		found[i] = prefix + name
	}
	return found
}

func columnsOf(by string, kinds []string) []string {
	switch by {
	case "shape":
		return daykind.Shapes
	case "size":
		return daykind.Sizes
	case "gap":
		return daykind.Gaps
	case "before":
		return prefixed("after_", daykind.Sizes)
	case "early_size":
		return prefixed("looked_", daykind.Sizes)
	case "early_shape":
		return prefixed("looked_", daykind.Shapes)
	case "release":
		return []string{"with_release", "without_release"}
	}
	return append([]string{"no_release"}, kinds...)
}

func labelOf(row *pyjson.Object, by string) string {
	kind, is := row.Get("type").(*pyjson.Object)
	if !is {
		return ""
	}
	switch by {
	case "shape":
		return kind.Text("shape")
	case "size":
		return kind.Text("size")
	case "gap":
		return row.In("context").Text("gap")
	}
	if size := row.In("before").Text("size"); size != "" {
		return "after_" + size
	}
	return ""
}

func (s *Service) releasesOf(day pytime.Date) []market.Release {
	if s.News == nil {
		return nil
	}
	return s.News.On(day)
}

func (s *Service) releases(day string) []*pyjson.Object {
	found := []*pyjson.Object{}
	date, err := pytime.ParseDate(day)
	if err != nil {
		return found
	}
	for _, event := range s.releasesOf(date) {
		found = append(found, pyjson.Obj("event", event.Kind, "time_new_york", event.NewYork, "at", daykind.UTCISO(event.Moment)))
	}
	return found
}

func releaseKinds(asked []string) ([]string, error) {
	if len(asked) == 0 {
		return market.DefaultKinds, nil
	}
	if slices.ContainsFunc(asked, func(kind string) bool { return !slices.Contains(market.Kinds, kind) }) {
		return nil, refuse.Invalidf("Releases are among %s", strings.Join(market.Kinds, ", "))
	}
	var found []string
	for _, kind := range market.Kinds {
		if slices.Contains(asked, kind) {
			found = append(found, kind)
		}
	}
	return found, nil
}

// released is what a day is by its releases, for the kinds chosen, and where each falls of a window; the window is
// empty when start is after end.
type released struct {
	release, kind any
	places        *pyjson.Object
}

func (s *Service) releaseOf(day pytime.Date, kinds []string, start, end float64, window bool) released {
	found := released{places: &pyjson.Object{}}
	if s.News == nil {
		return found
	}
	events := s.News.On(day)
	for _, event := range events {
		var place any
		switch {
		case !window:
		case event.Moment < start:
			place = "before"
		case event.Moment >= end:
			place = "after"
		default:
			place = "inside"
		}
		found.places.Set(event.Kind, place)
	}
	for _, kind := range kinds {
		if slices.ContainsFunc(events, func(e market.Release) bool { return e.Kind == kind }) {
			found.release, found.kind = "with", kind
			return found
		}
	}
	for _, kind := range kinds {
		since, one := s.News.KnownFrom([]string{kind})
		until, other := s.News.KnownUntil([]string{kind})
		if !one || !other || day.Before(since) || until.Before(day) {
			return found
		}
	}
	found.release, found.kind = "without", "no_release"
	return found
}

// lookSaid is what a day looked like after the most of its first minutes that could be told.
func lookSaid(looks map[int]map[string]*pyjson.Object, day string) *pyjson.Object {
	for _, minutes := range slices.Backward(daykind.EarlyMinutes) {
		if look := looks[minutes][day]; look != nil {
			return pyjson.Obj("minutes", minutes, "shape", look.Get("shape"), "size", look.Get("size"),
				"direction", look.Get("direction"))
		}
	}
	return nil
}

func (s *Service) matrix(rows []dayresults.Row, labels map[string]string, columns []string, minimum int, seed string,
) *pyjson.Object {
	said := []any{}
	for _, row := range rows {
		results := &pyjson.Object{}
		for _, one := range row.Results {
			results.Set(one.Day, one.Value)
		}
		said = append(said, pyjson.Obj("configuration", row.Configuration, "name", row.Name, "results", results))
	}
	of := &pyjson.Object{}
	for day, label := range labels {
		of.Set(day, label)
	}
	sum := sha256.Sum256(pyjson.MustMarshal([]any{said, of, columns, minimum, seed}, pyjson.Style{SortKeys: true}))
	key := hex.EncodeToString(sum[:])
	if known, is := read(s, &s.matrices, key); is {
		return known
	}
	found := dayresults.Matrix(rows, labels, columns, minimum, seed)
	keep(s, &s.matrices, key, found)
	return found
}

func (s *Service) assets(ctx context.Context, config *pyjson.Object) ([]*pyjson.Object, error) {
	found := []*pyjson.Object{}
	for _, asset := range Tracked(config) {
		described, err := s.Reader.Described(ctx, asset)
		if err != nil {
			return nil, err
		}
		sessions, err := s.sessionsOf(asset)
		if err != nil {
			return nil, err
		}
		days := slices.Sorted(sessions.Keys())
		var description, first, last any = asset.Ref(), nil, nil
		if described != nil && pyjson.Truthy(described.Description) {
			description = described.Description
		}
		if len(days) > 0 {
			first, last = days[0], days[len(days)-1]
		}
		s.mu.Lock()
		pending := s.pending[asset.Ref()]
		s.mu.Unlock()
		found = append(found, pyjson.Obj("ref", asset.Ref(), "provider", asset.Provider, "key", asset.Key,
			"description", description, "bars", described != nil, "sessions", len(days), "first", first, "last", last,
			"pending", pending))
	}
	return found, nil
}

func text(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func firstDay(rows []*pyjson.Object) (first, last any) {
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0].Get("day"), rows[len(rows)-1].Get("day")
}

func omitting(o *pyjson.Object, keys ...string) *pyjson.Object {
	found := &pyjson.Object{}
	for key, value := range o.All() {
		if !slices.Contains(keys, key) {
			found.Set(key, value)
		}
	}
	return found
}

// Asked is what the overview is asked. The zero value asks for every session of the first index by its shape.
type Asked struct {
	First, Last                 *pytime.Date
	Asset, Window, By, Releases string
	Configurations, Shapes      []string
	Sizes, ReleaseKinds         []string
	WithoutRules                bool
}

// Overview is the period asked, session by session, and each configuration's results by the kind of day.
func (s *Service) Overview(ctx context.Context, q Asked) (*pyjson.Object, error) {
	by, releases := q.By, q.Releases
	if by == "" {
		by = "shape"
	}
	if releases == "" {
		releases = "all"
	}
	if !slices.Contains(viewNames, by) {
		return nil, refuse.Invalidf("by is one of %s", strings.Join(viewNames, ", "))
	}
	if !slices.Contains(releaseFilters, releases) {
		return nil, refuse.Invalidf("releases is one of %s", strings.Join(releaseFilters, ", "))
	}
	kinds, err := releaseKinds(q.ReleaseKinds)
	if err != nil {
		return nil, err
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
	if q.First != nil && q.Last != nil && q.Last.Before(*q.First) {
		return nil, refuse.Invalidf("The period ends before it starts")
	}
	within := []*pyjson.Object{}
	for _, row := range rows {
		if (q.First == nil || dayText(row) >= q.First.String()) && (q.Last == nil || dayText(row) <= q.Last.String()) {
			within = append(within, row)
		}
	}
	candidates, err := s.candidates(ctx)
	if err != nil {
		return nil, err
	}
	taken := picked(candidates, q.Configurations)
	liveRules := s.ruleRows()
	listed := []*pyjson.Object{}
	if !q.WithoutRules {
		listed = append(listed, liveRules...)
	}
	listed = append(listed, taken...)
	t := trading{found.windows, found.digest(), hours.Timezone(config)}
	results, err := s.resultsBy(ctx, listed, t, false)
	if err != nil {
		return nil, err
	}
	held := s.lockbox()
	a, err := s.analysis(ctx, config, found, asset, chosen.Name)
	if err != nil {
		return nil, err
	}
	sessions := []*pyjson.Object{}
	labels := map[string]string{}
	perConfiguration := map[any][]dayresults.DayValue{}
	early := by == "early_size" || by == "early_shape"
	for _, row := range within {
		day := dayText(row)
		date, err := pytime.ParseDate(day)
		if err != nil {
			return nil, err
		}
		features, context, kind := row.In("features"), row.In("context"), row.In("type")
		locked := held.holds(day)
		ofDay, later := &pyjson.Object{}, map[any]*pyjson.Object{}
		if !locked {
			for _, candidate := range listed {
				id := candidate.Get("id")
				result := resultOf(results[id], day, chosen.Name)
				if result == nil {
					continue
				}
				ofDay.Set(pytext.Str(id), pyjson.Obj("percent", result.Get("percent"), "trades", result.Get("trades"),
					"wins", result.Get("wins"), "partial", result.Get("partial")))
				later[id] = result.In("after").In("60")
			}
		}
		_, earlyClose, _ := s.usDay(date)
		start, end, window, err := chosen.Bounds(date, earlyClose)
		if err != nil {
			return nil, err
		}
		of := s.releaseOf(date, kinds, start, end, window)
		shown := (len(q.Shapes) == 0 || slices.Contains(q.Shapes, kind.Text("shape"))) &&
			(len(q.Sizes) == 0 || slices.Contains(q.Sizes, kind.Text("size"))) &&
			(releases == "all" || of.release == releases)
		var label string
		switch {
		case early:
			key := "shape"
			if by == "early_size" {
				key = "size"
			}
			if found := a.looks[earlyCut][day].Text(key); found != "" {
				label = "looked_" + found
			}
		case by == "release":
			if of.release != nil {
				label = pytext.Str(of.release) + "_release"
			}
		case by == "release_kind":
			label, _ = of.kind.(string)
		default:
			label = labelOf(row, by)
		}
		typed := row.Get("status") == daykind.Typed
		if typed && shown && row.Get("us") != daykind.USClosed {
			if label != "" {
				labels[day] = label
			}
			for _, candidate := range listed {
				id := candidate.Get("id")
				counted, there := ofDay.Get(pytext.Str(id)).(*pyjson.Object)
				if there && early {
					counted = later[id]
				}
				if counted != nil && counted.Len() > 0 {
					value, _ := pyjson.Real(counted.Get("percent"))
					perConfiguration[id] = append(perConfiguration[id], dayresults.DayValue{Day: day, Value: value})
				}
			}
		}
		var said any
		if typed {
			said = text(label)
		}
		events := []any{}
		for _, event := range s.releasesOf(date) {
			events = append(events, event.Kind)
		}
		best := []*pyjson.Object{}
		for _, candidate := range taken {
			if of, there := ofDay.Get(pytext.Str(candidate.Get("id"))).(*pyjson.Object); there {
				one := pyjson.Obj("configuration", candidate.Get("id"))
				for key, value := range of.All() {
					one.Set(key, value)
				}
				best = append(best, one)
			}
		}
		var look, bestSaid any
		if found := lookSaid(a.looks, day); found != nil {
			look = found
		}
		if found := dayresults.BestOf(best); found != nil {
			bestSaid = found
		}
		sessions = append(sessions, pyjson.Obj("day", day, "weekday", row.Get("weekday"), "us", row.Get("us"),
			"us_name", row.Get("us_name"), "status", row.Get("status"), "shape", kind.Get("shape"),
			"direction", kind.Get("direction"), "size", kind.Get("size"), "gap", context.Get("gap"),
			"before", row.In("before").Get("size"), "label", said, "matches", typed && shown,
			"borrowed", pyjson.Truthy(context.Get("borrowed")), "lockbox", locked,
			"range_percent", features.Get("range_percent"), "relative_range", context.Get("relative_range"),
			"change_percent", features.Get("change_percent"), "releases", events, "release", of.release,
			"release_places", of.places, "look", look, "results", ofDay, "best", bestSaid))
	}
	columns := columnsOf(by, kinds)
	table := []dayresults.Row{}
	for _, candidate := range listed {
		table = append(table, dayresults.Row{Configuration: candidate.Get("id"), Name: candidate.Get("name"),
			Results: perConfiguration[candidate.Get("id")]})
	}
	seed := asset.Ref() + ":" + chosen.Name + ":" + by
	if by == "release_kind" {
		seed += ":" + strings.Join(kinds, ",")
	}
	matrix := s.matrix(table, labels, columns, found.minimumDays, seed)
	assets, err := s.assets(ctx, config)
	if err != nil {
		return nil, err
	}
	configurations := []*pyjson.Object{}
	for _, candidate := range candidates {
		configurations = append(configurations, omitting(candidate, mappedKeys...))
	}
	ids, rulesSaid := []any{}, []*pyjson.Object{}
	for _, candidate := range taken {
		ids = append(ids, candidate.Get("id"))
	}
	for _, row := range liveRules {
		rulesSaid = append(rulesSaid, omitting(row, "since"))
	}
	outside := &pyjson.Object{}
	for _, candidate := range listed {
		var n any = 0
		if of := results[candidate.Get("id")]; of.Has("outside") {
			n = of.Get("outside")
		}
		outside.Set(pytext.Str(candidate.Get("id")), n)
	}
	var lockbox any
	if held != nil {
		lockbox = pyjson.Obj("from", held.from, "to", text(held.to))
	}
	from, to := firstDay(within)
	first, last := firstDay(rows)
	return pyjson.Obj("asset", asset.Ref(), "assets", assets, "window", chosen.Name, "windows", windowsSaid(found.windows),
		"by", by, "views", viewNames, "early_cut", earlyCut, "releases", releases, "release_kinds", kinds,
		"release_kinds_known", market.Kinds, "market_timezone", found.windows[0].Timezone, "trading_timezone", t.zone,
		"from", from, "to", to, "first", first, "last", last, "sessions", sessions, "configurations", configurations,
		"picked", ids, "rules", rulesSaid, "real", !q.WithoutRules, "outside", outside, "matrix", matrix,
		"frequencies", daykind.Frequencies(within),
		"settings", pyjson.Obj("revision", found.revision, "changed_at", found.changedAt,
			"minimum_days", found.minimumDays, "custom_windows", found.customWindows,
			"thresholds_changed", slices.Sorted(found.overrides.Keys())),
		"lockbox", lockbox, "backtests", s.Runs != nil && s.Configurations != nil), nil
}
