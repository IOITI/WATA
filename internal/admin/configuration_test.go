package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// edited makes the changes of a list: [where, key, value], or [where, key] for one taken off.
func edited(t *testing.T, config *pyjson.Object, changes string) {
	t.Helper()
	list, err := pyjson.UnmarshalString(changes)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range list.([]any) {
		change := one.([]any)
		var node any = config
		for _, step := range change[0].([]any) {
			node = inside(node, step)
		}
		switch node := node.(type) {
		case *pyjson.Object:
			if len(change) == 2 {
				node.Delete(change[1].(string))
			} else {
				node.Set(change[1].(string), change[2])
			}
		case []any:
			at, _ := pyjson.Whole(change[1])
			node[at] = change[2]
		}
	}
}

func inside(node, step any) any {
	if key, is := step.(string); is {
		return node.(*pyjson.Object).Get(key)
	}
	at, _ := pyjson.Whole(step)
	return node.([]any)[at]
}

// byTheBrowser is a configuration as a browser sends it back: it knows no difference between 25.0 and 25.
func byTheBrowser(node any) any {
	switch node := node.(type) {
	case *pyjson.Object:
		sent := &pyjson.Object{}
		for key, value := range node.All() {
			sent.Set(key, byTheBrowser(value))
		}
		return sent
	case []any:
		sent := make([]any, len(node))
		for i, value := range node {
			sent[i] = byTheBrowser(value)
		}
		return sent
	case float64:
		if node == math.Trunc(node) && !math.IsInf(node, 0) {
			return int64(node)
		}
	}
	return node
}

func written(t *testing.T, value any) string {
	t.Helper()
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTheConfigurationIsEditedAsPythonEditsIt(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	// The answers were taken on the example of then, whose trailing stop was on.
	const off, on = `"enabled": false,
            "activation_percent"`, `"enabled": true,
            "activation_percent"`
	if strings.Count(string(example), off) != 1 {
		t.Fatal("the example's trailing stop is not where it was")
	}
	example = []byte(strings.Replace(string(example), off, on, 1))
	decoded := func(content []byte) *pyjson.Object {
		value, err := pyjson.Unmarshal(content)
		if err != nil {
			t.Fatal(err)
		}
		return value.(*pyjson.Object)
	}
	console, _ := made(t, nil)
	folder := t.TempDir()
	path, note := filepath.Join(folder, "config.json"), "config.json.bak-20261201-080000"
	e := &editor.Editor{Path: path, Checks: console.editor.Checks, Log: console.editor.Log}
	backup := regexp.MustCompile(`^config\.json\.bak-\d{8}-\d{6}$`)
	reference.Each(t, "edited", func(c struct {
		Kind    string   `json:"kind"`
		Around  string   `json:"around"`
		Chosen  string   `json:"chosen"`
		Done    string   `json:"done"`
		Stale   bool     `json:"stale"`
		Live    []string `json:"live"`
		Masked  string   `json:"masked"`
		Path    string   `json:"path"`
		Section string   `json:"section"`
		Value   string   `json:"value"`
		Refused []string `json:"refused"`
		Said    string   `json:"said"`
		Saved   string   `json:"saved"`
		Written string   `json:"written"`
	}) error {
		different := func(what, got, wanted string) error {
			return reference.Different(what+" ("+c.Kind+" "+c.Around+" "+c.Chosen+" "+c.Done+")", got, wanted)
		}
		file := decoded(example)
		edited(t, file, c.Around)
		var sent *pyjson.Object
		if c.Kind != "restore" {
			sent = byTheBrowser(editor.Masked(file)).(*pyjson.Object)
		} else {
			sent = decoded([]byte(written(t, file)))
		}
		if chosen, err := pyjson.UnmarshalString(c.Chosen); err != nil {
			return err
		} else {
			for _, one := range chosen.([]any) {
				if err := catalog.Place(sent, one.([]any)[0].(string), one.([]any)[1]); err != nil {
					return err
				}
			}
		}
		edited(t, sent, c.Done)
		if err := errors.Join(
			os.RemoveAll(path+".changes.jsonl"), os.WriteFile(path, []byte(written(t, file)), 0o600),
			os.WriteFile(filepath.Join(folder, note), []byte(written(t, sent)), 0o600),
		); err != nil {
			return err
		}

		loaded, err := e.Load()
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(written(t, loaded.Get("config"))))
		if masked := hex.EncodeToString(sum[:])[:16]; masked != c.Masked {
			return different("masked", masked, c.Masked)
		}
		revision, said := loaded.Get("revision").(string), any(nil)
		if c.Stale {
			revision = "another"
		}
		var saved *editor.Saved
		switch c.Kind {
		case "save":
			var preview *pyjson.Object
			if preview, err = e.Preview(sent, c.Live); err == nil {
				said = preview
				saved, err = e.Save(sent, revision, "10.0.0.2", "saved")
			}
		case "restore":
			saved, err = e.Restore(note, revision, "")
		case "section":
			section, value := any(nil), any(nil)
			if c.Path != "trade.rules" {
				read, err := e.Section(c.Path)
				if err != nil {
					return err
				}
				section = read.Get("section")
			}
			if got := written(t, section); got != c.Section {
				return different("section", got, c.Section)
			}
			if value, err = pyjson.UnmarshalString(c.Value); err != nil {
				return err
			}
			saved, err = e.SaveSection(c.Path, value, revision, "")
		}
		if got := written(t, said); got != c.Said {
			return different("said", got, c.Said)
		}
		if err != nil {
			kind := "failed"
			if refuse.Is(err, refuse.Invalid) {
				kind = "ConfigInvalid"
			} else if refuse.Is(err, refuse.NotPossible) {
				kind = "ConfigConflict"
			}
			if c.Refused == nil || c.Refused[0] != kind || kind != "failed" && c.Refused[1] != err.Error() {
				return different("refused", kind+": "+err.Error(), strings.Join(c.Refused, ": "))
			}
			return nil
		}
		if c.Refused != nil {
			return different("refused", "nothing", strings.Join(c.Refused, ": "))
		}
		if !backup.MatchString(saved.Backup) || saved.Backup == note {
			return different("backup", saved.Backup, "a name of its own")
		}
		object := saved.Object()
		object.Delete("backup")
		if got := written(t, object); got != c.Saved {
			return different("saved", got, c.Saved)
		}
		line := e.History(5)[0].(*pyjson.Object)
		line.Delete("at")
		if got := written(t, line); got != c.Written {
			return different("written", got, c.Written)
		}
		return errors.Join(os.Remove(filepath.Join(folder, saved.Backup)), nothingLeft(folder))
	}, reference.Renamed{Was: "the index of the one indice the trader takes", Is: "the one index the trader takes"})
}

// nothingLeft fails when a candidate stayed beside the configuration.
func nothingLeft(folder string) error {
	left, err := filepath.Glob(filepath.Join(folder, ".config.candidate-*"))
	if len(left) > 0 {
		return errors.New("left there: " + strings.Join(left, ", "))
	}
	return err
}

func TestTwentyVersionsOfTheConfigurationAreKept(t *testing.T) {
	console, _ := made(t, nil)
	folder := t.TempDir()
	e := &editor.Editor{Path: filepath.Join(folder, "config.json"), Log: console.editor.Log}
	before, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	example, err := pyjson.Unmarshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path, before, 0o640); err != nil {
		t.Fatal(err)
	}
	for i := range 22 {
		if err := os.WriteFile(fmt.Sprintf("%s.bak-20261201-0800%02d", e.Path, i), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(e.Path+".bak-by-hand", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	save := func(minutes int64) {
		loaded, err := e.Load()
		if err != nil {
			t.Fatal(err)
		}
		config := loaded.Get("config").(*pyjson.Object)
		if err := catalog.Place(config, "admin.session_idle_minutes", minutes); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Save(config, loaded.Get("revision").(string), "", "saved"); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	save(31)
	save(32) // in the same second as the one before, most of the time: both keep the version they replace
	if ran, current := e.AsOf(started); current || string(pyjson.MustMarshal(ran, pyjson.Style{})) != string(pyjson.MustMarshal(example, pyjson.Style{})) {
		t.Error("what a service that started before the saves runs with is not the version they replaced")
	}

	kept, err := e.Backups()
	if err != nil {
		t.Fatal(err)
	}
	if last := kept[len(kept)-1].Get("name"); len(kept) != 20 || last != "config.json.bak-20261201-080004" {
		t.Errorf("%d versions kept, the oldest %s", len(kept), last)
	}
	for i, want := range []string{`"session_idle_minutes": 31`, string(before)} {
		content, err := os.ReadFile(filepath.Join(folder, kept[i].Get("name").(string)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), want) {
			t.Errorf("version %d kept is not the one that was replaced", i)
		}
	}
	for _, path := range []string{e.Path, filepath.Join(folder, kept[0].Get("name").(string))} {
		about, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if about.Mode().Perm() != 0o640 {
			t.Errorf("%s is %v, and was rw-r-----", path, about.Mode())
		}
	}
	if _, err := os.Stat(e.Path + ".bak-by-hand"); err != nil {
		t.Error("a file that is no version was taken off")
	}
	if saves := e.History(100); len(saves) != 2 {
		t.Errorf("%d saves written down, 2 made", len(saves))
	}
}

func TestTheSectionsAreReadAsPythonReadsThem(t *testing.T) {
	reference.Each(t, "own", func(c struct {
		Path    string `json:"path"`
		Section string `json:"section"`
		Refused string `json:"refused"`
		Read    string `json:"read"`
	}) error {
		section, err := pyjson.UnmarshalString(c.Section)
		if err != nil {
			return err
		}
		var read interface{ Object() *pyjson.Object }
		if c.Path == "admin.mcp" {
			read, err = endpoint.LimitsFrom(section)
		} else {
			read, err = agent.SettingsFrom(section)
		}
		said := ""
		if err != nil {
			said = err.Error()
		}
		if said != c.Refused {
			return reference.Different(c.Path+" "+c.Section, said, c.Refused)
		}
		if err == nil {
			if got := written(t, read.Object()); got != c.Read {
				return reference.Different(c.Path+" "+c.Section, got, c.Read)
			}
		}
		return nil
	})
}

// Where the services connect is changed on the server alone: a save that changes, adds or takes off such a setting is refused
// and leaves nothing, an older version put back leaves them as they are, and of two saves made from one version one is taken.
func TestWhereTheServicesConnectIsNotAPagesToChange(t *testing.T) {
	console, _ := made(t, nil)
	folder := t.TempDir()
	e := &editor.Editor{Path: filepath.Join(folder, "config.json"), Checks: console.editor.Checks, Log: console.editor.Log}
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path, example, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := func() (*pyjson.Object, string) {
		found, err := e.Load()
		if err != nil {
			t.Fatal(err)
		}
		return found.Get("config").(*pyjson.Object), found.Get("revision").(string)
	}
	for _, path := range editor.Protected() {
		sent, revision := loaded()
		if err := catalog.Place(sent, path, "http://elsewhere.example:81"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Save(sent, revision, "", "saved"); !refuse.Is(err, refuse.Invalid) || !strings.Contains(err.Error(), "only be changed on the server") {
			t.Errorf("%s changed: %v", path, err)
		}
		if _, err := e.Preview(sent, nil); !refuse.Is(err, refuse.Invalid) {
			t.Errorf("%s changed, previewed: %v", path, err)
		}
		sent, revision = loaded()
		above, last := path[:strings.LastIndexByte(path, '.')], path[strings.LastIndexByte(path, '.')+1:]
		var node any = sent
		for step := range strings.SplitSeq(above, ".") {
			node = node.(*pyjson.Object).Get(step)
		}
		had := node.(*pyjson.Object).Has(last)
		if had {
			node.(*pyjson.Object).Delete(last)
		} else {
			node.(*pyjson.Object).Set(last, "added")
		}
		if _, err := e.Save(sent, revision, "", "saved"); !refuse.Is(err, refuse.Invalid) {
			t.Errorf("%s added or taken off (it was there: %t): %v", path, had, err)
		}
	}
	if content, _ := os.ReadFile(e.Path); string(content) != string(example) {
		t.Error("a refused save changed the file")
	}
	if kept, err := e.Backups(); err != nil || len(kept) != 0 {
		t.Errorf("a refused save left %d versions, %v", len(kept), err)
	}

	// An older version that names another address for a service: the file's stays.
	older := strings.Replace(string(example), "http://web_server1:80", "http://elsewhere.example", 1)
	if older == string(example) {
		t.Fatal("the example names its web server otherwise")
	}
	note := "config.json.bak-20261201-080000"
	if err := os.WriteFile(filepath.Join(folder, note), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	_, revision := loaded()
	if _, err := e.Restore(note, revision, ""); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(e.Path); strings.Contains(string(content), "elsewhere.example") {
		t.Error("an older version brought its address back")
	}

	first, revision := loaded()
	second, _ := loaded()
	errs := make(chan error, 2)
	for i, sent := range []*pyjson.Object{first, second} {
		if err := catalog.Place(sent, "admin.session_idle_minutes", int64(40+i)); err != nil {
			t.Fatal(err)
		}
		go func() {
			_, err := e.Save(sent, revision, "", "saved")
			errs <- err
		}()
	}
	one, other := <-errs, <-errs
	if one != nil {
		one, other = other, one
	}
	if one != nil || !refuse.Is(other, refuse.NotPossible) {
		t.Errorf("two saves from one version: %v and %v", one, other)
	}
}

// pagesOnly are the parameters whose bounds only the page holds to: the services read them without refusing other values.
var pagesOnly = []string{
	"trade.rules[risk_management].rule_config.cooldown_after_loss_minutes", "trade.rules[risk_management].rule_config.max_trades_per_day",
	"trade.config.buying_power.reserve_cash_percent", "trade.config.buying_power.balance_cache_max_age_seconds",
	"trade.config.position_sizing.confidence_scaling.default_confidence", "trade.config.position_sizing.confidence_scaling.min_confidence_threshold",
	"trade.config.turbo_cache.ttl_seconds", "trade.config.signal_polling.interval_ms", "trade.config.signal_polling.long_poll_wait_ms",
	"trade.config.signal_polling.startup_replay_max_age_seconds", "trade.config.signal_polling.request_timeout_seconds",
	"trade.config.general.streaming.refresh_rate_ms", "trade.config.general.streaming.reconnect_delay_seconds",
	"trade.config.general.streaming.max_reconnect_delay_seconds", "trade.config.general.streaming.reauth_interval_seconds",
	"trade.config.general.streaming.reconcile_interval_seconds", "trade.config.general.streaming.live_value_interval_seconds",
	"trade.config.general.keep_warm_interval_seconds", "reporting.signal_silence_minutes",
}

// What the page offers to change is what the editor takes, and a value at a bound of the catalog is taken while one beyond it
// is refused.
func TestTheCatalogAndTheEditorSayTheSame(t *testing.T) {
	console, _ := made(t, nil)
	folder := t.TempDir()
	e := &editor.Editor{Path: filepath.Join(folder, "config.json"), Checks: console.editor.Checks, Log: console.editor.Log}
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path, example, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := e.Load()
	if err != nil {
		t.Fatal(err)
	}
	under := func(path string, listed any) bool {
		plain := regexp.MustCompile(`\[[^\]]*\]`).ReplaceAllString(path, "")
		return slices.ContainsFunc(listed.([]string), func(prefix string) bool { return plain == prefix || strings.HasPrefix(plain, prefix+".") })
	}
	// Bounds that another parameter narrows.
	narrowed := func(path, side string) bool {
		return strings.HasSuffix(path, ".trading_start_hour") && side == "most" || strings.HasSuffix(path, ".trading_end_hour") && side == "least" ||
			strings.HasSuffix(path, ".risky_trading_start_hour") || path == "trade.config.turbo_preference.price_range.max" && side == "least"
	}
	bounded := 0
	for _, param := range catalog.Params() {
		switch {
		case under(param.Path, loaded.Get("protected_paths")):
			if param.Access == catalog.Editable {
				t.Errorf("%s is protected, and offered to change", param.Path)
			}
		case !under(param.Path, loaded.Get("editable_paths")):
			if param.Access == catalog.Editable {
				t.Errorf("%s is offered to change, and the editor does not take it", param.Path)
			}
			continue
		}
		least, most, has := param.Bounds()
		if param.Access != catalog.Editable || !has || param.Kind != "int" && param.Kind != "number" {
			continue
		}
		step := 0.5
		if param.Kind == "int" {
			step = 1
		}
		for side, bound := range map[string]float64{"least": least, "most": most} {
			if math.IsInf(bound, 0) || math.IsNaN(bound) || narrowed(param.Path, side) {
				continue
			}
			for _, beyond := range []bool{false, true} {
				if beyond && slices.Contains(pagesOnly, param.Path) {
					continue
				}
				value := bound
				if beyond && side == "least" {
					value -= step
				} else if beyond {
					value += step
				}
				sent := byTheBrowser(loaded.Get("config")).(*pyjson.Object)
				var given any = value
				if param.Kind == "int" {
					given = int64(value)
				}
				if err := catalog.Place(sent, param.Path, given); err != nil {
					t.Fatal(err)
				}
				bounded++
				if _, err := e.Preview(sent, nil); (err != nil) != beyond || err != nil && !refuse.Is(err, refuse.Invalid) {
					t.Errorf("%s at %v (beyond its bounds: %t): %v", param.Path, value, beyond, err)
				}
			}
		}
	}
	if bounded < 50 {
		t.Errorf("only %d bounds asked", bounded)
	}
}

// A trailing stop that the day's target comes before may be kept so on purpose: it is said when a save changes one of the
// settings it rests on, and not at each other save. A new WATA is installed with none.
func TestWhatMayBeMeantIsOnlySaidToWhoChangesIt(t *testing.T) {
	console, _ := made(t, nil)
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	e := &editor.Editor{Path: filepath.Join(t.TempDir(), "config.json"), Checks: console.editor.Checks, Log: console.editor.Log}
	const (
		trailing = "trade.config.position_management.performance_thresholds.trailing_stop."
		target   = "trade.rules[day_trading].rule_config.percent_profit_wanted_per_days"
	)
	type set map[string]any
	for _, c := range []struct {
		name             string
		installed, saved set
		said             bool
	}{
		{"as installed", nil, set{"admin.session_idle_minutes": int64(45)}, false},
		{"switched on", nil, set{trailing + "enabled": true}, true},
		{"switched on lower", nil, set{trailing + "enabled": true, trailing + "activation_percent": 1.5}, false},
		{"there already", set{trailing + "enabled": true}, set{"admin.session_idle_minutes": int64(45)}, false},
		{"there already, its target changed", set{trailing + "enabled": true}, set{target: 2.5}, true},
		{"there already, put above it", set{trailing + "enabled": true}, set{target: int64(6)}, false},
	} {
		decoded, err := pyjson.Unmarshal(example)
		if err != nil {
			t.Fatal(err)
		}
		file := decoded.(*pyjson.Object)
		for path, value := range c.installed {
			if err := catalog.Place(file, path, value); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(e.Path, []byte(written(t, file)), 0o600); err != nil {
			t.Fatal(err)
		}
		sent := editor.Masked(file).(*pyjson.Object)
		for path, value := range c.saved {
			if err := catalog.Place(sent, path, value); err != nil {
				t.Fatal(err)
			}
		}
		preview, err := e.Preview(sent, nil)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if said := strings.Contains(written(t, preview.Get("warnings")), "the target sells a position first"); said != c.said {
			t.Errorf("%s: said is %t", c.name, said)
		}
	}
}

// What the Python does wrong and the Go does not (docs/go-port/README.md): rules it cannot read are none live to it, and
// their engine is restarted in the middle of the day.
func TestSignalRulesThatCannotBeReadAreNotSaidToBeNone(t *testing.T) {
	folder := t.TempDir()
	c := &console{Settings: &Settings{Scripts: folder}}
	if live, read := c.liveRules(); live != 0 || !read {
		t.Errorf("before the first rule: %d, %v", live, read)
	}
	for text, want := range map[string]int{`{"rules": [{"mode": "live", "indice": "us100"}, {"mode": "shadow"}]}`: 1, `{"rules": []}`: 0, `{"rules": [`: -1, "": -1, "[]": -1, `{"rules": null}`: -1} {
		if err := os.WriteFile(filepath.Join(folder, "rules.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if live, read := c.liveRules(); read != (want >= 0) || read && live != want {
			t.Errorf("%s: %d live, %v", text, live, read)
		}
	}
}

// The bounds that the page offers are those of a save: at a bound a value is taken, and past it refused.
func TestThePagesBoundsAreThoseOfASave(t *testing.T) {
	console, _ := made(t, nil)
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, example, 0o600); err != nil {
		t.Fatal(err)
	}
	e := &editor.Editor{Path: path, Checks: console.editor.Checks, Log: console.editor.Log}
	taken := func(at string, value any) bool {
		sent, err := pyjson.Unmarshal(example)
		if err != nil {
			t.Fatal(err)
		}
		if err := catalog.Place(sent.(*pyjson.Object), at, value); err != nil {
			t.Fatal(err)
		}
		_, err = e.Preview(sent.(*pyjson.Object), nil)
		if err != nil && !refuse.Is(err, refuse.Invalid) {
			t.Fatal(at, err)
		}
		return err == nil
	}
	const hours, polling, streaming = "trade.rules[market_hours].rule_config.", "trade.config.signal_polling.", "trade.config.general.streaming."
	// Narrowed by another parameter, which they are checked against.
	narrowed := []string{
		hours + "trading_start_hour most", hours + "trading_end_hour least", hours + "risky_trading_start_hour least",
		hours + "risky_trading_start_hour most", "trade.config.turbo_preference.price_range.max least",
	}
	// Held to by the page alone: the services read these without refusing another value.
	thePages := []string{
		"trade.rules[risk_management].rule_config.cooldown_after_loss_minutes", "trade.rules[risk_management].rule_config.max_trades_per_day",
		"trade.config.buying_power.reserve_cash_percent", "trade.config.buying_power.balance_cache_max_age_seconds",
		"trade.config.position_sizing.confidence_scaling.default_confidence", "trade.config.position_sizing.confidence_scaling.min_confidence_threshold",
		"trade.config.turbo_cache.ttl_seconds", polling + "interval_ms", polling + "long_poll_wait_ms", polling + "startup_replay_max_age_seconds",
		polling + "request_timeout_seconds", streaming + "refresh_rate_ms", streaming + "reconnect_delay_seconds",
		streaming + "max_reconnect_delay_seconds", streaming + "reauth_interval_seconds", streaming + "reconcile_interval_seconds",
		streaming + "live_value_interval_seconds", "trade.config.general.keep_warm_interval_seconds", "reporting.signal_silence_minutes",
	}
	tried := 0
	for _, param := range catalog.Object().Objects("params") {
		at, kind := param.Text("path"), param.Text("kind")
		if param.Text("access") != catalog.Editable || kind != "int" && kind != "number" {
			continue
		}
		for side, beyond := range map[string]float64{"least": -1, "most": 1} {
			bound, bounded := pyjson.Number(param.Get(map[string]string{"least": "minimum", "most": "maximum"}[side]))
			if !bounded || slices.Contains(narrowed, at+" "+side) {
				continue
			}
			value := func(number float64) any {
				if kind == "int" {
					return int64(number)
				}
				return number
			}
			if kind == "number" {
				beyond /= 2
			}
			tried++
			if !taken(at, value(bound)) {
				t.Errorf("%s: %v, its bound on the page, is refused", at, bound)
			}
			if !slices.Contains(thePages, at) && taken(at, value(bound+beyond)) {
				t.Errorf("%s: %v, past its bound on the page, is taken", at, bound+beyond)
			}
		}
	}
	if tried < 150 {
		t.Errorf("%d bounds were tried", tried)
	}
}
