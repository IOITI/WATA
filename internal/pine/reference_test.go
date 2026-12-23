package pine

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// parsed is a document of a question.
func parsed(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return value
}

// Answer is what Python gave: a document as json.dumps writes it, or an exception.
type Answer struct {
	Want  string
	Error string
}

// names are Python's names of the refusals.
var names = map[string]error{
	"ScriptNotFound": ErrNotFound, "InvalidScript": ErrInvalid, "ScriptConflict": ErrConflict,
	"RuleNotFound": ErrNotFound, "InvalidRule": ErrInvalid, "RuleConflict": ErrConflict,
}

// against says how a value, or an error, differs from Python's.
func (a Answer) against(asked string, got any, err error) error {
	if a.Error != "" {
		name, said, _ := strings.Cut(a.Error, ": ")
		if err == nil || err.Error() != said {
			return reference.Different(asked, err, a.Error)
		}
		if kind := names[name]; kind != nil && !errors.Is(err, kind) {
			return reference.Different(asked, fmt.Sprintf("%T", err), name)
		}
		return nil
	}
	if err != nil {
		return reference.Different(asked, err, a.Want)
	}
	written, err := pyjson.Marshal(got, pyjson.Style{})
	if err != nil || string(written) != a.Want {
		return reference.Different(asked, string(written), a.Want)
	}
	return nil
}

// given is a configuration that holds what a question gives it.
type given struct{ *pyjson.Object }

func (g given) Value(path string) any { return g.Get(path) }

func (s EngineSettings) object() *pyjson.Object {
	seconds := func(d time.Duration) int { return int(d / time.Second) }
	minute, _ := RestartMinute(s.RestartTime)
	return pyjson.Obj("enabled", s.Enabled, "history_days", s.HistoryDays, "restart_time", s.RestartTime,
		"max_signal_age_seconds", seconds(s.MaxSignalAge), "stale_feed_seconds", seconds(s.StaleFeed),
		"run_timeout_seconds", seconds(s.RunTimeout), "runner_memory_mb", s.RunnerMemory,
		"shadow_runner_memory_mb", s.ShadowRunnerMemory, "shadow_seconds_per_tick", seconds(s.ShadowTime),
		"rules_path", EngineFolder, "node_path", Node, "service_url", s.WebServer,
		"request_timeout_seconds", seconds(s.RequestTimeout), "monitoring_days", s.MonitoringDays, "restart_minute", minute)
}

func TestTheEnginesSettings(t *testing.T) {
	reference.Each(t, "settings", func(c struct {
		Config string
		Answer
	}) error {
		config, _ := parsed(t, c.Config).(*pyjson.Object)
		settings, err := ReadEngineSettings(given{config})
		if err != nil && settings != DefaultEngineSettings() {
			return fmt.Errorf("%s: refused, and yet %+v", c.Config, settings)
		}
		return c.against(c.Config, settings.object(), err)
	})
}

func TestTickers(t *testing.T) {
	reference.Each(t, "ticker", func(c struct {
		Text string
		Want []any
	}) error {
		ticker, is := ParseTicker(c.Text)
		var got []any
		if is {
			got = []any{ticker.Asset.String(), string(ticker.Side), float64(ticker.Ticks), ticker.String()}
		}
		if !reflect.DeepEqual(got, c.Want) {
			return reference.Different(c.Text, got, c.Want)
		}
		return nil
	})
}

func TestTimeframes(t *testing.T) {
	reference.Each(t, "timeframe", func(c struct {
		Text   string
		Want   *int64
		Length int64
		Name   string
	}) error {
		seconds, is := TimeframeSeconds(c.Text)
		if is != (c.Want != nil) || is && seconds != *c.Want {
			return reference.Different(c.Text, seconds, c.Want)
		}
		if name := TimeframeName(c.Length); name != c.Name {
			return reference.Different(fmt.Sprint(c.Length), name, c.Name)
		}
		return nil
	})
}

func TestWhatIsGivenToARule(t *testing.T) {
	reference.Each(t, "checked", func(c struct {
		What, Given string
		Answer
	}) error {
		var got any
		var err error
		switch given := parsed(t, c.Given); c.What {
		case "asset":
			var asset Asset
			asset, err = CheckAsset(given)
			got = asset.Object()
		case "bars":
			var bars Bars
			bars, err = CheckBars(given)
			got = bars.Object()
		case "history_days":
			var days *int
			if days, err = CheckHistoryDays(given); days != nil {
				got = *days
			}
		case "inputs":
			var inputs []Input
			inputs, err = CheckInputs(given)
			got = objects(inputs)
		case "alerts":
			var alerts []Mapping
			alerts, err = CheckAlerts(given)
			got = objects(alerts)
		}
		return c.against(c.What+" "+c.Given, got, err)
	})
}

func TestWhatASourceDeclares(t *testing.T) {
	reference.Each(t, "facts", func(c struct {
		Source, Code string
		Answer
	}) error {
		if code := WithoutComments(c.Source); code != c.Code {
			return reference.Different(c.Source, code, c.Code)
		}
		facts, err := ReadFacts(c.Source)
		object := &pyjson.Object{}
		facts.set(object)
		return c.against(c.Source, object, err)
	})
	facts, err := ReadFacts("//@version=6\nindicator('x')\nimport A/B/" + strings.Repeat("9", 30))
	if err != nil || facts.Imports[0].Version != math.MaxInt {
		t.Errorf("a version past an int: %v, %v", facts, err)
	}
	large := "//@version=6\nindicator('x')\n" + strings.Repeat("//", maxSourceBytes/2)
	if _, err := ReadFacts(large[:maxSourceBytes]); err != nil {
		t.Errorf("a source of 256 KB: %v", err)
	}
	if _, err := ReadFacts(large[:maxSourceBytes+1]); err == nil || err.Error() != "A script is 256 KB at most" {
		t.Errorf("a source over 256 KB: %v", err)
	}
}

func TestBarsInAWord(t *testing.T) {
	for want, bars := range map[string]Bars{"45S": {Kind: TimeBars, Timeframe: "45S"}, "R60": {Kind: RangeBars, Ticks: 60}} {
		if got := bars.Label(); got != want {
			t.Errorf("%v: %s, not %s", bars, got, want)
		}
	}
}

func TestARuleGivenOtherInputs(t *testing.T) {
	rule := Rule{Name: "R", Inputs: []Input{{ID: "in_0", Value: int64(14)}, {ID: "in_3", Variable: "len", Value: 2.5}, {ID: "in_7", Value: true}}}
	changed := rule.WithInputs(Input{ID: "in_3", Value: 3.5}, Input{ID: "in_9", Value: "close"})
	var got []string
	for _, input := range changed.Inputs {
		got = append(got, fmt.Sprint(input.ID, input.Variable, input.Value))
	}
	if want := []string{"in_014", "in_7true", "in_33.5", "in_9close"}; !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
	if rule.Inputs[1].Value != 2.5 || len(rule.Inputs) != 3 || changed.Name != "R" {
		t.Errorf("the rule itself changed: %v", rule)
	}
}

func TestARestartTimeTypedByHand(t *testing.T) {
	reference.Each(t, "restart_times", func(c struct {
		Clock, Refused string
		Want           int
	}) error {
		minute, err := RestartMinute(c.Clock)
		said := ""
		if err != nil {
			said = err.Error()
		}
		if minute != c.Want || said != c.Refused {
			return reference.Different(fmt.Sprintf("%q", c.Clock), fmt.Sprint(minute, said), fmt.Sprint(c.Want, c.Refused))
		}
		return nil
	})
}
