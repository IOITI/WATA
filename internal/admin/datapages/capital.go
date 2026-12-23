package datapages

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The Capital.com feed's side: its page, its settings and its assets.

// capitalSettings are the feed's settings as the services started with them, nil when they are not valid.
func (p *Pages) capitalSettings() (*capital.Settings, error) {
	settings, err := capital.ReadSettings(p.Config)
	if err != nil {
		if _, is := errors.AsType[capital.Mistake](err); is {
			return nil, nil
		}
		return nil, err
	}
	return &settings, nil
}

func (p *Pages) openingHours(ctx context.Context, epic any) (any, error) {
	return p.queries().openingHours(ctx, epic)
}

// capitalTrading is when the markets of some instruments are open, by the opening hours Capital.com gave the feed; any
// time when none are known.
func (p *Pages) capitalTrading(ctx context.Context, epics []any) (func(time.Time) bool, error) {
	var known []*capital.Hours
	for _, epic := range epics {
		said, err := p.openingHours(ctx, epic)
		if err != nil {
			return nil, err
		}
		object, _ := said.(*pyjson.Object)
		hours, err := capital.ReadHours(object)
		if err != nil {
			return nil, err
		}
		if hours != nil {
			known = append(known, hours)
		}
	}
	if len(known) == 0 {
		return func(time.Time) bool { return true }, nil
	}
	return func(moment time.Time) bool {
		return slices.ContainsFunc(known, func(h *capital.Hours) bool { return h.Open(moment) })
	}, nil
}

// capitalDefaults are what the dialog shows of every setting of the section that is left out.
func capitalDefaults() *pyjson.Object {
	return pyjson.Obj("enabled", false, "environment", capital.Demo,
		"instruments", []any{pyjson.Obj("epic", "US100", "label", "us100")},
		"minute_volume", true, "day_files", true, "retention_months", 0, "day_files_retention_days", 0,
		"quote_files", true, "quote_files_retention_days", 0, "alert_after_seconds", 300)
}

// dayFiles are the day files written for the backtests under a label: how many, the first and last day, their size.
func (p *Pages) dayFiles(label string) *pyjson.Object {
	folder := capital.BarsFolder(p.Prices, label)
	days := capital.DaysIn(folder)
	var size int64
	for _, day := range days {
		if info, err := os.Stat(filepath.Join(folder, capital.DayFile(day))); err == nil {
			size += info.Size()
		}
	}
	var first, last any
	if len(days) > 0 {
		first, last = days[0].String(), days[len(days)-1].String()
	}
	return pyjson.Obj("label", label, "days", len(days), "first_day", first, "last_day", last, "bytes", size,
		"location", providers.Capital+"/bars/"+label)
}

// quoteFiles are every quote kept under a label: the days finished and the one being written, the first and last, their
// size.
func (p *Pages) quoteFiles(label string) *pyjson.Object {
	folder := capital.QuotesFolder(p.Prices, label)
	days := map[string]bool{}
	var size int64
	writing := ""
	names, _ := os.ReadDir(folder) // a folder that cannot be read has none
	for _, file := range names {
		name := file.Name()
		day, after, is := strings.Cut(name, ".")
		if !is || after != "csv.gz" && after != "csv.gz"+capital.Unfinished {
			continue
		}
		if _, err := pytime.ParseDate(day); err != nil {
			continue
		}
		info, err := os.Stat(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		size += info.Size()
		days[day] = true
		if after != "csv.gz" {
			writing = max(writing, day)
		}
	}
	var ordered []string
	for day := range days {
		ordered = append(ordered, day)
	}
	slices.Sort(ordered)
	var first, last, current any
	if len(ordered) > 0 {
		first, last = ordered[0], ordered[len(ordered)-1]
	}
	if writing != "" {
		current = writing
	}
	return pyjson.Obj("label", label, "days", len(ordered), "first_day", first, "last_day", last, "writing", current,
		"bytes", size, "location", providers.Capital+"/quotes/"+label)
}

func (p *Pages) capitalDetails(ctx context.Context) (any, error) {
	said, err := p.capitalProvider(ctx)
	if err != nil {
		return nil, err
	}
	section, _, err := p.sectionOf(capitalSection)
	if err != nil {
		return nil, err
	}
	settings := capitalDefaults()
	for key, value := range section.All() {
		if settings.Has(key) {
			settings.Set(key, value)
		}
	}
	var labels []string
	entries, _ := settings.Get("instruments").([]any)
	for _, one := range entries {
		entry, _ := one.(*pyjson.Object)
		if label, is := entry.Get("label").(string); is {
			labels = append(labels, label)
		}
	}
	var gaps any
	started, err := p.capitalSettings()
	if err != nil {
		return nil, err
	}
	if started != nil {
		start, end := p.bounds(p.today(), p.today())
		epics := make([]any, len(started.Instruments))
		for i, epic := range started.Epics() {
			epics[i] = epic
		}
		trading, err := p.capitalTrading(ctx, epics)
		var coverage []bars.Coverage
		if err == nil {
			coverage, err = p.queries().coverage(ctx, "capital_coverage", start, end)
		}
		switch {
		case err == nil:
			gaps = stretches(bars.Gaps(coverage, start.UTC(), end.UTC(), p.now(), trading))
		case !postgres.Failed(err):
			return nil, err
		}
	}
	dayFiles, quoteFiles := []any{}, []any{}
	for _, label := range labels {
		dayFiles = append(dayFiles, p.dayFiles(label))
	}
	for _, label := range labels {
		quoteFiles = append(quoteFiles, p.quoteFiles(label))
	}
	return said.Set("settings", settings).
		Set("gaps_today", gaps).
		Set("day_files", dayFiles).
		Set("quote_files", quoteFiles).
		// Where the login is given: its names, never anything of its values.
		Set("credential_variables", capital.Variables).
		Set("restart_required", p.Restart(ctx, "capital_feed")), nil
}

func (p *Pages) capitalAssetDetails(ctx context.Context, key string) (any, error) {
	row, err := p.capitalRow(ctx, key)
	if err != nil {
		return nil, err
	}
	state, err := p.feedState(ctx)
	if err != nil {
		return nil, err
	}
	asset := providers.CapitalAsset(row)
	with(asset, providers.CapitalStatus(asset, sign(state), p.now()))
	settings, err := p.capitalSettings()
	if err != nil {
		return nil, err
	}
	label, _ := asset.Get("indice").(string)
	figures, _ := state.Get("figures").(*pyjson.Object)
	of := &pyjson.Object{}
	instruments, _ := figures.Get("instruments").([]any)
	for _, one := range instruments {
		if entry, is := one.(*pyjson.Object); is && pyjson.Equal(entry.Get("epic"), asset.Get("epic")) {
			of = entry
			break
		}
	}
	hours, err := p.openingHours(ctx, asset.Get("epic"))
	if err != nil {
		return nil, err
	}
	var minutes, months any
	environment := state.Get("environment")
	if settings != nil {
		minutes, months = settings.Minutes, settings.MonthsKept
		if !pyjson.Truthy(environment) {
			environment = settings.Environment
		}
	} else if !pyjson.Truthy(environment) {
		environment = nil
	}
	recording := pyjson.Obj("epic", asset.Get("epic"), "label", label, "environment", environment,
		"feed_state", state.Get("state"), "feed_detail", state.Get("detail"), "feed_updated_at", state.Get("updated_at"),
		"market", of.Get("market"), "next_opening", of.Get("next_opening"), "opening_hours", hours,
		"first_seen_at", row.Get("first_seen_at"), "last_seen_at", row.Get("last_seen_at"),
		"quotes_per_minute", figures.Get("quotes_per_minute"), "delay_ms", figures.Get("delay_ms"),
		"minute_volume", minutes, "retention_months", months, "day_files", p.dayFiles(label),
		// The chart of a day still going follows the stream.
		"live", true)
	return pyjson.Obj("asset", asset, "timezone", p.Zone.String(), "first_day", p.dayOf(asset.Get("first_t")),
		"last_day", p.dayOf(asset.Get("last_t")), "index", nil, "recording", recording,
		"max_days", maxDays(bars.MostDays, bars.MostRangeDays, providers.StatisticsMostDays, 0, bars.MostGapDays)), nil
}

func (p *Pages) capitalConfig(*http.Request, *nothing) (any, error) {
	section, revision, err := p.sectionOf(capitalSection)
	if err != nil {
		return nil, err
	}
	indices, err := p.allowedIndices()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("section", section, "defaults", capitalDefaults(), "environments", capital.Environments,
		"indices", indices, "revision", revision, "editable", p.EditingOn), nil
}

// twiceCapital refuses an epic listed twice, or two instruments under one label: their bars and day files would be mixed.
func twiceCapital(section *pyjson.Object) error {
	entries, is := section.Get("instruments").([]any)
	if !is {
		return nil
	}
	var epics, labels []any
	for _, one := range entries {
		entry, is := one.(*pyjson.Object)
		if !is {
			continue
		}
		epic, label := entry.Get("epic"), entry.Get("label")
		same := func(value any) func(any) bool { return func(seen any) bool { return pyjson.Equal(seen, value) } }
		if slices.ContainsFunc(epics, same(epic)) {
			return refuse.Invalidf("%s is listed twice", pytext.Str(epic))
		}
		if slices.ContainsFunc(labels, same(label)) {
			return refuse.Invalidf("Two instruments are labelled %s", pytext.ReprOf(label))
		}
		epics, labels = append(epics, epic), append(labels, label)
	}
	return nil
}

func (p *Pages) saveCapital(r *http.Request, in *sectionSent) (any, error) {
	if err := twiceCapital(in.Body.Section); err != nil {
		return nil, err
	}
	saved, err := p.Editor.SaveSection(capitalSection, in.Body.Section, in.Body.Revision, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "Capital.com feed configuration saved", saved.Said()+" Previous version kept as "+saved.Backup+".")
	return saved.Object().Set("restart_required", true), nil
}

// isoDates writes the moments and days of a live message, as the Python's encoder does.
func isoDates(value any) (any, error) {
	switch value := value.(type) {
	case time.Time:
		return pytime.ISO(value), nil
	case pytime.Date:
		return value.String(), nil
	}
	return value, nil
}
