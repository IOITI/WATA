package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/reference"
)

func TestMain(m *testing.M) { runnertest.Main(m) }

// parsed is a document of a question.
func parsed(t testing.TB, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return value
}

func object(t testing.TB, text string) *pyjson.Object {
	t.Helper()
	return parsed(t, text).(*pyjson.Object)
}

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// short is a text as a question keeps it.
func short(text string) string {
	if len([]rune(text)) <= 400 {
		return text
	}
	return "sha256 " + digest([]byte(text))
}

// a walk is the seed of some ten-second bars, when they begin, how many they are, what one unit is divided by, how far a
// price moves and how many in a hundred come after a hole. conformance/reference/pine_replay.py makes the same.
type walk [6]int64

func (w walk) rows() bars.Rows {
	draw := pyrand.New(w[0])
	start, scale, move, holes := w[1], w[3], int(w[4]), float64(w[5])
	price := 20_000*scale + int64(draw.Below(int(10_000*scale)))
	var rows bars.Rows
	for range w[2] {
		if draw.Float64() < holes/100 {
			start += 10 + 10*int64(draw.Below(299))
		}
		opened := price + int64(draw.Below(2*move+1)-move)
		price = opened + int64(draw.Below(2*move+1)-move)
		high := max(opened, price) + int64(draw.Below(move+1))
		low := min(opened, price) - int64(draw.Below(move+1))
		spread := 1 + int64(draw.Below(int(2*scale)))
		of := func(more int64) bars.OHLC {
			at := func(price int64) float64 { return float64(price+more) / float64(scale) }
			return bars.OHLC{Open: at(opened), High: at(high), Low: at(low), Close: at(price)}
		}
		none := bars.Missing()
		ask := bars.OHLC{Open: none, High: none, Low: none, Close: none}
		if draw.Float64() < 0.9 {
			ask = of(spread)
		}
		rows.Add(start, of(0), ask, int64(draw.Below(90)))
		start += 10
	}
	return rows
}

// walked are the bars of a few assets, in the place of what WATA recorded.
type walked map[string]history.Recording

func (w walked) Bars(_ context.Context, provider, key string, start, end int64) (history.Recording, error) {
	recorded, there := w[provider+"/"+key]
	if !there {
		return history.Recording{}, fmt.Errorf("Nothing was recorded of %s/%s", provider, key)
	}
	recorded.Rows = recorded.Between(start, end)
	return recorded, nil
}

func TestTheEnginesDays(t *testing.T) {
	type question struct {
		Start, End int64
		Restart    int
		Want       [][2]int64
	}
	reference.Each(t, "days", func(c question) error {
		var got [][2]int64
		for _, day := range EngineDays(Span{c.Start, c.End}, c.Restart) {
			got = append(got, [2]int64{day.Start, day.End})
		}
		if !slices.Equal(got, c.Want) {
			return reference.Different(fmt.Sprint(c.Start, c.End, c.Restart), got, c.Want)
		}
		return nil
	})
}

// chart is one as a rule's file writes it.
type chart struct {
	Type, Timeframe string
	Ticks           int
}

func (c chart) bars() pine.Bars {
	return pine.Bars{Kind: c.Type, Timeframe: c.Timeframe, Ticks: c.Ticks}
}

func TestADayOfTooManyBarsIsRefusedInPythonsWords(t *testing.T) {
	type question struct {
		Chart    chart
		Decimals int
		Want     string
	}
	reference.Each(t, "refusals", func(c question) error {
		if got := tooLarge(pine.Asset{Provider: pine.Capital, Key: "US100"}, c.Chart.bars(), c.Decimals).Error(); got != c.Want {
			return reference.Different(fmt.Sprint(c.Chart, c.Decimals), got, c.Want)
		}
		return nil
	})
}

func TestTheBarsOfADay(t *testing.T) {
	type question struct {
		Chart       chart
		Side        string
		Walk        walk
		Decimals    *int
		End         int64
		Count       int
		Bars, Error string
	}
	reference.Each(t, "builds", func(c question) error {
		asked := fmt.Sprint(c.Chart, c.Side, c.Walk, c.End)
		recorded := history.Recording{Rows: c.Walk.rows(), Said: c.Decimals}
		made, err := Build(pine.Asset{Provider: pine.Dukascopy, Key: "us100"}, bars.Side(c.Side), c.Chart.bars(), recorded, c.End)
		if err != nil {
			if large := (*TooLarge)(nil); err.Error() != c.Error || !errors.As(err, &large) {
				return reference.Different(asked, err, c.Error)
			}
			return nil
		}
		text, err := runner.Text(made, false)
		if err != nil || c.Error != "" || len(made) != c.Count || digest(text) != c.Bars {
			return reference.Different(asked, fmt.Sprint(len(made), " bars, ", err), fmt.Sprint(c.Count, " bars, ", c.Error))
		}
		return nil
	})
}

func TestWhatAnswersIsToldAsPythonTellsIt(t *testing.T) {
	type question struct {
		Command       []string
		Program, Want string
	}
	var questions []question
	reference.Each(t, "runners", func(c question) error {
		questions = append(questions, c)
		return nil
	})
	t.Chdir(t.TempDir()) // where the name of the runner in a command finds it
	for _, c := range questions {
		if err := os.WriteFile("runner.mjs", []byte(c.Program), 0o666); err != nil {
			t.Fatal(err)
		}
		if got, err := whatAnswers(c.Command); err != nil || got != c.Want {
			t.Error(reference.Different(fmt.Sprint(c.Command, c.Program), fmt.Sprint(got, err), c.Want))
		}
	}
}

// seconds is a stretch of time as Python's pairs write it.
type seconds [2]int64

func (s seconds) span() Span { return Span{s[0], s[1]} }

func TestASessionRunsAsPythonsDoes(t *testing.T) {
	type question struct {
		Rule, Source string
		Sources      []string
		Prices       map[string]struct {
			Walk     walk
			Decimals *int
		}
		Runs []struct {
			Spoil       *string
			Span        seconds
			Within      *seconds
			Detail      bool
			HistoryDays int `json:"history_days"`
		}
		Lean, Messages, Kept bool
		Part                 json.RawMessage
		Heard                []string
		Told                 string
		Outcomes             [][2]string
		Counts               [2]int
		Files                map[string]string
	}
	reference.Each(t, "sessions", func(c question) error {
		prices := walked{}
		for asset, made := range c.Prices {
			prices[asset] = history.Recording{Rows: made.Walk.rows(), Said: made.Decimals}
		}
		command, heard := runnertest.Playing(t, string(c.Part))
		kept, told := t.TempDir(), []any{}
		options := Options{
			Command: command, Lean: c.Lean, Messages: c.Messages, Timeout: 20 * time.Second, Log: slog.New(slog.DiscardHandler),
			Before: func(start time.Time, bars int, peak *float64) error {
				// Linux alone says it, of a runner that has not ended.
				if known, first := runtime.GOOS == "linux", len(told) == 0; peak != nil && (!known || *peak <= 0) || peak == nil && known && first {
					return fmt.Errorf("the most memory it held: %v", peak)
				}
				told = append(told, []any{start.Unix(), bars})
				return nil
			},
		}
		if c.Kept {
			options.Kept = kept
		}
		program := &pine.Program{Rule: pine.ReadRule(object(t, c.Rule)), Source: c.Source, LibrarySources: c.Sources}
		s, err := New(program, prices, options)
		if err != nil {
			return err
		}
		s.answers = "the runner" // its command is not the one of Python's stand-in
		if err := s.Start(t.Context()); err != nil {
			return err
		}
		defer s.Stop()
		var outcomes [][2]string
		for _, run := range c.Runs {
			if run.Spoil != nil {
				if err := spoil(kept, *run.Spoil); err != nil {
					return err
				}
				continue
			}
			s.HistoryDays = run.HistoryDays
			var within *Span
			if run.Within != nil {
				within = new(run.Within.span())
			}
			do := s.Run
			if run.Detail {
				do = s.Study
			}
			day, err := do(t.Context(), run.Span.span(), within)
			outcomes = append(outcomes, outcome(day, err))
		}
		s.Stop()
		if !reflect.DeepEqual(outcomes, c.Outcomes) {
			for i, got := range outcomes {
				if i >= len(c.Outcomes) || got != c.Outcomes[i] {
					return reference.Different(fmt.Sprintf("%s, run %d", c.Rule, i), got, c.Outcomes[min(i, len(c.Outcomes)-1)])
				}
			}
			return reference.Different(c.Rule, outcomes, c.Outcomes)
		}
		if got := said(told); got != c.Told {
			return reference.Different(c.Rule+": told", got, c.Told)
		}
		if ran, back := s.Runs(); [2]int{ran, back} != c.Counts {
			return reference.Different(c.Rule+": counts", []int{ran, back}, c.Counts)
		}
		text, err := os.ReadFile(heard)
		if err != nil {
			return err
		}
		var lines []string
		for line := range strings.Lines(string(text)) {
			lines = append(lines, short(strings.TrimSuffix(line, "\n")))
		}
		if !slices.Equal(lines, c.Heard) {
			return reference.Different(c.Rule+": heard", strings.Join(lines, "\n"), strings.Join(c.Heard, "\n"))
		}
		if files, err := filesOf(kept); err != nil || !reflect.DeepEqual(files, c.Files) {
			return reference.Different(c.Rule+": files", fmt.Sprint(files, err), c.Files)
		}
		return nil
	})
}

// outcome is what a day gave whoever asked, as a question writes it.
func outcome(day *Day, err error) [2]string {
	failed, down, large := (*runner.Failed)(nil), (*runner.Down)(nil), (*TooLarge)(nil)
	switch {
	case errors.As(err, &failed):
		return [2]string{"RunnerFailed", err.Error()}
	case errors.As(err, &down):
		return [2]string{"RunnerDown", err.Error()}
	case errors.As(err, &large):
		return [2]string{"DayTooLarge", err.Error()}
	case err != nil:
		return [2]string{"ValueError", err.Error()}
	}
	alerts, warnings, runtime := []any{}, []any{}, []any{}
	for _, one := range day.Alerts {
		var candidate any
		if made := one.Candidate; made != nil {
			candidate = []any{made.Key, orNone(made.Title), made.Message, orNil(string(made.Action)), orNone(made.Confidence), orNil(made.Detail)}
		}
		alerts = append(alerts, []any{digest([]byte(said(one.Kept)))[:12], one.Bar.OpenTime, candidate})
	}
	for _, warning := range day.Warnings {
		warnings = append(warnings, warning)
	}
	text, err := runner.Text(day.Bars, false)
	if err != nil {
		return [2]string{err.Error()}
	}
	var series any
	if day.Series != nil {
		series = day.Series
	}
	return [2]string{"day", said([]any{
		day.Start, day.End, day.HistoryFrom, len(day.Bars), digest(text), orNone(day.Milliseconds), warnings, alerts, series, append(runtime, day.RuntimeWarnings...),
	})}
}

func orNone[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func orNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func spoil(folder, text string) error {
	return filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		return os.WriteFile(path, []byte(text), 0o666)
	})
}

func filesOf(folder string) (map[string]string, error) {
	found := map[string]string{}
	return found, filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		text, err := os.ReadFile(path)
		found[name] = short(string(text))
		return err
	})
}
