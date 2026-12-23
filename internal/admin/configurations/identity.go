// Package configurations names the backtest configurations and keeps what the operator gave them: the runs whose result
// is decided by the same things, all but the days they cover.
//
// A configuration is known by a digest of what decides a run's result besides its period: its strategy (the source's
// defining parts, the asset its days are drawn on, the turbos, a sweep's axes) and its settings as the run resolved them
// (settings.json). A setting still at its default is left out, so that a setting added later, at a default that changes
// nothing, re-keys no configuration. Numbers are read as floats: 2 and 2.0 are one value. Left out too: the period, the
// name and tags, the favourite, the random entries, who asked and why, the run it was made again from, the rule it was
// started from, the counts of its signals, the turbo model and the measured fills (data, as the prices are). Runs of one
// strategy whose settings differ share a strategy id: "same strategy, other settings". A run made from another belongs to
// the configuration of its base.
//
// The digest is of the very bytes Python writes: the two programs key a run alike.
package configurations

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// digestVersion is part of every digest: changed, every configuration is keyed again (each entry keeps the run it was
	// first keyed from).
	digestVersion = 1
	// NightlyMostDays is what a nightly run covers at most, then its first day moves on.
	NightlyMostDays = 365
	// The longest name a run takes: "Run again with changes" cuts there.
	nameLength = 120
)

// A run made from another names it by one of these: a forward check's run is its candidate's, a calibrated run its
// template's.
var baseKeys = []string{"stress_of", "noise_of", "model_check_of", "forward_of", "calibrated_of"}

// canonical is a value as a digest reads it: every number a float, bools kept.
func canonical(value any) any {
	if _, is := value.(bool); is {
		return value
	}
	if x, is := pyjson.Number(value); is {
		return x
	}
	switch v := value.(type) {
	case *pyjson.Object:
		made := &pyjson.Object{}
		for key, item := range v.All() {
			made.Set(key, canonical(item))
		}
		return made
	case []any:
		made := make([]any, len(v))
		for i, item := range v {
			made[i] = canonical(item)
		}
		return made
	}
	return value
}

// digest is twelve hexadecimal characters of the sha256 of the parts as canonical JSON (sorted keys).
func digest(parts any) string {
	text := pyjson.MustMarshal(canonical(parts), pyjson.Style{Compact: true, Unicode: true, SortKeys: true})
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])[:12]
}

// plain is a value as it is read from JSON: what settings give is made of typed lists.
func plain(o *pyjson.Object) *pyjson.Object {
	read, err := pyjson.Unmarshal(pyjson.MustMarshal(o, pyjson.Style{}))
	if err != nil {
		panic("configurations: the settings are no JSON: " + err.Error())
	}
	return read.(*pyjson.Object)
}

var defaults = canonical(plain(new(settings.Default()).Object())).(*pyjson.Object)

func objectAt(node *pyjson.Object, key string) *pyjson.Object {
	found, _ := node.Get(key).(*pyjson.Object)
	if found == nil {
		return &pyjson.Object{}
	}
	return found
}

func entries(node *pyjson.Object, key string) (found []*pyjson.Object) {
	list, _ := node.Get(key).([]any)
	for _, one := range list {
		if entry, is := one.(*pyjson.Object); is {
			found = append(found, entry)
		}
	}
	return found
}

// strategyParts is what a run's strategy is, the same for every run of it whatever its days and its settings.
func strategyParts(request *pyjson.Object) *pyjson.Object {
	source := objectAt(request, "source")
	kind := source.Get("kind")
	turbos := request.Get("turbos")
	if !pyjson.Truthy(turbos) {
		turbos = "recorded"
	}
	parts := pyjson.Obj("kind", request.Get("kind"), "indice", request.Get("indice"), "turbos", turbos,
		"chart", request.Get("chart"), "source", kind)
	switch named, _ := kind.(string); named {
	case "pine":
		rule := objectAt(source, "rule")
		script := objectAt(rule, "script")
		libraries := []any{}
		for _, library := range entries(rule, "libraries") {
			id := library.Get("id")
			if !pyjson.Truthy(id) {
				id = library.Get("name")
			}
			libraries = append(libraries, []any{id, library.Get("version"), library.Get("sha256")})
		}
		slices.SortStableFunc(libraries, func(a, b any) int {
			return cmp.Compare(string(pyjson.MustMarshal(a, pyjson.Style{})), string(pyjson.MustMarshal(b, pyjson.Style{})))
		})
		by := func(list, key, value string) *pyjson.Object {
			made := &pyjson.Object{}
			for _, entry := range entries(rule, list) {
				made.Set(pytext.Str(entry.Get(key)), entry.Get(value))
			}
			return made
		}
		parts.Set("pine", pyjson.Obj(
			"script", []any{script.Get("id"), script.Get("version"), script.Get("sha256")},
			"libraries", libraries,
			"asset", rule.Get("asset"), "side", rule.Get("side"), "bars", rule.Get("bars"),
			"inputs", by("inputs", "id", "value"), "alerts", by("alerts", "title", "action"),
			"alert_calls", rule.Get("alert_calls"), "confidence_plot", rule.Get("confidence_plot"),
		))
	case "ta_signals":
		parts.Set("rule", objectAt(source, "rule").Get("id"))
	}
	if sweep, is := request.Get("sweep").(*pyjson.Object); is {
		parts.Set("sweep", pyjson.Obj("axes", sweep.Get("axes"), "held_out", sweep.Get("held_out"),
			"walk_forward", sweep.Get("walk_forward")))
	}
	return parts
}

// resolved is a run's settings as it ran them (its settings.json's), canonical; nil when they cannot be read.
func resolved(written any) *pyjson.Object {
	file, is := written.(*pyjson.Object)
	if !is {
		return nil
	}
	read, err := settings.Read(file)
	if err != nil {
		return nil //nolint:nilerr // settings that cannot be read give no configuration
	}
	return canonical(plain(read.Object())).(*pyjson.Object)
}

// StrategyID is what runs of one strategy share, whatever their settings: "same strategy, other settings".
func StrategyID(request *pyjson.Object) string {
	return digest(pyjson.Obj("version", digestVersion, "strategy", strategyParts(request)))
}

// ID is a run's configuration: its strategy and its settings, from its request.json and its settings.json; false when
// its settings cannot be read.
func ID(request *pyjson.Object, settingsFile any) (string, bool) {
	file, _ := settingsFile.(*pyjson.Object)
	all := resolved(file.Get("settings"))
	if all == nil {
		return "", false
	}
	set := &pyjson.Object{}
	for name, value := range all.All() {
		if !pyjson.Equal(value, defaults.Get(name)) {
			set.Set(name, value)
		}
	}
	return digest(pyjson.Obj("version", digestVersion, "strategy", strategyParts(request), "settings", set)), true
}

// BaseOf is the run a stress, a fill-noise one, a model check, a forward or a calibrated run was made from; "" for any
// other.
func BaseOf(request *pyjson.Object) string {
	for _, key := range baseKeys {
		if base, is := request.Get(key).(string); is && base != "" {
			return base
		}
	}
	return ""
}

// Differences are the settings two runs ran with differently, by name, each one's value: "name", "here", "there".
func Differences(mine, theirs any) []*pyjson.Object {
	of := func(written any) (*pyjson.Object, *pyjson.Object) {
		raw, _ := written.(*pyjson.Object)
		read := resolved(written)
		if read == nil {
			read = &pyjson.Object{}
		}
		return raw, read
	}
	rawMine, here := of(mine)
	rawTheirs, there := of(theirs)
	names := map[string]bool{}
	for name := range here.Keys() {
		names[name] = true
	}
	for name := range there.Keys() {
		names[name] = true
	}
	written := func(raw, read *pyjson.Object, name string) any {
		if raw.Has(name) {
			return raw.Get(name)
		}
		return read.Get(name)
	}
	found := []*pyjson.Object{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !pyjson.Equal(here.Get(name), there.Get(name)) {
			found = append(found, pyjson.Obj("name", name, "here", written(rawMine, here, name),
				"there", written(rawTheirs, there, name)))
		}
	}
	return found
}

var (
	// What "Run again with changes" adds to a run's name, once per run made again.
	againAtEnd = regexp.MustCompile(`(?: *\(again\))+ *$`)
	// What is left of " (again)" in a name cut at its longest.
	cutAgain = regexp.MustCompile(` *\((?:a(?:g(?:a(?:i(?:n)?)?)?)?)?$`)
)

// BaseName is a run's name without what "Run again with changes" added to it: " (again)", as often as it was, or cut.
func BaseName(name string) string {
	joined := strings.Join(pytext.Fields(name), " ")
	text := joined
	if pytext.Len(text) >= nameLength-1 {
		text = cutAgain.ReplaceAllString(text, "")
	}
	if found := pytext.Strip(againAtEnd.ReplaceAllString(text, "")); found != "" {
		return found
	}
	return joined
}

// NightlyWindow is a nightly run's days: from its anchor to the day just over, the first moving on once there are most.
func NightlyWindow(anchor, day pytime.Date, most int) (first, last pytime.Date) {
	earliest := day.Add(1 - max(1, most))
	if anchor.After(earliest) {
		return anchor, day
	}
	return earliest, day
}
