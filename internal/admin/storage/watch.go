// Package storage is the console's Disk page: what the server's disk holds by the hourly samples (watadisk), where it
// goes, the level said on Telegram when it turns low and when it is fine again, and the cleanups the page may ask.
package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/disk"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	saidFile  = "said.json"
	tickEvery = 5 * time.Minute // the samples come every hour
	// seriesPoints are those of the 14 days drawn on the page: every sample of 14 days of hours.
	seriesPoints = 14 * 24
	topTables    = 40
	mostHorizons = 8
)

// Watch reads the samples of the disk, as the collector publishes them.
type Watch struct {
	ConfigPath string
	Prices     string // the folder of the prices, where two retentions are set
	State      string // the console's own folder for what was said
	Root       string // the folder of the samples

	Notify  func(ctx context.Context, text string) error // Telegram; nil for none
	Publish func(kind string, data *pyjson.Object)       // the pages; nil for none
	Log     *slog.Logger
	Now     func() time.Time // the clock when nil

	mu     sync.Mutex
	cached [2]int64
	read   []disk.Kept
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return pytime.Now()
}

func (w *Watch) config() *pyjson.Object {
	found, err := jsonfile.Object(w.ConfigPath)
	if err != nil {
		return &pyjson.Object{}
	}
	return found
}

func (w *Watch) latest() *pyjson.Object {
	return disk.ReadLatest(filepath.Join(w.Root, disk.LatestFile))
}

// samples are those kept, read again when their file is another.
func (w *Watch) samples() []disk.Kept {
	path := filepath.Join(w.Root, disk.SamplesFile)
	found, err := os.Stat(path)
	if err != nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if key := [2]int64{found.ModTime().UnixNano(), found.Size()}; key != w.cached {
		w.read, w.cached = disk.ReadSamples(path), key
	}
	return w.read
}

// Judged is how the disk is now, by its newest sample.
func (w *Watch) Judged() disk.Judged {
	return disk.Judge(w.latest(), disk.ThresholdsFrom(w.config()), w.now())
}

var statuses = map[disk.Level]health.Status{
	disk.Fine: health.OK, disk.Warning: health.Warning, disk.Stale: health.Warning, disk.Critical: health.Down,
}

// Health is the disk's line of the health: critical is down.
func (w *Watch) Health(context.Context) (health.Entry, bool) {
	judged := w.Judged()
	status, known := statuses[judged.Level]
	if !known {
		status = health.Unknown
	}
	return health.Entry{ID: "disk", Name: "Disk space", Status: status, Detail: judged.Reason}, true
}

// whole is a whole number as the configuration holds one, and what stands when it holds none.
func whole(value any, otherwise int64) int64 {
	if n, is := pyjson.Whole(value); is {
		return n
	}
	return otherwise
}

// retentions are those set now: in config.json, and beside the prices for those kept there.
func (w *Watch) retentions(config *pyjson.Object) disk.Retentions {
	trade := config.In("trade").In("config")
	kept := func(path ...string) *pyjson.Object {
		found, err := jsonfile.Object(filepath.Join(w.Prices, filepath.Join(path...)))
		if err != nil {
			return nil
		}
		return found
	}
	found := disk.Retentions{}
	for name, from := range map[string]struct {
		in  *pyjson.Object
		key string
	}{
		"saxo_retention_months":    {trade.In("price_recorder"), "retention_months"},
		"capital_retention_months": {trade.In("capital_feed"), "retention_months"},
		"capital_day_files_days":   {trade.In("capital_feed"), "day_files_retention_days"},
		"dukascopy_retain_days":    {kept("dukascopy", "_fetch", "keep.json"), "retain_days"},
		"signal_cache_mb":          {config.In("admin"), "backtests_signal_cache_mb"},
		"research_keep_days":       {kept("research", "settings.json"), "keep_days"},
		"ta_monitoring_days":       {trade.In("ta_engine"), "monitoring_days"},
	} {
		found[name] = whole(from.in.Get(from.key), disk.Default(name))
	}
	return found
}

// either is a value, or what stands for one that holds nothing.
func either(value, otherwise any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return otherwise
}

func taken(sample *pyjson.Object, fallback time.Time) time.Time {
	if at, _, read := disk.Moment(sample.Get("at")); read {
		return at
	}
	return fallback
}

// Overview is what the Disk page shows: the level, each kind, the 14 days, the details of the newest sample.
func (w *Watch) Overview() *pyjson.Object {
	config := w.config()
	levels := disk.ThresholdsFrom(config)
	samples := w.samples()
	latest := w.latest()
	if latest.Len() == 0 {
		latest = nil
		if len(samples) > 0 {
			latest = samples[len(samples)-1].Sample
		}
	}
	retentions := w.retentions(config)
	horizons := make([]any, len(disk.Horizons))
	for i, days := range disk.Horizons {
		horizons[i] = days
	}
	found := pyjson.Obj(
		"judged", disk.Judge(latest, levels, w.now()).Object(),
		"retentions", pyjson.Obj("values", retentions.Object(), "bounds", disk.Bounds()),
		"horizons", horizons, "max_horizon_days", disk.MaxHorizonDays,
		"sample", nil, "kinds", []any{}, "families", []any{}, "series", []any{}, "details", &pyjson.Object{},
	)
	if latest == nil {
		return found
	}
	sizes := disk.Sizes(latest)
	at := taken(latest, w.now())
	over := samples
	if len(over) == 0 {
		over = []disk.Kept{{At: at, Sample: latest}}
	}
	paces := disk.Paces(over, latest, pytime.DateOf(at))
	weekAgo := sampleNear(samples, at.Add(-7*24*time.Hour))
	var before map[string]int64
	if weekAgo != nil {
		before = disk.Sizes(weekAgo)
	}
	used := int64(0)
	for _, n := range sizes {
		used += n
	}
	first := latest.Get("at")
	if len(samples) > 0 {
		first = samples[0].Sample.Get("at")
	}
	found.Set("sample", pyjson.Obj(
		"at", latest.Get("at"), "took_seconds", latest.Get("took_seconds"),
		"errors", either(latest.Get("errors"), &pyjson.Object{}), "filesystems", either(latest.Get("filesystems"), []any{}),
		"trend", latest.Get("trend"), "samples", len(samples), "first_at", first,
	))

	kinds := []any{}
	for _, kind := range disk.Kinds {
		var bytes, share, perDay, from, week, since, retention, knob, link any
		n, measured := sizes[kind.ID]
		if measured {
			bytes = n
		}
		if used != 0 {
			share = pynum.Round(float64(n)/float64(used)*100, 2)
		}
		if pace := paces[kind.ID]; pace.Known() {
			perDay, from = pynum.RoundInt(pace.PerDay), pace.From
		}
		if weekAgo != nil {
			if then, was := before[kind.ID]; was && measured {
				week = n - then
			}
			since = weekAgo.Get("at")
		}
		if kind.Knob != "" {
			knob, retention = kind.Knob, retentions[kind.Knob]
		}
		if kind.Link != "" {
			link = kind.Link
		}
		kinds = append(kinds, pyjson.Obj("id", kind.ID, "label", kind.Label, "family", kind.Family, "model", string(kind.Model),
			"knob", knob, "link", link, "note", kind.Note, "bytes", bytes, "share", share, "per_day", perDay, "pace_from", from,
			"week", week, "week_since", since, "retention", retention))
	}
	series := []any{}
	for _, one := range thinned(samples, seriesPoints) {
		series = append(series, point(one.Sample))
	}
	totals := disk.FamilySizes(sizes)
	families := []any{}
	for _, name := range disk.Families {
		families = append(families, pyjson.Obj("name", name, "bytes", totals[name]))
	}
	return found.Set("kinds", kinds).Set("families", families).Set("series", series).Set("details", details(latest))
}

// Projection is the projection of the newest samples under the retentions asked over those set now.
func (w *Watch) Projection(asked *pyjson.Object, horizons []int64) (*pyjson.Object, error) {
	samples := w.samples()
	if len(samples) == 0 {
		return nil, errors.New("No sample of the disk yet: the hourly timer (watadisk) is made by the install")
	}
	wrong := fmt.Errorf("Up to %d horizons, each between 1 and %d days", mostHorizons, disk.MaxHorizonDays)
	days := slices.Clone(disk.Horizons)
	if len(horizons) > 0 {
		days = nil
		for _, one := range horizons {
			if one < 1 || one > disk.MaxHorizonDays {
				return nil, wrong
			}
			days = append(days, int(one))
		}
	}
	slices.Sort(days)
	if days = slices.Compact(days); len(days) > mostHorizons {
		return nil, wrong
	}
	config := w.config()
	current := w.retentions(config)
	set, err := disk.CheckedRetentions(asked, current)
	if err != nil {
		return nil, err
	}
	found, err := disk.Project(samples, set, disk.ThresholdsFrom(config), days, nil)
	if err != nil {
		return nil, err
	}
	changed := &pyjson.Object{}
	for name, value := range set.Object().All() {
		if was, is := current[name]; !is || was != value {
			changed.Set(name, value)
		}
	}
	return found.Set("current", current.Object()).Set("asked", changed), nil
}

// sampleNear is the first sample at or after a moment; nil when the samples begin over a day after it.
func sampleNear(samples []disk.Kept, at time.Time) *pyjson.Object {
	for _, one := range samples {
		if !one.At.Before(at) {
			if one.At.Sub(at) <= 24*time.Hour {
				return one.Sample
			}
			return nil
		}
	}
	return nil
}

// thinned picks most of the samples, evenly, the newest among them.
func thinned(samples []disk.Kept, most int) []disk.Kept {
	if len(samples) <= most {
		return samples
	}
	step := float64(len(samples)) / float64(most)
	picked := make([]disk.Kept, most)
	for i := range most {
		picked[i] = samples[int(float64(i)*step)]
	}
	picked[most-1] = samples[len(samples)-1]
	return picked
}

func point(sample *pyjson.Object) *pyjson.Object {
	holding := disk.HoldingWATA(sample)
	totals := disk.FamilySizes(disk.Sizes(sample))
	families := &pyjson.Object{}
	for _, name := range disk.Families {
		families.Set(name, totals[name])
	}
	return pyjson.Obj("at", sample.Get("at"), "available", holding.Get("available"), "total", holding.Get("total"), "families", families)
}

type held struct {
	name  string
	bytes any
}

func largestFirst(all []held) {
	slices.SortStableFunc(all, func(a, b held) int {
		first, _ := pyjson.Real(a.bytes)
		second, _ := pyjson.Real(b.bytes)
		switch {
		case first > second:
			return -1
		case first < second:
			return 1
		}
		return 0
	})
}

func release(version string) []int {
	var parts []int
	for part := range strings.SplitSeq(version, ".") {
		n, _ := strconv.Atoi(strings.TrimSpace(part)) // a name the collector took for a version
		parts = append(parts, n)
	}
	return parts
}

func details(latest *pyjson.Object) *pyjson.Object {
	var tables []held
	for name, size := range latest.In("tables").All() {
		tables = append(tables, held{name, size})
	}
	largestFirst(tables)
	listed := []any{}
	for _, one := range tables[:min(topTables, len(tables))] {
		listed = append(listed, pyjson.Obj("name", one.name, "bytes", one.bytes))
	}
	partitions := &pyjson.Object{}
	for table, value := range latest.In("partitions").All() {
		months, _ := value.(*pyjson.Object)
		rows := []any{}
		for _, name := range slices.Sorted(months.Keys()) {
			var month any
			if found, is := disk.PartitionMonth(name); is {
				month = found
			}
			rows = append(rows, pyjson.Obj("name", name, "month", month, "bytes", months.Get(name)))
		}
		partitions.Set(table, rows)
	}
	var services []held
	for path, size := range latest.In("folders").All() {
		if service, is := strings.CutPrefix(path, "var/log/"); is && !strings.Contains(service, "/") {
			services = append(services, held{service, size})
		}
	}
	largestFirst(services)
	logs := []any{}
	for _, one := range services {
		logs = append(logs, pyjson.Obj("service", one.name, "bytes", one.bytes))
	}
	installed := latest.In("releases")
	versions := slices.Collect(installed.Keys())
	slices.SortStableFunc(versions, func(a, b string) int { return slices.Compare(release(a), release(b)) })
	releases := []any{}
	for _, version := range versions {
		releases = append(releases, pyjson.Obj("version", version, "bytes", installed.Get(version)))
	}
	return pyjson.Obj(
		"tables", listed, "partitions", partitions, "database_bytes", latest.Get("database_bytes"), "logs", logs,
		"log_cap", disk.LogCap(latest), "releases", releases, "dumps", either(latest.Get("dumps"), []any{}),
		"day_files", either(latest.Get("day_files"), &pyjson.Object{}), "docker", latest.Get("docker"),
		"host_folders", either(latest.Get("host_folders"), &pyjson.Object{}),
	)
}

// Tick judges the disk. A new level is told to the pages, and said on Telegram when it comes to a low one or leaves it.
func (w *Watch) Tick(ctx context.Context) error {
	judged := w.Judged()
	level := string(judged.Level)
	path := filepath.Join(w.State, saidFile)
	said, err := jsonfile.Object(path)
	if err != nil {
		said = nil
	}
	before := said.Get("level")
	if before == level {
		return nil
	}
	if w.Publish != nil {
		w.Publish("disk_changed", pyjson.Obj("level", level, "previous", before, "reason", judged.Reason))
	}
	notable := func(level disk.Level) bool {
		return level == disk.Warning || level == disk.Critical || level == disk.Stale
	}
	was, _ := before.(string)
	if w.Notify != nil && (notable(judged.Level) || notable(disk.Level(was)) && judged.Level == disk.Fine) {
		mark, again := "⚠️", ""
		switch judged.Level {
		case disk.Fine:
			mark, again = "✅", " (fine again)"
		case disk.Critical:
			mark = "🛑"
		}
		if err := w.Notify(ctx, fmt.Sprintf("%s WATA: %s%s", mark, judged.Said(), again)); err != nil {
			if ctx.Err() != nil {
				return ctx.Err() // cut by the stop: the level is not kept as said, and is said at the next start
			}
			w.Log.Warn(fmt.Sprintf("The disk's level could not be said on Telegram: %s", err))
		}
	}
	if err := os.MkdirAll(w.State, 0o755); err != nil { //nolint:gosec // as the console's other folders
		return err
	}
	return jsonfile.Write(path, pyjson.Obj("level", level, "at", pytime.ISO(w.now())), pyjson.Style{Indent: 2})
}

// Keep judges the disk every five minutes, until ctx ends.
func (w *Watch) Keep(ctx context.Context) {
	for {
		if err := w.Tick(ctx); err != nil && ctx.Err() == nil {
			w.Log.Warn(fmt.Sprintf("The disk could not be judged: %s", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(tickEvery):
		}
	}
}
