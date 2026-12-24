package pine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// candle is a bar as the runner is given it.
func candle(value any) bars.Candle {
	list := value.([]any)
	price := func(i int) float64 {
		x, _ := pyjson.Number(list[i])
		return x
	}
	return bars.Candle{OpenTime: list[0].(int64), OHLC: bars.OHLC{Open: price(1), High: price(2), Low: price(3), Close: price(4)},
		Volume: list[5].(int64), CloseTime: list[6].(int64)}
}

func textOrNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func floatOrNull(x *float64) any {
	if x == nil {
		return nil
	}
	return *x
}

func TestWhatTheAlertsOfABarBecome(t *testing.T) {
	reference.Each(t, "signals", func(c struct {
		Rule, Alerts, Bar, Plots         string
		Now                              reference.Float
		Sources                          []string
		EveryAlert                       bool `json:"every_alert"`
		Candidates, Settled, Sent, Reads string
	}) error {
		program := Program{Rule: ReadRule(parsed(t, c.Rule).(*pyjson.Object)), Source: c.Sources[0], LibrarySources: c.Sources[1:]}
		bar, now := candle(parsed(t, c.Bar)), pytime.FromTimestamp(float64(c.Now), time.UTC)
		plots := parsed(t, c.Plots).(*pyjson.Object)
		asked := c.Alerts + " under " + c.Rule
		var found, settled, sent []any
		var candidates []*Candidate
		for _, one := range parsed(t, c.Alerts).([]any) {
			candidate := program.Interpret(ReadAlert(one.(*pyjson.Object)), bar, plots, now)
			if candidate == nil {
				found = append(found, nil)
				continue
			}
			candidates = append(candidates, candidate)
			title := any(nil)
			if candidate.Title != nil {
				title = *candidate.Title
			}
			found = append(found, []any{candidate.Key, title, candidate.Message, textOrNull(string(candidate.Action)),
				floatOrNull(candidate.Confidence), textOrNull(candidate.Detail)})
		}
		Settle(candidates)
		for _, one := range candidates {
			settled = append(settled, []any{textOrNull(string(one.Action)), textOrNull(one.Detail)})
			if one.Action != "" {
				sent = append(sent, program.Payload(one, time.UnixMilli(bar.CloseTime), now))
			}
		}
		for _, compared := range []struct {
			what string
			got  any
			want string
		}{
			{"the candidates of ", found, c.Candidates}, {"settled, ", settled, c.Settled}, {"sent for ", sent, c.Sent},
			{"what is read by ", program.Reads(c.EveryAlert).Object(), c.Reads},
		} {
			if err := (Answer{Want: compared.want}).against(compared.what+asked, compared.got, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// A script chooses its messages, and an engine reads them between two bars.
func TestAMessageMadeToTakeLongDoesNot(t *testing.T) {
	rule := Rule{Asset: Asset{Capital, "US100"}, AlertCalls: Message}
	begun := time.Now()
	for _, message := range []string{"{{" + strings.Repeat(" ", 200_000), strings.Repeat("{{"+strings.Repeat(" ", 1_000)+"x", 200)} {
		if filled := rule.fill(message, bars.Candle{}, nil, begun); filled != message {
			t.Errorf("a message of %d characters came back as one of %d", len(message), len(filled))
		}
	}
	if took := time.Since(begun); took > 30*time.Second { // read again from each of its spaces, it would be minutes
		t.Errorf("it took %s", took)
	}
}

// folderOf writes a folder of scripts, by their ids, and its rules when there are any.
func folderOf(t *testing.T, scripts map[string]string, rules *string) *Rules {
	t.Helper()
	folder := t.TempDir()
	for id, source := range scripts {
		path := filepath.Join(folder, "scripts", id, "v0001.pine")
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	store := NewRules(NewScripts(folder))
	if rules != nil {
		if err := os.WriteFile(store.path, []byte(*rules), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestTheRulesOfAFolderAsTheEngineRunsThem(t *testing.T) {
	reference.Each(t, "programs", func(c struct {
		Rules   *string
		Scripts map[string]string
		Want    string
	}) error {
		store := folderOf(t, c.Scripts, c.Rules)
		found, err := store.Programs()
		ready, errors := []any{}, &pyjson.Object{}
		for _, program := range found.Ready {
			inputs, sources, days := &pyjson.Object{}, []string{digest(program.Source)[:8]}, any(nil)
			for _, input := range program.Inputs {
				inputs.Set(input.ID, input.Value)
			}
			for _, source := range program.LibrarySources {
				sources = append(sources, digest(source)[:8])
			}
			if program.HistoryDays != nil {
				days = *program.HistoryDays
			}
			ready = append(ready, []any{program.ID, program.Name, string(program.Mode), program.Asset.Key, program.Ticker().String(),
				program.Timeframe(), days, inputs, sources, digest(program.RunKey())[:8]})
		}
		for _, refused := range found.Refused {
			errors.Set(refused.ID, strings.ReplaceAll(refused.Why, filepath.Dir(store.path), "<folder>"))
		}
		contested := []string{}
		for indice, is := range found.Contested {
			if is {
				contested = append(contested, indice)
			}
		}
		slices.Sort(contested)
		asked := "no file"
		if c.Rules != nil {
			asked = *c.Rules
		}
		return Answer{Want: c.Want}.against(asked, pyjson.Obj("rules", ready, "errors", errors, "contested", contested), err)
	})
}

func TestTheRulesAreReadAgainOnceTheirFileChanges(t *testing.T) {
	read := func(watched *Watched, want int) []*Program {
		t.Helper()
		found, err := watched.Programs()
		if err != nil || len(found.Ready) != want {
			t.Fatalf("%d rules, %v: %v, where %d are awaited", len(found.Ready), found.Refused, err, want)
		}
		return found.Ready
	}
	source := "//@version=6\nindicator('x')\n"
	rules := func(names ...string) string {
		var all []any
		for i, name := range names {
			all = append(all, pyjson.Obj("id", strings.Repeat(string(rune('0'+i)), 12), "name", name, "asset", Asset{Capital, "US100"}.Object(),
				"side", "bid", "bars", Bars{Kind: RangeBars, Ticks: 60}.Object(), "script", Pin{ID: "aaaaaaaaaaaa", Version: 1, SHA256: digest(source)}.Object(),
				"libraries", []any{}, "inputs", []any{}, "alerts", []any{}, "alert_calls", "message", "indice", "us100", "mode", "live"))
		}
		return string(pyjson.MustMarshal(pyjson.Obj("rules", all), pyjson.Style{}))
	}
	store := folderOf(t, map[string]string{"aaaaaaaaaaaa": source}, nil)
	write := func(text string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(store.path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(store.path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	watched, begun := store.Watch(), time.Now().Truncate(time.Second)
	read(watched, 0) // there is no file yet

	write(rules("Trend"), begun)
	first := read(watched, 1)
	if again := read(watched, 1); again[0] != first[0] {
		t.Error("the rules were read again, their file being the same")
	}
	is := func(name, why string) {
		t.Helper()
		if again := read(watched, 1); again[0].Name != name {
			t.Errorf("the rule is still %s, %s", again[0].Name, why)
		}
	}
	write(rules("Range"), begun.Add(time.Microsecond))
	is("Range", "a file of the same size being written since")
	write(rules("Cross of two"), begun.Add(time.Microsecond))
	is("Cross of two", "a file of the same time being longer")
	// As the admin writes it: whole beside, then in its place.
	path := store.path
	store.path += ".part"
	write(rules("Turn at once"), begun.Add(time.Microsecond))
	if err := os.Rename(store.path, path); err != nil {
		t.Fatal(err)
	}
	store.path = path
	is("Turn at once", "another file of the same size and time being in its place")
	// Two of them are live on one indice.
	write(rules("Cross", "Trend"), begun)
	if found, err := watched.Programs(); err != nil || !found.Contested["us100"] {
		t.Errorf("the indice is not contested: %v, %v", found.Contested, err)
	}
	// Not one that can be read: the next look reads it, as soon as it can.
	if err := os.Remove(store.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(store.path, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := watched.Programs(); err == nil {
		t.Error("a folder was read as the rules")
	}
	if err := os.Remove(store.path); err != nil {
		t.Fatal(err)
	}
	read(watched, 0)
}
