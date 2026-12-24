package marketdays

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	leastMinimumDays, mostMinimumDays = 2, 60
	leastCoverage, mostCoverage       = 0.5, 1.0
)

// configured reads config.json as it is now.
func (s *Service) configured() (*pyjson.Object, error) { return jsonfile.Object(s.ConfigPath) }

func ruleConfig(config *pyjson.Object, kind string) (*pyjson.Object, bool) {
	for _, rule := range config.In("trade").Objects("rules") {
		if rule.Get("rule_type") == kind {
			return rule.In("rule_config"), true
		}
	}
	return nil, false
}

func tradingTimezone(config *pyjson.Object) string {
	general := config.In("trade").In("config").In("general")
	if general.Has("timezone") {
		return general.Text("timezone")
	}
	return "Europe/Paris"
}

// tradingHours are those of the market_hours rule, in its zone or the trading one.
func tradingHours(config *pyjson.Object) (zone string, start, end int, err error) {
	hours, there := ruleConfig(config, "market_hours")
	if !there {
		return "", 0, 0, errors.New("'market_hours'")
	}
	zone = tradingTimezone(config)
	if pyjson.Truthy(hours.Get("timezone")) {
		zone = pytext.Str(hours.Get("timezone"))
	}
	for key, into := range map[string]*int{"trading_start_hour": &start, "trading_end_hour": &end} {
		number, is := pyjson.Real(hours.Get(key))
		if !is {
			return "", 0, 0, fmt.Errorf("'%s'", key)
		}
		*into = int(number)
	}
	return zone, start, end, nil
}

// Tracked are the indices whose sessions are kept: the one the first index traded is drawn on, and its Dukascopy
// history.
func Tracked(config *pyjson.Object) []Asset {
	indice := "us100"
	allowed, _ := ruleConfig(config, "allowed_indices")
	for name := range allowed.In("indice_ids").Keys() {
		indice = name
		break
	}
	primary := Asset{"dukascopy", indice}
	if epic := turbo.IndexEpic(config.In("trade").In("config").In("capital_feed"), indice); epic != "" {
		primary = Asset{"capital", epic}
	}
	history := Asset{"dukascopy", indice}
	if primary == history {
		return []Asset{primary}
	}
	return []Asset{primary, history}
}

func assetOf(config *pyjson.Object, ref string) (Asset, error) {
	tracked := Tracked(config)
	if ref == "" {
		return tracked[0], nil
	}
	if i := slices.IndexFunc(tracked, func(a Asset) bool { return a.Ref() == ref }); i >= 0 {
		return tracked[i], nil
	}
	return Asset{}, refuse.NotFoundf("No index %s among those whose sessions are kept", pytext.Repr(ref))
}

func (s *Service) settingsPath() string { return filepath.Join(s.folder, "settings.json") }

func (s *Service) written() (*pyjson.Object, error) {
	path := s.settingsPath()
	found, err := jsonfile.Read(path)
	if (err != nil || found == nil) && exists(path) {
		return nil, &Unreadable{path + " cannot be read"}
	}
	object, _ := found.(*pyjson.Object)
	if object == nil {
		object = &pyjson.Object{}
	}
	return object, nil
}

type settings struct {
	revision      int64
	changedAt     any
	windows       []daykind.Window
	customWindows bool
	overrides     *pyjson.Object
	thresholds    *pyjson.Object
	minimumDays   int
	minCoverage   float64
}

func (s *settings) digest() string { return daykind.WindowsDigest(s.windows) }

func revisionOf(written *pyjson.Object) (int64, error) {
	value := written.Get("revision")
	if !pyjson.Truthy(value) {
		return 0, nil
	}
	if n, is := pyjson.Real(value); is {
		return int64(n), nil
	}
	return 0, fmt.Errorf("invalid literal for int() with base 10: %s", pytext.Repr(pytext.Str(value)))
}

func (s *Service) readSettings(config *pyjson.Object) (*settings, error) {
	written, err := s.written()
	if err != nil {
		return nil, err
	}
	found := &settings{
		changedAt: written.Get("changed_at"), customWindows: pyjson.Truthy(written.Get("windows")),
		minimumDays: dayresults.Minimum, minCoverage: daykind.MinCoverage,
	}
	if found.overrides, err = daykind.CheckedThresholds(written.Get("thresholds")); err != nil {
		s.Log.Warn(fmt.Sprintf("Market days: the thresholds of settings.json are left aside (%s)", err))
		found.overrides = &pyjson.Object{}
	}
	found.thresholds = daykind.ThresholdsOf(found.overrides)
	if found.revision, err = revisionOf(written); err != nil {
		return nil, err
	}
	if found.customWindows {
		if found.windows, err = daykind.CheckedWindows(written.Get("windows")); err != nil {
			if !daykind.IsBadSettings(err) {
				return nil, err
			}
			s.Log.Warn(fmt.Sprintf("Market days: the windows of settings.json are left aside (%s)", err))
		}
	}
	if found.windows == nil {
		zone, start, end, err := tradingHours(config)
		if err != nil {
			return nil, err
		}
		found.windows = daykind.DefaultWindows(zone, start, end)
		// A zone or an hour the configuration cannot mean fails here, not at each session.
		for _, w := range found.windows {
			if _, _, _, err := w.Bounds(pytime.NewDate(2026, time.January, 7), 0); err != nil {
				return nil, err
			}
		}
	}
	if pyjson.IsInt(written.Get("minimum_days")) {
		if n, _ := pyjson.Whole(written.Get("minimum_days")); n >= leastMinimumDays && n <= mostMinimumDays {
			found.minimumDays = int(n)
		}
	}
	if n, is := pyjson.Real(written.Get("min_coverage")); is && n >= leastCoverage && n <= mostCoverage {
		found.minCoverage = n
	}
	return found, nil
}

func (s *Service) current() (*pyjson.Object, *settings, error) {
	config, err := s.configured()
	if err != nil {
		return nil, nil, err
	}
	found, err := s.readSettings(config)
	return config, found, err
}

func windowsSaid(windows []daykind.Window) []*pyjson.Object {
	said := make([]*pyjson.Object, len(windows))
	for i, w := range windows {
		said[i] = w.Object()
	}
	return said
}

// Settings are the windows and the thresholds the sessions are typed by, with what each may be.
func (s *Service) Settings(context.Context) (*pyjson.Object, error) {
	_, found, err := s.current()
	if err != nil {
		return nil, err
	}
	thresholds := make([]*pyjson.Object, len(daykind.Thresholds))
	for i, t := range daykind.Thresholds {
		thresholds[i] = pyjson.Obj("name", t.Name, "value", found.thresholds.Get(t.Name), "default", t.Default,
			"low", t.Low, "high", t.High, "what", t.What, "whole", t.Whole(), "changed", found.overrides.Has(t.Name))
	}
	return pyjson.Obj("revision", found.revision, "changed_at", found.changedAt, "windows", windowsSaid(found.windows),
		"custom_windows", found.customWindows, "thresholds", thresholds, "minimum_days", found.minimumDays,
		"minimum_days_bounds", []int{leastMinimumDays, mostMinimumDays}, "min_coverage", found.minCoverage,
		"min_coverage_bounds", []float64{leastCoverage, mostCoverage}), nil
}

// SaveSettings writes the windows, the thresholds and what a cell and a window need, on the revision they were read at.
func (s *Service) SaveSettings(ctx context.Context, body *pyjson.Object) (*pyjson.Object, error) {
	written := body.Get("thresholds")
	if !pyjson.Truthy(written) {
		written = &pyjson.Object{}
	}
	checked, err := daykind.CheckedThresholds(written)
	var windows any
	if err == nil && body.Get("windows") != nil {
		var found []daykind.Window
		if found, err = daykind.CheckedWindows(body.Get("windows")); err == nil {
			windows = windowsSaid(found)
		}
	}
	if err != nil {
		if daykind.IsBadSettings(err) {
			return nil, refuse.Invalidf("%s", err.Error())
		}
		return nil, err
	}
	overrides := &pyjson.Object{}
	usual := daykind.ThresholdsOf(nil)
	for name, value := range checked.All() {
		now, _ := pyjson.Number(value)
		was, _ := pyjson.Number(usual.Get(name))
		if now != was {
			overrides.Set(name, value)
		}
	}
	var minimum, coverage any = dayresults.Minimum, daykind.MinCoverage
	if body.Has("minimum_days") {
		minimum = body.Get("minimum_days")
	}
	if body.Has("min_coverage") {
		coverage = body.Get("min_coverage")
	}
	n, is := pyjson.Real(minimum)
	if _, flag := minimum.(bool); flag || !(is && (pyjson.IsInt(minimum) || minimum == dayresults.Minimum)) ||
		n < leastMinimumDays || n > mostMinimumDays {
		return nil, refuse.Invalidf("The fewest sessions a cell is judged from is %d to %d", leastMinimumDays, mostMinimumDays)
	}
	share, is := pyjson.Number(coverage)
	if !is || !(share >= leastCoverage && share <= mostCoverage) {
		return nil, refuse.Invalidf("The share of its minutes a window needs is 0.5 to 1")
	}
	if err := s.writeSettings(body.Get("revision"), windows, overrides, int(n), share); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.typed.clear()
	s.results.clear()
	s.matrices.clear()
	s.mu.Unlock()
	return s.Settings(ctx)
}

func (s *Service) writeSettings(revision, windows any, overrides *pyjson.Object, minimum int, coverage float64) error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	written, err := s.written()
	if err != nil {
		return err
	}
	now, err := revisionOf(written)
	if err != nil {
		return err
	}
	if said, is := pyjson.Real(revision); !is || said != float64(now) {
		return refuse.NotPossiblef("The settings were changed meanwhile: read them again")
	}
	if err := os.MkdirAll(s.folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(s.settingsPath(), pyjson.Obj("revision", now+1,
		"changed_at", s.Clock().UTC().Format("2006-01-02T15:04:05Z"), "windows", windows, "thresholds", overrides,
		"minimum_days", minimum, "min_coverage", coverage), pyjson.Style{Indent: 2})
}

// dayKindsVersion is that of the types by day given to others.
const dayKindsVersion = 1

func typingDigest(found *settings) string {
	said := []any{dayKindsVersion, daykind.FeaturesVersion, found.windows[0].Object(), found.thresholds, found.minCoverage}
	sum := sha256.Sum256(pyjson.MustMarshal(said, pyjson.Style{SortKeys: true}))
	return hex.EncodeToString(sum[:])[:12]
}

// TypingDigest names what the sessions are typed by now; "" when that cannot be read.
func (s *Service) TypingDigest() string {
	_, found, err := s.current()
	if err != nil {
		return ""
	}
	return typingDigest(found)
}
