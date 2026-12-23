package replay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
)

var (
	rules = flag.Int("rules", 7, "how many rules are run beside Python on the real runner, and how many continued")
	seed  = flag.Uint64("seed", 1, "what they are drawn from")
)

// scripts are Pine as an operator writes it, each with the sources of its libraries.
var scripts = []struct {
	name, source string
	libraries    []string
}{
	{name: "averages", source: `//@version=6
indicator("Averages", overlay = true)
fast = input.int(3, "Fast")
slow = input.int(9, "Slow")
threshold = input.float(0.5, "Confidence at")
quick = ta.sma(close, fast)
calm = ta.ema(close, slow)
plot(quick, "Fast")
plot(ta.crossover(quick, calm) ? 1.5 : threshold, "Conf")
alertcondition(ta.crossover(quick, calm), "Up", "{{ticker}} up at {{close}} on {{interval}}, {{plot_0}} é")
alertcondition(ta.crossunder(quick, calm), "Down", '{"confidence": {{plot("Conf")}}, "volume": {{volume}}}')
alertcondition(bar_index % 7 == 0, "Both")
if ta.crossover(close, calm)
    alert("crossed at " + str.tostring(close), alert.freq_once_per_bar_close)
`},
	{name: "slopes", source: `//@version=6
indicator("Slopes")
import U/Lib/1 as l
n = input.int(4, "Bars")
s = l.slope(close, n)
morning = hour(time, "Europe/Paris") < 12
plot(s, "Slope")
alertcondition(s > 0 and s[1] <= 0 and morning, "Up", "slope {{plot(\"Slope\")}} at {{time}}")
alertcondition(s < 0 and s[1] >= 0, "Down")
`, libraries: []string{`//@version=6
library("Lib")
export slope(float x, int n) => (x - x[n]) / n
`}},
	{name: "another index", source: `//@version=6
indicator("Another index")
other = request.security("CAPITAL_DE40", "5", close)
gap = close / other
plot(gap, "Gap")
alertcondition(gap > gap[1], "Up")
alertcondition(gap < gap[1], "Down", "{{plot_0}}")
`},
	{name: "none", source: `//@version=6
indicator("Not recorded")
other = request.security("CAPITAL_GONE", "5", close)
alertcondition(close > other, "Up")
`},
	{name: "the last bar", source: `//@version=6
indicator("The last bar")
alertcondition(barstate.islast, "Up", "at {{time}}")
alertcondition(close > open, "Down")
`},
	{name: "stops", source: `//@version=6
indicator("It stops")
a = array.new_float(2, 0.0)
x = bar_index > 20 ? array.get(a, 5) : close
plot(x)
alertcondition(x > 0, "Up")
`},
	{name: "wrong", source: "//@version=6\nindicator('Wrong')\nplot(nothing)\n"},
}

// python answers questions with WATA's own code, one a line, until the test ends.
func python(t *testing.T) func(t *testing.T, asked, answer any) {
	t.Helper()
	interpreter := os.Getenv("WATA_TEST_PYTHON")
	if interpreter == "" {
		t.Skip("WATA_TEST_PYTHON names no Python with WATA's libraries")
	}
	command := exec.CommandContext(t.Context(), interpreter, "-m", "conformance.reference.pine_replay")
	command.Dir = filepath.Join("..", "..", "..")
	command.Env = append(os.Environ(), "TZ=UTC", "PYTHONDONTWRITEBYTECODE=1", "PYTHONIOENCODING=utf-8", "PYTHONPATH=.:src")
	var said bytes.Buffer
	command.Stderr = &said
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = command.Wait()
	})
	answers := bufio.NewReader(out)
	return func(t *testing.T, asked, answer any) {
		t.Helper()
		line, err := json.Marshal(asked)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := in.Write(append(line, '\n')); err != nil {
			t.Fatalf("Python is gone: %v\n%s", err, &said)
		}
		line, err = answers.ReadBytes('\n')
		if err != nil {
			t.Fatalf("Python is gone: %v\n%s", err, &said)
		}
		if err := json.Unmarshal(line, answer); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
	}
}

// watched is a Node that keeps what it is told in a file, and does not say how long a run took: two never last the same.
func watched(t *testing.T, node string) (path string, heard func() string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "node")
	script := fmt.Sprintf(`#!/bin/sh
/usr/bin/tee -a '%s.heard' | '%s' "$@" | /usr/bin/sed -uE 's/"milliseconds":[0-9]+/"milliseconds":0/g'
`, path, node)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() string {
		t.Helper()
		text, err := os.ReadFile(path + ".heard")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path + ".heard"); err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
}

// oneOf draws one of a few.
func oneOf[T any](draw *rand.Rand, of ...T) T { return of[draw.IntN(len(of))] }

// aRule is a rule that runs a script, as rules.json writes it.
func aRule(draw *rand.Rand, script int, asset map[string]any) string {
	pin := func(letter, name, source string) map[string]any {
		return map[string]any{"id": strings.Repeat(letter, 12), "name": name, "version": 1, "sha256": digest([]byte(source))}
	}
	libraries, alerts, inputs := []any{}, []any{}, []any{}
	for _, source := range scripts[script].libraries {
		libraries = append(libraries, pin("b", "Lib", source))
	}
	for _, title := range []string{"Up", "Down", "Both"} {
		if draw.IntN(8) > 0 {
			alerts = append(alerts, map[string]any{"title": title, "action": oneOf(draw, "long", "short", "close-position", "message", "ignore")})
		}
	}
	if script < 2 && draw.IntN(2) == 0 {
		inputs = append(inputs, map[string]any{"id": "in_0", "value": 2 + draw.IntN(6)})
	}
	chart := oneOf(draw, chart{"time", "1", 0}, chart{"time", "5", 0}, chart{"time", "45S", 0}, chart{"time", "10S", 0}, chart{"range", "", 60}, chart{"range", "", 200})
	run := map[string]any{"type": chart.Type, "timeframe": chart.Timeframe}
	if chart.Ticks > 0 {
		run = map[string]any{"type": chart.Type, "ticks": chart.Ticks}
	}
	text, _ := json.Marshal(map[string]any{
		"id": "0123456789ab", "name": scripts[script].name, "asset": asset, "side": oneOf(draw, "bid", "ask"), "bars": run, "indice": "us100",
		"script": pin("a", "", scripts[script].source), "libraries": libraries, "inputs": inputs, "alerts": alerts, "alert_calls": oneOf(draw, "message", "ignore"),
		"confidence_plot": oneOf(draw, nil, any("Conf")), "mode": "shadow",
	})
	return string(text)
}

func TestTheRealRunnerIsDrivenAsPythonDrivesIt(t *testing.T) {
	node, path := runnertest.Real(t)
	node, heard := watched(t, node)
	ask, command, log := python(t), runner.Command(node, path, Heap), slog.New(slog.DiscardHandler)
	draw := rand.New(rand.NewPCG(*seed, 0))
	for number := range *rules {
		script := number % len(scripts)
		asset := oneOf(draw, "capital/US100", "dukascopy/us100")
		provider, key, _ := strings.Cut(asset, "/")
		rule := aRule(draw, script, map[string]any{"provider": provider, "key": key})
		t.Run(fmt.Sprint(number, " ", scripts[script].name), func(t *testing.T) {
			// Two days of prices, on the tenth of a point for Capital.com and the thousandth for Dukascopy.
			first := int64(1_791_763_200 + 21*3600 + 900)
			made := map[string]any{}
			prices := walked{}
			for asset, scale := range map[string]int64{"capital/US100": 10, "capital/DE40": 10, "dukascopy/us100": 1000} {
				of := walk{draw.Int64N(1 << 20), first - 7200, 2500, scale, oneOf[int64](draw, 20, 60), 3}
				made[asset] = map[string]any{"walk": of, "decimals": 1}
				prices[asset] = history.Recording{Rows: of.rows(), Said: new(1)}
			}
			type run struct {
				Span    seconds  `json:"span"`
				Within  *seconds `json:"within"`
				Detail  bool     `json:"detail"`
				History int      `json:"history_days"`
			}
			runs := []run{{Span: seconds{first, first + 86_400}, History: draw.IntN(2)}, {Span: seconds{first, first + 3600*int64(2+draw.IntN(3))}, Detail: draw.IntN(3) == 0}}
			runs = append(runs, runs...)
			runs[1].Within = &seconds{first + 1800, first + 5400}
			lean, messages, kept := draw.IntN(2) == 0, draw.IntN(2) == 0, draw.IntN(4) > 0
			libraries := append([]string{}, scripts[script].libraries...)

			mine, theirs := t.TempDir(), t.TempDir()
			options := Options{Command: command, Lean: lean, Messages: messages, Log: log}
			question := map[string]any{
				"rule": rule, "source": scripts[script].source, "sources": libraries, "prices": made, "runs": runs, "lean": lean, "messages": messages, "command": command, "kept": nil,
			}
			if kept {
				options.Kept, question["kept"] = mine, theirs
			}
			program := &pine.Program{Rule: pine.ReadRule(object(t, rule)), Source: scripts[script].source, LibrarySources: libraries}
			outcomes := func(options Options) (outcomes [][2]string, counts [2]int) {
				t.Helper()
				s, err := New(program, prices, options)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				defer s.Stop()
				for _, one := range runs {
					s.HistoryDays = one.History
					do, within := s.Run, (*Span)(nil)
					if one.Detail {
						do = s.Study
					}
					if one.Within != nil {
						within = new(one.Within.span())
					}
					outcomes = append(outcomes, outcome(do(t.Context(), one.Span.span(), within)))
				}
				counts[0], counts[1] = s.Runs()
				return outcomes, counts
			}
			got, counts := outcomes(options)
			told := heard()
			var want struct {
				Outcomes [][2]string
				Counts   [2]int
			}
			ask(t, question, &want)
			if !reflect.DeepEqual(got, want.Outcomes) || counts != want.Counts {
				t.Errorf("%s:\n%v %v, not\n%v %v", rule, counts, got, want.Counts, want.Outcomes)
			}
			if asked := heard(); told != asked {
				t.Errorf("%s: the runner was told %d characters, not %d: %s", rule, len(told), len(asked), parted(told, asked))
			}
			if !kept {
				t.Logf("%v, %.300v", counts, got)
				return
			}
			files, err := filesOf(mine)
			if err != nil {
				t.Fatal(err)
			}
			if kept, err := filesOf(theirs); err != nil || !reflect.DeepEqual(files, kept) {
				t.Errorf("%s: kept %v, not %v (%v)", rule, files, kept, err)
			}
			// What Python kept is read back, whole.
			options.Kept = theirs
			back, readBack := outcomes(options)
			for i, one := range got {
				// A script that fails is run again, and keeps nothing.
				if one[0] == "day" && back[i] != one {
					t.Errorf("%s: read back: %v, not %v", rule, back[i], one)
				}
			}
			t.Logf("%v then %v, %d files, %.300v", counts, readBack, len(files), got)
			heard()
		})
	}
}

// parted says where two texts part.
func parted(got, want string) string {
	at := 0
	for at < min(len(got), len(want)) && got[at] == want[at] {
		at++
	}
	return fmt.Sprintf("%.200q, not %.200q", got[max(0, at-60):], want[max(0, at-60):])
}

func TestARunIsContinuedAsPythonContinuesIt(t *testing.T) {
	node, path := runnertest.Real(t)
	node, heard := watched(t, node)
	ask, command := python(t), runner.Command(node, path, 256)
	draw := rand.New(rand.NewPCG(*seed, 1))
	for number := range *rules {
		// Those that read their own chart alone, and do not fail.
		script := []int{0, 1, 4}[number%3]
		rule := aRule(draw, script, map[string]any{"provider": "capital", "key": "US100"})
		t.Run(fmt.Sprint(number, " ", scripts[script].name), func(t *testing.T) {
			of := walk{draw.Int64N(1 << 20), 1_791_763_200, 1500, 10, 30, 1}
			program := &pine.Program{Rule: pine.ReadRule(object(t, rule)), Source: scripts[script].source, LibrarySources: append([]string{}, scripts[script].libraries...)}
			rows := of.rows()
			made, err := Build(program.Rule.Asset, program.Rule.Side, program.Rule.Bars, history.Recording{Rows: rows, Said: new(1)}, rows.Start[rows.Len()-1]+10)
			if err != nil {
				t.Fatal(err)
			}
			steps := []int{1, 1, 3, 0, 1, 2, 1, 0}
			first, continued := len(made)-9-draw.IntN(5), draw.IntN(5) > 0

			r := runner.New(command, runner.Options{Timeout: time.Minute, Log: slog.New(slog.DiscardHandler)})
			if _, err := r.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer r.Stop()
			reads := program.Reads(false)
			loaded, err := r.Load(t.Context(), &runner.Load{Rule: program.Rule.ID, Program: program, Bars: made[:first], Continued: &continued, Reads: &reads})
			if err != nil {
				t.Fatal(err)
			}
			answers, place := []string{said(loaded.Said)}, first
			for _, more := range steps {
				if more > 0 {
					answer, err := r.Append(t.Context(), program.Rule.ID, made[place:place+more])
					if err != nil {
						t.Fatal(err)
					}
					answers, place = append(answers, said(answer.Said)), place+more
					continue
				}
				checked, err := r.Check(t.Context(), program.Rule.ID)
				if err != nil {
					t.Fatal(err)
				}
				answers = append(answers, said([]any{checked.Bars, checked.Compared, orNone(checked.From), orNone(checked.Same), len(checked.Differences), checked.Continued, orNil(checked.Whole)}))
			}
			if err := r.Unload(t.Context(), program.Rule.ID); err != nil {
				t.Fatal(err)
			}
			r.Stop()
			told := heard()

			var want struct{ Answers []string }
			ask(t, map[string]any{
				"rule": rule, "source": program.Source, "sources": program.LibrarySources, "walk": of, "command": command, "first": first, "steps": steps, "continued": continued,
			}, &want)
			for i, more := range slices.Insert(slices.Clone(steps), 0, first) {
				if more > 0 {
					continue
				}
				checked := object(t, want.Answers[i])
				differences, _ := checked.Get("differences").([]any)
				want.Answers[i] = said([]any{checked.Get("bars"), checked.Get("compared"), checked.Get("from"), checked.Get("same"), len(differences), checked.Get("continued") == true, checked.Get("whole")})
			}
			if !slices.Equal(answers, want.Answers) {
				t.Errorf("%s:\n%v, not\n%v", rule, answers, want.Answers)
			}
			if asked := heard(); told != asked {
				t.Errorf("%s: the runner was told otherwise: %s", rule, parted(told, asked))
			}
			t.Logf("%.700v", answers)
		})
	}
}
