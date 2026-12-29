package tools

// The day map, for Claude and the AI agent: a session's kind with every backtest configuration's result on it, best
// first, and what each day risked on its way; every configuration on one kind of day, with whether choosing by that kind
// held on later sessions; the sessions like one with their best and worst; the notes kept on the days, which
// day_map_note adds to; and what those notes say recurs for one strategy. Only the notes are stored: the results are the runs' own, worked out again as runs are made.
//
// Nothing here says a configuration fits a kind of day: a table by kind is a selection like any other, and its answer
// says on how many sessions it rests and whether it held on the later ones.

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// MarketDays are the Market days as the tools use them: read, and a note kept. Never the page's thresholds, which the
// operator alone saves, nor its computing of sessions again.
type MarketDays interface {
	Overview(ctx context.Context, q marketdays.Asked) (*pyjson.Object, error)
	Day(ctx context.Context, q marketdays.DayAsked) (*pyjson.Object, error)
	Alike(ctx context.Context, q marketdays.AlikeAsked) (*pyjson.Object, error)
	Today(ctx context.Context, asset string) (*pyjson.Object, error)
	ByKind(ctx context.Context, q marketdays.KindAsked) (*pyjson.Object, error)
	Similar(ctx context.Context, day pytime.Date, asset, window string) (*pyjson.Object, error)
	DayNotes(q daynotes.Query) (*pyjson.Object, error)
	AddNote(ctx context.Context, q marketdays.NoteAsked) (*pyjson.Object, error)
	Causes(ctx context.Context, q marketdays.CausesAsked) (*pyjson.Object, error)
	Cause(ctx context.Context, q marketdays.CausesAsked, cause string) (*pyjson.Object, error)
	StrategyName(ctx context.Context, strategy string) (string, error)
}

const (
	// The configurations a day or a kind lists at most: the best half and the worst half of this many.
	mostListed = 40
	// A page of notes stops at this many characters, whatever their length: under what a tool may answer. A day's own
	// answer gives the newest of its notes within its share of that, part notes the others.
	notesChars    = 26_000
	dayNotesChars = 7_000
	// A twin names its newest notes, by their causes.
	twinNotes = 10
)

var dayMapParts = []string{"day", "kind", "similar", "notes", "causes"}

func marketUnavailable() error {
	return refuse.NotPossiblef("The market days are not available on this admin")
}

func noSession(day pytime.Date) error {
	return refuse.NotPossiblef("No session of the index on %s: a weekend, or a day it has no bar of", day.String())
}

// ofNoSession says whether the market days found no session of the index on that day.
func ofNoSession(err error, day pytime.Date) bool {
	refused, is := errors.AsType[*refuse.Error](err)
	return is && refused.Said == "No session of the index on "+day.String()
}

// present is an entry without None, False or what is empty; a figure of 0 is said.
func present(entry *pyjson.Object) *pyjson.Object {
	said := &pyjson.Object{}
	for key, value := range entry.All() {
		if !void(value) {
			said.Set(key, value)
		}
	}
	return said
}

func void(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case bool:
		return !value
	case *pyjson.Object:
		return value == nil || value.Len() == 0
	}
	held := reflect.ValueOf(value)
	switch held.Kind() {
	case reflect.Slice:
		return held.Len() == 0
	case reflect.Pointer:
		return held.IsNil()
	}
	return false
}

// cut is at most the best and the worst halves of mostListed, and how many were left out between them.
func cut(entries []*pyjson.Object) ([]*pyjson.Object, int) {
	if len(entries) <= mostListed {
		return entries, 0
	}
	half := mostListed / 2
	return append(slices.Clip(entries[:half]), entries[len(entries)-half:]...), len(entries) - mostListed
}

// restsOn adds what a configuration's results rest on when it is not the recorded turbos and the map's own index: a brief
// may refuse both.
func restsOn(said, entry *pyjson.Object, asset any) *pyjson.Object {
	var turbos, barsOf any
	if pyjson.Truthy(entry.Get("modelled")) {
		turbos = "modelled"
	}
	if chart := entry.Get("chart"); pyjson.Truthy(chart) && pyjson.Truthy(asset) && !pyjson.Equal(chart, asset) {
		barsOf = chart
	}
	return said.Set("turbos", turbos).Set("bars_of", barsOf)
}

// renamed is the fields of an entry, its configuration said as its id.
func renamed(entry *pyjson.Object, fields ...string) *pyjson.Object {
	return extend(pyjson.Obj("id", entry.Get("configuration")), picked(entry, fields))
}

func mapResult(entry *pyjson.Object, asset any) *pyjson.Object {
	return present(restsOn(renamed(entry, "name", "run", "experiment", "rank", "percent", "trades", "wins", "lowest",
		"lowest_within", "drawdown", "losing_streak", "best_trade", "without_best", "one_trade", "to_cap", "best", "worst", "tied",
		"partial", "stale"), entry, asset))
}

func noteLine(note *pyjson.Object) *pyjson.Object {
	return present(picked(note, []string{"id", "at", "by", "day", "window", "causes", "text", "runs", "experiment", "task", "about", "answers"}))
}

// fitting are the first of the notes that hold in room characters, one at least.
func fitting(notes []*pyjson.Object, room int) []any {
	listed := []any{}
	for _, note := range notes {
		said := noteLine(note)
		room -= utf8.RuneCount(pyjson.MustMarshal(said, pyjson.Style{Compact: true, Unicode: true})) + 1
		if len(listed) > 0 && room < 0 {
			break
		}
		listed = append(listed, said)
	}
	return listed
}

// notesPage is a page of notes, held to its size: what is left of it is the next page's.
func notesPage(found *pyjson.Object) *pyjson.Object {
	listed := fitting(objectsOf(found.Get("notes")), notesChars)
	offset, _ := pyjson.Number(found.Get("offset"))
	total, _ := pyjson.Number(found.Get("total"))
	var next any
	if following := int(offset) + len(listed); following < int(total) {
		next = following
	}
	return found.Clone().Set("notes", listed).Set("next_offset", next)
}

// notesOfDay adds a day's newest notes, in the order written, with how many there are when some are left out.
func notesOfDay(said *pyjson.Object, notes []*pyjson.Object, total int) *pyjson.Object {
	backwards := slices.Clone(notes)
	slices.Reverse(backwards)
	newest := fitting(backwards, dayNotesChars)
	slices.Reverse(newest)
	var all any
	if len(newest) < total {
		all = total
	}
	return said.Set("notes", newest).Set("notes_total", all)
}

// newestNotes are the last page of a day's notes, and how many it has.
func newestNotes(found MarketDays, day string) ([]*pyjson.Object, int, error) {
	asked := daynotes.Query{Days: []string{day}, Limit: daynotes.MostListed}
	page, err := found.DayNotes(asked)
	if err != nil {
		return nil, 0, err
	}
	total, _ := pyjson.Number(page.Get("total"))
	if page.Get("next_offset") != nil {
		asked.Offset = int(total) - len(objectsOf(page.Get("notes")))
		if page, err = found.DayNotes(asked); err != nil {
			return nil, 0, err
		}
		total, _ = pyjson.Number(page.Get("total"))
	}
	return objectsOf(page.Get("notes")), int(total), nil
}

// windowNamed is the window of a day asked for, else its first; nil for a day without one.
func windowNamed(detail *pyjson.Object, window string) (*pyjson.Object, error) {
	windows := objectsOf(detail.Get("windows"))
	if len(windows) == 0 {
		return nil, refuse.NotPossiblef("No window of %s has figures", pytext.Str(detail.Get("day")))
	}
	for _, each := range windows {
		if each.Get("name") == window {
			return each, nil
		}
	}
	return windows[0], nil
}

func mapDay(detail *pyjson.Object, notes []*pyjson.Object, total int, window string) (*pyjson.Object, error) {
	chosen, err := windowNamed(detail, window)
	if err != nil {
		return nil, err
	}
	features, around, kind := objectOf(chosen.Get("features")), objectOf(chosen.Get("context")), objectOf(chosen.Get("type"))
	ranked := objectsOf(objectOf(detail.Get("ranking")).Get(chosen.Text("name")))
	listed, leftOut := cut(ranked)
	var us any
	if detail.Get("us") != "open" {
		us = detail.Get("us")
	}
	releases := []any{}
	for _, release := range objectsOf(detail.Get("releases")) {
		releases = append(releases, pytext.Str(release.Get("event"))+" "+pytext.Str(release.Get("time_new_york"))+" New York")
	}
	results := []any{}
	for _, entry := range listed {
		results = append(results, mapResult(entry, detail.Get("asset")))
	}
	var left any
	if leftOut > 0 {
		left = leftOut
	}
	answer := pyjson.Obj("day", detail.Get("day"), "weekday", detail.Get("weekday"), "asset", detail.Get("asset"),
		"window", chosen.Get("name"), "us", us, "status", chosen.Get("status"),
		"type", present(picked(kind, []string{"shape", "direction", "size"})),
		"figures", present(picked(features, []string{"range_percent", "change_percent", "efficiency_walk", "gap_percent", "major_turns"})),
		"relative_range", around.Get("relative_range"),
		"known_at_open", present(pyjson.Obj("gap", around.Get("gap"), "session_before", chosen.Get("before"), "releases_scheduled", releases)),
		"lockbox", detail.Get("lockbox"), "tested_by", len(ranked), "results", results, "left_out", left,
		"untested", len(sequence(detail.Get("untested"))))
	notesOfDay(answer, notes, total).Set("earlier", detail.Get("earlier")).Set("later", detail.Get("later"))
	return present(answer), nil
}

func kindRow(row *pyjson.Object, asset any) *pyjson.Object {
	said := renamed(row, "name", "run", "other_runs", "experiment", "stale")
	restsOn(said, row, asset)
	extend(said, picked(row, []string{"n", "mean", "median", "up", "best", "worst", "lowest", "drawdown", "cap_reached", "one_trade"}))
	earlier, later := row.In("earlier"), row.In("later")
	said.Set("earlier", []any{earlier.Get("n"), earlier.Get("mean")}).Set("later", []any{later.Get("n"), later.Get("mean")})
	return present(said)
}

func mapKind(found *pyjson.Object) *pyjson.Object {
	listed, leftOut := cut(objectsOf(found.Get("rows")))
	rows := []any{}
	for _, row := range listed {
		rows = append(rows, kindRow(row, found.Get("asset")))
	}
	var left any
	if leftOut > 0 {
		left = leftOut
	}
	return present(pyjson.Obj("asset", found.Get("asset"), "window", found.Get("window"), "kind", found.Get("kind"),
		"period", present(objectOf(found.Get("period"))), "sessions", found.Get("sessions"),
		"lockbox_sessions", found.Get("lockbox"), "first", found.Get("first"), "last", found.Get("last"),
		"rows", rows, "left_out", left, "check", found.Get("check"),
		"note", "earlier and later are [n, mean] on the sessions check chose on and judged on. A configuration ranked "+
			"first on the earlier sessions that ranks low on the later ones, or a rank correlation near 0, says "+
			"the kind of day does not tell which strategy to use."))
}

// pick is a twin's best or worst configuration.
func pick(entry *pyjson.Object, asset any) any {
	if entry == nil || entry.Len() == 0 {
		return nil
	}
	return present(restsOn(renamed(entry, "name", "run", "experiment", "percent", "trades", "lowest", "drawdown"), entry, asset))
}

func mapTwin(twin *pyjson.Object, asset any) *pyjson.Object {
	notes := objectsOf(twin.Get("notes"))
	listed := []any{}
	for _, note := range notes[max(0, len(notes)-twinNotes):] {
		listed = append(listed, []any{note.Get("id"), note.Get("causes")})
	}
	said := extend(picked(twin, []string{"day", "closeness", "standing", "shares", "differs", "shape", "direction", "size"}),
		pyjson.Obj("other_index", twin.Get("asset"), "lockbox", twin.Get("lockbox"), "tested_by", twin.Get("tested_by"),
			"bought_after", twin.Get("bought_after"), "best", pick(twin.In("best"), asset), "worst", pick(twin.In("worst"), asset),
			"notes", listed))
	return present(said)
}

func mapSimilar(found *pyjson.Object) *pyjson.Object {
	asset := found.Get("asset")
	ways := &pyjson.Object{}
	for way, value := range objectOf(found.Get("twins")).All() {
		entry := objectOf(value)
		twins := []any{}
		for _, twin := range objectsOf(entry.Get("twins")) {
			twins = append(twins, mapTwin(twin, asset))
		}
		var nearest any
		if len(twins) == 0 && pyjson.Truthy(entry.Get("nearest")) {
			nearest = mapTwin(entry.In("nearest"), asset)
		}
		ways.Set(way, present(pyjson.Obj("minutes", entry.Get("minutes"), "known", entry.Get("known"),
			"enough_sessions", entry.Get("enough"), "compared", entry.Get("compared"), "twins", twins, "nearest_not_close", nearest)))
	}
	notes := objectsOf(found.Get("notes"))
	answer := pyjson.Obj("day", found.Get("day"), "asset", asset, "window", found.Get("window"), "lockbox", found.Get("lockbox"),
		"ways", ways)
	notesOfDay(answer, notes, len(notes)).Set("note", "A twin's best and worst are among the configurations that tested it "+
		"(tested_by); by how it started (way start), among those that bought after its minutes (bought_after), of what they "+
		"bought then. notes are [id, causes], read whole with part notes. Five sessions alike are an illustration: count how "+
		"often one configuration is best before saying it suits such days, and test it on sessions that were not looked at.")
	return present(answer)
}

func (r *Research) dayMapTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "day_map", Run: r.dayMap},
		{Name: "day_map_note", Run: r.dayMapNote},
	}
}

func (r *Research) dayMap(ctx context.Context, a *pyjson.Object) (any, error) {
	found := r.MarketDays
	if found == nil {
		return nil, marketUnavailable()
	}
	part := a.Text("part")
	if !slices.Contains(dayMapParts, part) {
		return nil, refuse.NotPossiblef("part is one of %s", strings.Join(dayMapParts, ", "))
	}
	of, asset, window := day(a, "day"), a.Text("asset"), a.Text("window")
	switch part {
	case "notes":
		asked := daynotes.Query{First: day(a, "start_day"), Last: day(a, "end_day"), Offset: int(max(0, min(whole(a, "offset"), 1<<31))),
			Limit: daynotes.MostListed}
		if of != nil {
			asked.First, asked.Last = of, of
		}
		if cause := a.Text("cause"); cause != "" {
			asked.Cause = &cause
		}
		page, err := found.DayNotes(asked)
		if err != nil {
			return nil, err
		}
		return compacted(notesPage(page)), nil
	case "causes":
		return r.causes(ctx, marketdays.CausesAsked{Strategy: a.Text("about"), Asset: asset, First: day(a, "start_day"), Last: day(a, "end_day")}, a.Text("cause"))
	case "kind":
		kinds, err := found.ByKind(ctx, marketdays.KindAsked{Shape: a.Text("shape"), Size: a.Text("size"), Gap: a.Text("gap"),
			Before: a.Text("before"), First: day(a, "start_day"), Last: day(a, "end_day"), Asset: asset, Window: window})
		if err != nil {
			return nil, err
		}
		return compacted(mapKind(kinds)), nil
	}
	if of == nil {
		return nil, refuse.NotPossiblef("part %s needs the day: day=YYYY-MM-DD", part)
	}
	if part == "similar" {
		alike, err := found.Similar(ctx, *of, asset, window)
		if ofNoSession(err, *of) {
			return nil, noSession(*of)
		} else if err != nil {
			return nil, err
		}
		return compacted(mapSimilar(alike)), nil
	}
	detail, err := found.Day(ctx, marketdays.DayAsked{Day: *of, Asset: asset, Mapped: true, WithoutRules: true})
	if ofNoSession(err, *of) {
		return nil, noSession(*of)
	} else if err != nil {
		return nil, err
	}
	notes, total, err := newestNotes(found, of.String())
	if err != nil {
		return nil, err
	}
	answer, err := mapDay(detail, notes, total, window)
	if err != nil {
		return nil, err
	}
	return compacted(answer), nil
}

// noteBy is who a note says it is by.
func noteBy(ctx context.Context) string {
	name := madeVia(ctx)
	if name == "" {
		name = claude
	}
	if strings.HasPrefix(name, "agent:") {
		return name
	}
	return "claude:" + name
}

func (r *Research) dayMapNote(ctx context.Context, a *pyjson.Object) (any, error) {
	if r.MarketDays == nil {
		return nil, marketUnavailable()
	}
	of := *day(a, "day")
	texts := func(key string) []string {
		var found []string
		for _, one := range listOf(a.Get(key)) {
			found = append(found, pytext.Str(one))
		}
		return found
	}
	note, err := r.MarketDays.AddNote(ctx, marketdays.NoteAsked{Note: daynotes.Note{By: noteBy(ctx), Day: of, Window: a.Text("window"),
		Causes: texts("causes"), Text: a.Text("text"), Runs: texts("runs"), Experiment: a.Text("experiment_id"), Task: a.Text("task_id"),
		About: a.Text("about"), Answers: a.Text("answers")}})
	if ofNoSession(err, of) {
		return nil, noSession(of)
	} else if err != nil {
		return nil, err
	}
	return pyjson.Obj("kept", noteLine(note), "next", "day_map part notes reads it back; part day shows it with the day."), nil
}
