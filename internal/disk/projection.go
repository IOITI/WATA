package disk

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Where the disk goes: each kind's bytes, and the free space, at future days under given retentions.
//
// Each kind grows at its pace: the slope of its bytes over the samples kept (from 3 days on); before that, for the monthly
// partitions, the newest month's bytes over its days, and for the days kept as files, their bytes over the days they span.
// Then, by its model: whole monthly partitions are dropped once their month began before M months before the current one;
// what is older than D days is removed; a cap bounds; the Sunday dumps hold the bars, and grow with them; the rest keeps
// its pace. A retention of 0 keeps everything. What a kind's pace is not known for stays as it is.

// retentions are those a projection may change, what each is when nothing says, and what may be asked.
var retentions = []struct {
	name                string
	otherwise, low, top int64
}{
	{"saxo_retention_months", 0, 0, 120},
	{"capital_retention_months", 0, 0, 120},
	{"capital_day_files_days", 0, 0, 3650},
	{"dukascopy_retain_days", 0, 0, 3650},
	{"signal_cache_mb", 1024, 64, 8192},
	{"research_keep_days", 30, 1, 365},
	{"ta_monitoring_days", 7, 1, 30},
}

// Retentions names each by what it bounds; 0 keeps everything.
type Retentions map[string]int64

// Object is them as the console reads them.
func (r Retentions) Object() *pyjson.Object {
	said := &pyjson.Object{}
	for _, one := range retentions {
		if value, is := r[one.name]; is {
			said.Set(one.name, value)
		}
	}
	return said
}

// Default is what a retention is when nothing says.
func Default(name string) int64 {
	for _, one := range retentions {
		if one.name == name {
			return one.otherwise
		}
	}
	return 0
}

// Bounds are the least and the most of each retention, as the console reads them.
func Bounds() *pyjson.Object {
	said := &pyjson.Object{}
	for _, one := range retentions {
		said.Set(one.name, []any{one.low, one.top})
	}
	return said
}

// CheckedRetentions are those to project with: those asked, within their bounds, over the current ones.
func CheckedRetentions(asked *pyjson.Object, current Retentions) (Retentions, error) {
	found := Retentions{}
	for _, one := range retentions {
		found[one.name] = one.otherwise
		if value, is := current[one.name]; is {
			found[one.name] = value
		}
	}
	for name, value := range asked.All() {
		at := slices.IndexFunc(retentions, func(one struct {
			name                string
			otherwise, low, top int64
		}) bool {
			return one.name == name
		})
		if at < 0 {
			return nil, fmt.Errorf("No retention named %s", name)
		}
		n, is := pyjson.Whole(value)
		if !is {
			return nil, fmt.Errorf("%s must be a whole number", name)
		}
		if n < retentions[at].low || n > retentions[at].top {
			return nil, fmt.Errorf("%s must be between %d and %d", name, retentions[at].low, retentions[at].top)
		}
		found[name] = n
	}
	return found, nil
}

// Horizons are the days ahead a projection says unless others are asked.
var Horizons = []int{30, 90, 180, 365}

// MaxHorizonDays is the farthest a horizon may be.
const MaxHorizonDays = 730

const (
	lookDays  = 1825  // how far the levels are looked for
	leastDays = 3     // the samples' pace is believed from this span on
	monthDays = 30.44 // the days of a month, on average
)

// Where a kind's pace was read from.
const (
	fromSamples    = "samples"
	fromPartitions = "partitions"
	fromDaysHeld   = "days held"
)

func monthStart(day pytime.Date, months int) pytime.Date {
	year, month, _ := day.Parts()
	return pytime.NewDate(year, month+time.Month(months), 1)
}

// keptDays is how many calendar days a retention keeps at a day; false when it keeps everything.
func keptDays(model Model, value int64, day pytime.Date) (int, bool) {
	switch {
	case value <= 0:
		return 0, false
	case model == Months:
		return day.Sub(monthStart(day, -int(value))) + 1, true
	}
	return int(value), true
}

// partitionPace is a partitioned kind's bytes a day from its newest months: the larger of the current and the last one.
func partitionPace(latest *pyjson.Object, kind string, sizes map[string]int64, today pytime.Date) (float64, bool) {
	byMonth := map[string]int64{}
	for name, value := range latest.In("partitions").In(partitioned[kind]).All() {
		if month, is := PartitionMonth(name); is {
			byMonth[month], _ = bytesOf(value)
		}
	}
	var paces []float64
	_, _, dayOfMonth := today.Parts()
	current := monthStart(today, 0)
	if written := byMonth[current.String()[:7]]; written != 0 && dayOfMonth >= leastDays {
		paces = append(paces, float64(written)/float64(dayOfMonth))
	}
	previous := monthStart(today, -1)
	if written := byMonth[previous.String()[:7]]; written != 0 {
		paces = append(paces, float64(written)/float64(current.Sub(previous)))
	}
	if len(paces) == 0 {
		return 0, false
	}
	var table int64
	for _, n := range byMonth {
		table += n
	}
	bytes := sizes[kind]
	if bytes == 0 {
		bytes = table
	}
	// The tables beside the bars (coverage, volume) grow with them.
	scale := 1.0
	if table != 0 {
		scale = float64(bytes) / float64(table)
	}
	return float64(slices.Max(paces) * scale), true
}

// daysHeld is the calendar days that the files of a kind kept by days span, first to last.
func daysHeld(latest *pyjson.Object, kind string) (int, bool) {
	held := latest.In("day_files").In(kind)
	var ends [2]pytime.Date
	for i, key := range []string{"first", "last"} {
		text, is := held.Get(key).(string)
		if !is {
			return 0, false
		}
		day, err := pytime.ParseDate(text)
		if err != nil {
			return 0, false
		}
		ends[i] = day
	}
	return ends[1].Sub(ends[0]) + 1, true
}

// Pace is a kind's bytes a day and where it was read from.
type Pace struct {
	PerDay float64
	From   string // "" while the pace is not known
}

// Known says whether there is a pace at all.
func (p Pace) Known() bool { return p.From != "" }

// Paces is each kind's pace, from the samples kept, or from what the newest one holds.
func Paces(samples []Kept, latest *pyjson.Object, today pytime.Date) map[string]Pace {
	series := map[string][]Point{}
	for _, one := range samples {
		for kind, n := range Sizes(one.Sample) {
			series[kind] = append(series[kind], Point{one.At, float64(n)})
		}
	}
	sizes := Sizes(latest)
	found := map[string]Pace{}
	for _, kind := range Kinds {
		var pace Pace
		if perDay, known := PerDay(series[kind.ID], leastDays); known {
			pace = Pace{perDay, fromSamples}
		}
		if _, is := partitioned[kind.ID]; is && !pace.Known() {
			if perDay, known := partitionPace(latest, kind.ID, sizes, today); known {
				pace = Pace{perDay, fromPartitions}
			}
		}
		if kind.Model == Days && !pace.Known() {
			if held, is := daysHeld(latest, kind.ID); is && held != 0 && sizes[kind.ID] != 0 {
				pace = Pace{float64(sizes[kind.ID]) / float64(held), fromDaysHeld}
			}
		}
		found[kind.ID] = pace
	}
	return found
}

// growth is one kind's bytes at a future day.
type growth struct {
	kind   Kind
	now    float64
	pace   float64 // growth only: a kind that shrank over the samples is not taken to keep shrinking
	perDay float64
	known  bool
	value  *int64 // its retention
	cap    *float64
}

func growthOf(kind Kind, now int64, pace Pace, set Retentions, latest *pyjson.Object) *growth {
	g := &growth{kind: kind, now: float64(now), known: pace.Known()}
	if value, is := set[kind.Knob]; is && kind.Knob != "" {
		g.value = &value
	}
	g.pace = max(pace.PerDay, 0)
	g.perDay = g.pace
	switch {
	case kind.Model == Cap && kind.ID == "wata_logs":
		top := float64(max(LogCap(latest), now))
		g.cap = &top
	case kind.Model == Cap && g.value != nil && *g.value != 0:
		top := float64(*g.value * 1024 * 1024)
		g.cap = &top
	case kind.Model == Days:
		if held, is := daysHeld(latest, kind.ID); is && held != 0 && now != 0 {
			g.perDay = float64(now) / float64(held)
		}
	}
	return g
}

func (g *growth) at(days int, day pytime.Date) float64 {
	if days <= 0 || !g.known {
		return g.now
	}
	grown := g.now + float64(g.pace*float64(days))
	if g.cap != nil {
		return min(grown, *g.cap)
	}
	if (g.kind.Model == Months || g.kind.Model == Days) && g.value != nil && g.perDay > 0 {
		if window, is := keptDays(g.kind.Model, *g.value, day); is {
			return min(grown, float64(g.perDay*float64(window)))
		}
	}
	return grown
}

// steady is what it settles at, the least and the most over a month for monthly partitions; nil when it grows.
func (g *growth) steady() any {
	if g.cap != nil {
		return []any{pynum.RoundInt(*g.cap), pynum.RoundInt(*g.cap)}
	}
	if !g.known || g.value == nil || *g.value == 0 || g.perDay <= 0 {
		return nil
	}
	value := float64(*g.value)
	switch g.kind.Model {
	case Months:
		return []any{
			pynum.RoundInt(float64(g.perDay*value) * monthDays),
			pynum.RoundInt(float64(g.perDay*float64(*g.value+1)) * monthDays),
		}
	case Days:
		return []any{pynum.RoundInt(g.perDay * value), pynum.RoundInt(g.perDay * value)}
	}
	return nil
}

// fullDumps says how many dumps hold the bars, and the newest one's bytes.
func fullDumps(latest *pyjson.Object) (count int, newest int64) {
	name := ""
	for _, one := range latest.List("dumps") {
		dump, _ := one.(*pyjson.Object)
		if !pyjson.Truthy(dump.Get("full")) {
			continue
		}
		if file := pytext.Str(dump.Get("file")); count == 0 || file > name {
			name = file
			newest, _ = bytesOf(dump.Get("bytes"))
		}
		count++
	}
	return count, newest
}

// Project is the projection of the newest of the samples, oldest first: each kind and family now and at each horizon, the
// free space day by day up to the farthest, and the days until each level. today is the day of the newest sample when nil.
func Project(samples []Kept, set Retentions, levels Thresholds, horizons []int, today *pytime.Date) (*pyjson.Object, error) {
	if len(samples) == 0 {
		return nil, errors.New("No sample of the disk yet")
	}
	latest := samples[len(samples)-1].Sample
	first := pytime.DateOf(samples[len(samples)-1].At)
	if today != nil {
		first = *today
	}
	holding := HoldingWATA(latest)
	total, _ := bytesOf(holding.Get("total"))
	available, _ := bytesOf(holding.Get("available"))
	sizes := Sizes(latest)
	paces := Paces(samples, latest, first)
	models := make([]*growth, len(Kinds))
	index := map[string]int{}
	for i, kind := range Kinds {
		models[i], index[kind.ID] = growthOf(kind, sizes[kind.ID], paces[kind.ID], set, latest), i
	}
	fullCount, newestFull := fullDumps(latest)
	barsNow := sizes["saxo_bars"] + sizes["capital_bars"]

	// kindsAt is each kind's bytes some days ahead, in the order of Kinds.
	kindsAt := func(days int) []float64 {
		day := first.Add(days)
		found := make([]float64, len(models))
		for i, model := range models {
			found[i] = model.at(days, day)
		}
		if fullCount != 0 && barsNow != 0 && days > 0 {
			// Each Sunday dump holds the bars as they are then.
			bars := found[index["saxo_bars"]] + found[index["capital_bars"]]
			each := float64(int64(fullCount)*newestFull) / float64(barsNow)
			found[index["backups"]] = max(0, models[index["backups"]].now+float64(each*(bars-float64(barsNow))))
		}
		return found
	}
	freeAt := func(found []float64) float64 {
		var grown pynum.Accumulator
		for i, model := range models {
			grown.Add(found[i] - model.now)
		}
		return float64(available) - grown.Sum()
	}
	dayOf := func(days int) string { return first.Add(days).String() }

	farthest := min(slices.Max(horizons), MaxHorizonDays)
	series := []any{}
	var warning, critical *int
	for days := 0; days <= lookDays; days++ {
		found := kindsAt(days)
		free := freeAt(found)
		percent := 0.0
		if total != 0 {
			percent = float64(free/float64(total)) * 100
		}
		if warning == nil && percent < levels.WarningFree.Float() {
			warning = &days
		}
		if critical == nil && percent < levels.CriticalFree.Float() {
			reached := days
			critical = &reached
		}
		switch {
		case days <= farthest:
			byFamily := map[string]float64{}
			for i, kind := range Kinds {
				byFamily[kind.Family] += found[i]
			}
			families := &pyjson.Object{}
			for _, family := range Families {
				families.Set(family, pynum.RoundInt(byFamily[family]))
			}
			series = append(series, pyjson.Obj("days", days, "date", dayOf(days), "available", pynum.RoundInt(free),
				"free_percent", pynum.Round(percent, 2), "families", families))
		}
		if days > farthest && warning != nil && critical != nil {
			break
		}
	}

	kinds := []any{}
	for i, kind := range Kinds {
		var now, perDay, from, retention any
		if n, is := sizes[kind.ID]; is {
			now = n
		}
		if pace := paces[kind.ID]; pace.Known() {
			perDay, from = pynum.RoundInt(pace.PerDay), pace.From
		}
		if models[i].value != nil {
			retention = *models[i].value
		}
		kinds = append(kinds, pyjson.Obj("id", kind.ID, "now", now, "per_day", perDay, "pace_from", from,
			"retention", retention, "steady", models[i].steady()))
	}
	ahead := []any{}
	for _, days := range horizons {
		found := kindsAt(days)
		free := freeAt(found)
		var percent any
		if total != 0 {
			percent = pynum.Round(float64(free/float64(total))*100, 2)
		}
		by := &pyjson.Object{}
		for i, kind := range Kinds {
			by.Set(kind.ID, pynum.RoundInt(found[i]))
		}
		ahead = append(ahead, pyjson.Obj("days", days, "date", dayOf(days), "available", pynum.RoundInt(free),
			"free_percent", percent, "kinds", by))
	}

	return pyjson.Obj(
		"at", latest.Get("at"), "today", first.String(), "total", total, "available", available,
		"retentions", set.Object(),
		"thresholds", pyjson.Obj("warning_free_percent", levels.WarningFree, "critical_free_percent", levels.CriticalFree),
		"kinds", kinds, "horizons", ahead, "series", series,
		"days_to_warning", pyjson.OrNull(warning), "days_to_critical", pyjson.OrNull(critical), "look_days", lookDays,
	), nil
}
