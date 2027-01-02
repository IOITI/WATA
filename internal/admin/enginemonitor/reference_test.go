package enginemonitor

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

type section struct{ object any }

func (s section) Value(path string) any {
	if path == "trade.config.ta_engine" {
		return s.object
	}
	return nil
}

// read is a question's JSON as the console holds it, its moments, {"@": ...}, as the database gives them.
func read(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return held(t, value)
}

func held(t *testing.T, value any) any {
	switch value := value.(type) {
	case string:
		// The questions write a float as Python's float.hex().
		if strings.HasPrefix(strings.TrimPrefix(value, "-"), "0x") {
			x, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
	case *pyjson.Object:
		if text, is := value.Get("@").(string); is && value.Len() == 1 {
			at, _, err := pytime.Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			return at
		}
		made := &pyjson.Object{}
		for key, one := range value.All() {
			made.Set(key, held(t, one))
		}
		return made
	case []any:
		made := make([]any, len(value))
		for i, one := range value {
			made[i] = held(t, one)
		}
		return made
	}
	return value
}

func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	found, _ := read(t, raw).(*pyjson.Object)
	return found
}

func objects(value any) []*pyjson.Object {
	list, _ := value.([]any)
	found := []*pyjson.Object{}
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

type watching struct {
	Section   json.RawMessage `json:"section"`
	ShadowDay int             `json:"shadow_day"`
	Rules     json.RawMessage `json:"rules"`
	States    json.RawMessage `json:"states"`
	Zone      string          `json:"zone"`
}

func (q watching) watched(t *testing.T) Watched {
	t.Helper()
	settings, err := pine.ReadEngineSettings(section{read(t, q.Section)})
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation(q.Zone)
	if err != nil {
		t.Fatal(err)
	}
	return Watched{Settings: settings, ShadowDay: q.ShadowDay, Rules: object(t, q.Rules), States: object(t, q.States), Zone: zone}
}

func same(t *testing.T, asked string, got any, want json.RawMessage) error {
	t.Helper()
	value := read(t, want)
	// As the web writes an answer: a moment as its text.
	answered := pyjson.Style{Default: func(value any) (any, error) { return pytime.ISO(value.(time.Time)), nil }}
	a, b := reference.Uncounted(string(pyjson.MustMarshal(got, answered))), string(pyjson.MustMarshal(value, pyjson.Style{}))
	if a == b {
		return nil
	}
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(0, i-120)
	return reference.Different(asked, "…"+a[from:min(len(a), i+120)], "…"+b[from:min(len(b), i+120)])
}

func moment(t *testing.T, text string) time.Time {
	t.Helper()
	at, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestTheNowPanelIsPythons(t *testing.T) {
	type question struct {
		watching
		State   json.RawMessage `json:"state"`
		Recent  json.RawMessage `json:"recent"`
		Now     string          `json:"now"`
		Want    json.RawMessage `json:"want"`
		Warning string          `json:"warning"`
	}
	reference.Each(t, "now", func(q question) error {
		w := q.watched(t)
		given := object(t, q.Recent)
		ticks, _ := given.Get("ticks").(*pyjson.Object)
		last, _ := given.Get("last_tick").(*pyjson.Object)
		recent := Recent{
			LastTick: last, KeptSince: given.Get("kept_since"), Ticks: ticks, Runs: objects(given.Get("runs")),
			Deferred: objects(given.Get("deferred")), Checks: objects(given.Get("checks")), Signals: objects(given.Get("signals")),
		}
		if recent.Ticks == nil {
			recent.Ticks = &pyjson.Object{}
		}
		answer, err := w.Now(object(t, q.State), recent, moment(t, q.Now))
		if err != nil {
			return err
		}
		checks, err := w.Checks(recent)
		if err != nil {
			return err
		}
		if got := reference.Uncounted(HealthWarning(checks)); got != q.Warning {
			return reference.Different("warning", got, q.Warning)
		}
		return same(t, "now", answer, q.Want)
	}, reference.Renamed{Was: "processs", Is: "processes"})
}

func TestAPeriodsPageIsPythons(t *testing.T) {
	type question struct {
		watching
		Days     int64           `json:"days"`
		Hours    int64           `json:"hours"`
		Periods  []int64         `json:"periods"`
		Refused  bool            `json:"refused"`
		Asked    int64           `json:"asked"`
		Bucket   int64           `json:"bucket"`
		Start    string          `json:"start"`
		End      string          `json:"end"`
		Rule     *string         `json:"rule"`
		State    json.RawMessage `json:"state"`
		Measures json.RawMessage `json:"measures"`
		Want     json.RawMessage `json:"want"`
	}
	reference.Each(t, "page", func(q question) error {
		if got := Periods(q.Days); !slices.Equal(got, q.Periods) {
			return reference.Different("periods", got, q.Periods)
		}
		hours, err := PeriodOf(q.Hours, q.Days)
		if q.Refused {
			if err == nil {
				return reference.Different("period", hours, "a refusal")
			}
			return nil
		}
		if err != nil {
			return err
		}
		// The question's hours are those shown.
		if hours != q.Asked {
			return reference.Different("period", hours, q.Asked)
		}
		w := q.watched(t)
		end := moment(t, q.End)
		if got := BucketOf(hours); got != q.Bucket {
			return reference.Different("bucket", got, q.Bucket)
		}
		start := PeriodStart(end, hours, q.Bucket)
		if !start.Equal(moment(t, q.Start)) {
			return reference.Different("start", start, q.Start)
		}
		given := object(t, q.Measures)
		of := func(key string) []*pyjson.Object { return objects(given.Get(key)) }
		measures := Measures{
			KeptSince: given.Get("kept_since"), Ticks: of("ticks"), RunsByBucket: of("runs_by_bucket"),
			SignalsByBucket: of("signals_by_bucket"), Rules: of("rules"), Deferred: of("deferred"), Checks: of("checks"),
			LeftContinued: of("left_continued"), Signals: of("signals"), Steps: of("steps"), Slowest: of("slowest"),
			Trader: of("trader"), Results: of("results"),
		}
		span := Span{Hours: hours, Days: q.Days, Bucket: q.Bucket, Start: start, End: end, Rule: q.Rule}
		return same(t, "page", w.Page(span, object(t, q.State), measures), q.Want)
	})
}
