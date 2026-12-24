package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestMain(m *testing.M) { runnertest.Main(m) }

// lines keeps what is logged, each with its level as Python names it.
type lines struct {
	slog.Handler
	mu   sync.Mutex
	kept [][]string
}

func (l *lines) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *lines) Handle(_ context.Context, record slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	level := record.Level.String()
	if record.Level == slog.LevelWarn {
		level = "WARNING"
	}
	l.kept = append(l.kept, []string{level, record.Message})
	return nil
}

func newLines() *lines { return &lines{Handler: slog.NewTextHandler(io.Discard, nil)} }

// parsed is a document of a question.
func parsed(t testing.TB, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return value
}

// candles are bars as Python's lists hold them.
func candles(value any) []bars.Candle {
	made := []bars.Candle{}
	for _, one := range value.([]any) {
		bar := one.([]any)
		made = append(made, bars.Candle{
			OpenTime: bar[0].(int64), OHLC: bars.OHLC{Open: bar[1].(float64), High: bar[2].(float64), Low: bar[3].(float64), Close: bar[4].(float64)},
			Volume: bar[5].(int64), CloseTime: bar[6].(int64),
		})
	}
	return made
}

// playing is a runner that plays a part, and where the lines it is told are kept.
func playing(t testing.TB, part string, options Options) (r *Runner, heard string) {
	t.Helper()
	command, heard := runnertest.Playing(t, part)
	if options.Log == nil {
		options.Log = slog.New(slog.DiscardHandler)
	}
	if options.Timeout == 0 {
		options.Timeout = 20 * time.Second
	}
	r = New(command, options)
	t.Cleanup(r.Stop)
	return r, heard
}

func TestTheRunnerIsSpokenToAsPythonSpeaksToIt(t *testing.T) {
	type question struct {
		Part             string
		Requests, Series []string
		Timeout          reference.Float
		Heard            []string
		Asked            string
		Outcomes, Logged [][]string
	}
	reference.Each(t, "conversations", func(c question) error {
		asked, given := []any{}, c.Series
		series := func(_ context.Context, ask Ask) ([]bars.Candle, error) {
			window := []any{ask.Ticker, ask.Timeframe, nil, nil}
			for i, at := range []*float64{ask.From, ask.To} {
				if at != nil {
					window[2+i] = *at
				}
			}
			asked = append(asked, window)
			next := parsed(t, given[0])
			given = given[1:]
			if refusal, is := next.(string); is {
				return nil, errors.New(refusal)
			}
			return candles(next), nil
		}
		said := newLines()
		r, heard := playing(t, c.Part, Options{Timeout: time.Duration(float64(c.Timeout) * float64(time.Second)), Series: series, Log: slog.New(said)})
		outcome := func(answer *pyjson.Object, err error) []string {
			failed, down := (*Failed)(nil), (*Down)(nil)
			switch {
			case err == nil:
				return []string{"want", string(pyjson.MustMarshal(answer, pyjson.Style{}))}
			case errors.As(err, &failed):
				return []string{"failed", failed.Error(), string(pyjson.MustMarshal(failed.Said, pyjson.Style{}))}
			case errors.As(err, &down):
				return []string{"down", down.Error()}
			}
			return []string{err.Error()}
		}
		versions, err := r.Start(t.Context())
		outcomes := [][]string{outcome(versions.Object(), err)}
		for _, request := range c.Requests {
			outcomes = append(outcomes, outcome(r.Request(t.Context(), parsed(t, request).(*pyjson.Object))))
		}
		r.Stop()
		told, err := os.ReadFile(heard)
		if err != nil {
			return err
		}
		if got := string(told); got != strings.Join(c.Heard, "\n")+"\n" {
			return reference.Different(c.Part, got, c.Heard)
		}
		if got := string(pyjson.MustMarshal(asked, pyjson.Style{})); got != c.Asked {
			return reference.Different(c.Part, got, c.Asked)
		}
		if !reflect.DeepEqual(outcomes, c.Outcomes) {
			return reference.Different(c.Part, fmt.Sprintf("%q", outcomes), fmt.Sprintf("%q", c.Outcomes))
		}
		if got := append([][]string{}, said.kept...); !reflect.DeepEqual(got, c.Logged) {
			return reference.Different(c.Part, fmt.Sprintf("%q", got), fmt.Sprintf("%q", c.Logged))
		}
		return nil
	})
}

func TestALoadIsAskedAsPythonAsksIt(t *testing.T) {
	type question struct {
		Rule, Source           string
		Sources                []string
		Bars                   string
		Lean, Messages, Detail bool
		Continued              bool
		Engine, Replay         string
	}
	reference.Each(t, "loads", func(c question) error {
		program := &pine.Program{Rule: pine.ReadRule(parsed(t, c.Rule).(*pyjson.Object)), Source: c.Source, LibrarySources: c.Sources}
		made := candles(parsed(t, c.Bars))
		reads := program.Reads(false)
		engine := Load{Rule: program.ID, Program: program, Bars: made, Continued: &c.Continued, Reads: &reads}
		replay := Load{Rule: "replay00000a", Program: program, Bars: made, Detail: c.Detail}
		if c.Lean && !c.Detail {
			read := program.Reads(c.Messages)
			replay.Reads = &read
		}
		for _, one := range []struct {
			load *Load
			want string
		}{{&engine, c.Engine}, {&replay, c.Replay}} {
			got, err := pyjson.Marshal(one.load.Message(one.load.Bars), inLine)
			if err != nil || string(got) != one.want {
				return reference.Different(c.Rule, fmt.Sprint(string(got), err), one.want)
			}
		}
		if text, err := Text(made, false); err != nil || string(text) != c.Bars {
			return reference.Different(c.Rule, fmt.Sprint(string(text), err), c.Bars)
		}
		return nil
	})
}

// says is the step of a part that answers a request, with more when there is more to say.
func says(more string) string {
	return "[" + string(pyjson.MustMarshal([]any{"say", `{"id": @id, "ok": true` + more + "}"}, pyjson.Style{})) + "]"
}

var hello, fine = says(`, "pinets": "x", "node": "y"`), says("")

func op(name string) *pyjson.Object { return pyjson.Obj("op", name) }

func down(err error) string {
	if gone := (*Down)(nil); errors.As(err, &gone) {
		return gone.Why
	}
	return fmt.Sprintf("not down: %v", err)
}

func TestTheRunnerIsStartedWithNothingOfOurs(t *testing.T) {
	t.Setenv("A_SECRET", "of ours")
	r, heard := playing(t, "["+hello+`, [["say what it is given", 0]]]`, Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	answer, err := r.Request(t.Context(), op("look"))
	if err != nil {
		t.Fatal(err)
	}
	folder, err := filepath.EvalSymlinks(filepath.Dir(heard))
	if err != nil {
		t.Fatal(err)
	}
	// macOS gives every program a variable of its own.
	if of := answer.Get("environment").(int64); answer.Get("folder") != folder || of > 1 {
		t.Errorf("it runs in %v, not %s, with %d variables", answer.Get("folder"), folder, of)
	}
}

func TestARunnerIsStartedAgain(t *testing.T) {
	r, heard := playing(t, "["+hello+`, [["exit", 3]]]`, Options{})
	if r.Running() || r.Starts() != 0 || r.Versions() != (Versions{}) {
		t.Errorf("before its start: %v, %d starts, %v", r.Running(), r.Starts(), r.Versions())
	}
	if _, err := r.Request(t.Context(), op("early")); down(err) != "The Pine runner is not running" {
		t.Errorf("asked before its start: %v", err)
	}
	for start := range 2 {
		versions, err := r.Start(t.Context())
		if err != nil || versions != (Versions{"x", "y"}) || !r.Running() || r.Starts() != start+1 || r.Versions() != versions {
			t.Fatalf("started: %v, %v, running %v, %d starts", versions, err, r.Running(), r.Starts())
		}
	}
	if _, err := r.Request(t.Context(), op("die")); down(err) != "The Pine runner ended (exit code 3): ended with code 3" {
		t.Errorf("%v", err)
	}
	if r.Running() || r.Versions() != (Versions{"x", "y"}) {
		t.Errorf("once it ended: running %v, %v", r.Running(), r.Versions())
	}
	if _, held := r.Memory(); held {
		t.Error("a runner that ended holds memory")
	}
	r.Stop()
	// The requests are counted from the first process on, the one never made left out.
	if told, _ := os.ReadFile(heard); string(told) != `{"op":"hello","id":1}`+"\n"+`{"op":"hello","id":2}`+"\n"+`{"op":"die","id":3}`+"\n" {
		t.Errorf("it was told %s", told)
	}
}

func TestARunnerThatIsNotThere(t *testing.T) {
	folder := t.TempDir()
	r := New([]string{filepath.Join(folder, "node"), filepath.Join(folder, "runner.mjs")}, Options{Timeout: time.Second, Log: slog.New(slog.DiscardHandler)})
	if _, err := r.Start(t.Context()); !errors.Is(err, os.ErrNotExist) || r.Running() || r.Starts() != 1 {
		t.Errorf("%v, running %v, %d starts", err, r.Running(), r.Starts())
	}
	r.Stop()
}

// pidOf is the process of a runner, which is there until it was waited for.
func pidOf(r *Runner) int { return r.now().cmd.Process.Pid }

func gone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func TestARunnerIsLeftToNobody(t *testing.T) {
	stays := "[" + hello + `, [["stay", 0]]]`
	t.Run("the context of its start ends", func(t *testing.T) {
		r, _ := playing(t, stays, Options{})
		ctx, end := context.WithCancel(t.Context())
		if _, err := r.Start(ctx); err != nil {
			t.Fatal(err)
		}
		pid := pidOf(r)
		end()
		<-r.now().ended
		if !gone(pid) || r.Running() {
			t.Error("it goes on")
		}
		if _, err := r.Start(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("started again for nobody: %v", err)
		}
	})
	t.Run("the context of a request ends", func(t *testing.T) {
		r, _ := playing(t, stays, Options{})
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		pid := pidOf(r)
		ctx, end := context.WithCancel(t.Context())
		time.AfterFunc(50*time.Millisecond, end)
		began := time.Now()
		if _, err := r.Request(ctx, op("stay")); !errors.Is(err, context.Canceled) || !gone(pid) || r.Running() {
			t.Errorf("%v, gone %v", err, gone(pid))
		}
		if took := time.Since(began); took > toEnd {
			t.Errorf("it was killed after %s", took)
		}
		if _, err := r.Request(t.Context(), op("next")); down(err) != "The Pine runner is not running" {
			t.Errorf("asked after: %v", err)
		}
	})
	t.Run("a request asked for nobody", func(t *testing.T) {
		r, heard := playing(t, "["+hello+","+fine+"]", Options{})
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		r.turn <- struct{}{} // another request is under way
		ctx, end := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer end()
		if _, err := r.Request(ctx, op("late")); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%v", err)
		}
		<-r.turn
		if _, err := r.Request(t.Context(), op("next")); err != nil {
			t.Errorf("the runner was lost for a request it never had: %v", err)
		}
		if told, _ := os.ReadFile(heard); strings.Contains(string(told), "late") {
			t.Errorf("it was told %s", told)
		}
	})
	t.Run("it stays when told nothing more", func(t *testing.T) {
		r, _ := playing(t, stays, Options{Timeout: 50 * time.Millisecond})
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		pid, began := pidOf(r), time.Now()
		if _, err := r.Request(t.Context(), op("stay")); down(err) != "The Pine runner took longer than 0.05 s: it was stopped" || !gone(pid) {
			t.Errorf("%v, gone %v", err, gone(pid))
		}
		if took := time.Since(began); took < toEnd {
			t.Errorf("it was left %s to end by itself", took)
		}
	})
	t.Run("it is given another time to end by itself", func(t *testing.T) {
		r, _ := playing(t, stays, Options{})
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if pid, running := r.PID(); pid != pidOf(r) || !running {
			t.Errorf("its process is %d, running %v", pid, running)
		}
		began := time.Now()
		time.AfterFunc(50*time.Millisecond, func() { r.End(50 * time.Millisecond) })
		if _, err := r.Request(t.Context(), op("stay")); down(err) == "" {
			t.Errorf("%v", err)
		}
		if took := time.Since(began); took < 100*time.Millisecond || took > toEnd {
			t.Errorf("it was killed after %s", took)
		}
		if _, running := r.PID(); running {
			t.Error("it goes on")
		}
	})
	t.Run("it is stopped during a request", func(t *testing.T) {
		r, _ := playing(t, "["+hello+", []]", Options{})
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(50*time.Millisecond, r.Stop)
		if _, err := r.Request(t.Context(), op("wait")); down(err) != "The Pine runner ended (exit code 0): ended with code 0" || r.Running() {
			t.Errorf("%v, running %v", err, r.Running())
		}
	})
}

func TestARunnerThatHearsOrSaysNoMore(t *testing.T) {
	for _, one := range []struct{ name, steps, second, want string }{
		{"hears no more", `[["say", "{\"id\": @id, \"ok\": true}"], ["hear no more", 0], ["complain", "bye"], ["exit", 4]]`, "next",
			"The Pine runner ended (exit code 4): ended with code 4. It said: bye"},
		{"says no more", `[["say", "{\"id\": @id, \"ok\": true}"], ["say no more", 0]]`, "next", "The Pine runner took longer than 0.5 s: it was stopped"},
	} {
		t.Run(one.name, func(t *testing.T) {
			r, _ := playing(t, "["+hello+","+one.steps+", []]", Options{Timeout: 500 * time.Millisecond})
			if _, err := r.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Request(t.Context(), op("first")); err != nil {
				t.Fatal(err)
			}
			// More than a pipe holds, for it to be written while nobody reads.
			_, err := r.Request(t.Context(), op(one.second).Set("much", strings.Repeat("x", 1<<20)))
			if said := down(err); said != one.want && said != "The Pine runner is not running" {
				t.Errorf("%v", err)
			}
			if r.Running() {
				t.Error("it goes on")
			}
		})
	}
}

func TestALongAnswerIsReadWhole(t *testing.T) {
	// Around what is read at a time, and far over it, as what a script says of a day often is.
	lengths := []int{1<<16 - 1, 1 << 16, 1<<16 + 1, 1 << 17, 1<<17 + 1, 1_000_000}
	part, long := "["+hello, make([]string, len(lengths))
	for i, length := range lengths {
		// So that the line is of that length, its end and the number of the message counted: one is asked between two of them.
		long[i] = strings.Repeat("a", length-len(fmt.Sprintf(`{"id": %d, "ok": true, "said": ""}`+"\n", 2*i+2)))
		part += fmt.Sprintf(`, [["say", "{\"id\": @id, \"ok\": true, \"said\": \"%s\"}"]], %s`, long[i], fine)
	}
	r, _ := playing(t, part+"]", Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for i, length := range lengths {
		answer, err := r.Request(t.Context(), op("talk"))
		if err != nil {
			t.Fatalf("a line of %d: %v", length, err)
		}
		if answer.Get("said") != long[i] {
			t.Errorf("a line of %d is not read as it was said", length)
		}
		if _, err := r.Request(t.Context(), op("next")); err != nil {
			t.Fatalf("after a line of %d: %v", length, err)
		}
	}
}

func TestALineTooLongIsNotRead(t *testing.T) {
	r, _ := playing(t, "["+hello+fmt.Sprintf(`, [["say much", %d]]]`, longestLine+1), Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Request(t.Context(), op("talk")); down(err) != "The Pine runner could not be read: ValueError" {
		t.Errorf("%v", err)
	}
}

func TestRequestsAreMadeOneAtATime(t *testing.T) {
	const asked = 12
	r, heard := playing(t, "["+hello+strings.Repeat(","+fine, asked)+"]", Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for i := range asked {
		all.Go(func() {
			if answer, err := r.Request(t.Context(), pyjson.Obj("op", "one", "number", i)); err != nil || !pyjson.Truthy(answer.Get("ok")) {
				t.Errorf("%v, %v", answer, err)
			}
		})
	}
	all.Wait()
	told, _ := os.ReadFile(heard)
	for i, line := range slices.Collect(strings.Lines(string(told))) {
		if id := parsed(t, line).(*pyjson.Object).Get("id"); id != int64(i+1) {
			t.Errorf("the message %d is number %v", i, id)
		}
	}
}

// Under memory pressure the kernel is to take the shadow rules' runner before the live rules'.
func TestOnlyARunnerToBeStoppedFirstAsksForIt(t *testing.T) {
	for _, first := range []bool{true, false} {
		r, _ := playing(t, "["+hello+", []]", Options{FirstStopped: first})
		var asked []int
		r.stopFirst = func(pid int) { asked = append(asked, pid) }
		if _, err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		var want []int
		if first {
			want = []int{r.child.cmd.Process.Pid}
		}
		if !slices.Equal(asked, want) {
			t.Errorf("first %v: asked of %v, want %v", first, asked, want)
		}
	}
}

func TestTheCommandConfinesNode(t *testing.T) {
	want := []string{"/usr/bin/node", "--max-old-space-size=512", "--permission", "--allow-fs-read=/app/src/ta_engine/runner", "/app/src/ta_engine/runner/runner.mjs"}
	if got := Command("/usr/bin/node", "/app/src/ta_engine/runner/runner.mjs", 512); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestNodeIsFoundWhereItIs(t *testing.T) {
	folder := t.TempDir()
	node := filepath.Join(folder, "node")
	if err := os.WriteFile(node, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "text"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", folder)
	for name, want := range map[string]string{"node": node, node: node, "text": "", filepath.Join(folder, "text"): "", "other": "", folder + "/other": ""} {
		if path, found := FindNode(name); found != (want != "") || found && path != want {
			t.Errorf("%s is found at %q, %v", name, path, found)
		}
	}
}

func TestWhatTheRunnerSaysOfAScriptIsRead(t *testing.T) {
	r, heard := playing(t, "["+strings.Join([]string{
		hello,
		says(`, "bars": 2, "milliseconds": 12, "warnings": ["one", "two"], "alerts": [{"type": "alert", "id": "alert_0", "title": null, "message": "m", "time": 60000}], ` +
			`"plots": {"A": {"60000": 1.5}}, "continued": false, "whole": "for want of room", "heap": true`),
		says(`, "bars": 3, "milliseconds": 0, "alerts": [], "plots": {}, "continued": true, "whole": null`),
		says(`, "bars": 3, "compared": 1, "from": 120000, "same": false, "differences": ["a", "b"], "milliseconds": 9, "continued": false, "whole": "it differed"`),
		says(`, "bars": 3, "compared": 0, "from": null, "same": null, "differences": [], "milliseconds": 0, "continued": true, "whole": null`),
		fine,
		`[["say", "{\"id\": @id, \"error\": {\"message\": \"No such rule\"}}"]]`, `[["exit", 1]]`,
	}, ",")+"]", Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	program := &pine.Program{Source: "s", Rule: pine.Rule{Asset: pine.Asset{Provider: pine.Capital, Key: "US100"}, Bars: pine.Bars{Kind: pine.RangeBars, Ticks: 60}}}
	made := trialMade(3)
	loaded, err := r.Load(t.Context(), &Load{Rule: "a", Program: program, Bars: made[:2]})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Bars != 2 || loaded.Milliseconds != 12 || !slices.Equal(loaded.Warnings, []string{"one", "two"}) || loaded.Plots.Get("A") == nil ||
		loaded.Mode != (Mode{Whole: "for want of room", ForHeap: true}) || loaded.Said.Get("heap") != true {
		t.Errorf("a load: %+v", loaded)
	}
	if len(loaded.Alerts) != 1 || loaded.Alerts[0].ID != "alert_0" || loaded.Alerts[0].Time != 60_000 || loaded.Alerts[0].Title != nil {
		t.Errorf("its alerts: %+v", loaded.Alerts)
	}
	if added, err := r.Append(t.Context(), "a", made[2:]); err != nil || added.Bars != 3 || added.Mode != (Mode{Continued: true}) || len(added.Alerts) != 0 {
		t.Errorf("a bar more: %+v, %v", added, err)
	}
	checked, err := r.Check(t.Context(), "a")
	if want := (&Checked{Bars: 3, Compared: 1, From: new(int64(120_000)), Same: new(false), Differences: []string{"a", "b"}, Milliseconds: 9, Mode: Mode{Whole: "it differed"}}); err != nil ||
		!reflect.DeepEqual(checked, want) {
		t.Errorf("a check: %+v, %v", checked, err)
	}
	if checked, err = r.Check(t.Context(), "a"); err != nil || !reflect.DeepEqual(checked, &Checked{Bars: 3, Mode: Mode{Continued: true}}) {
		t.Errorf("a check of nothing: %+v, %v", checked, err)
	}
	if err := r.Unload(t.Context(), "a"); err != nil {
		t.Errorf("let go: %v", err)
	}
	if failed := (*Failed)(nil); !errors.As(r.Unload(t.Context(), "b"), &failed) || failed.Error() != "No such rule" {
		t.Errorf("one it does not hold: %v", failed)
	}
	if _, err := r.Append(t.Context(), "a", nil); down(err) == "" || r.Running() {
		t.Errorf("one that ends it: %v", err)
	}
	if _, err := r.Check(t.Context(), "a"); down(err) != "The Pine runner is not running" {
		t.Errorf("a check of nobody: %v", err)
	}
	told, _ := os.ReadFile(heard)
	want := []string{
		`{"op":"append","rule":"a","bars":[[120000,102.0,103.0,101.0,104.0,1,180000]],"id":3}`, `{"op":"check","rule":"a","id":4}`, `{"op":"check","rule":"a","id":5}`,
		`{"op":"unload","rule":"a","id":6}`, `{"op":"unload","rule":"b","id":7}`, `{"op":"append","rule":"a","bars":[],"id":8}`, "",
	}
	if got := strings.Split(string(told), "\n"); len(got) != 9 || !slices.Equal(got[2:], want) {
		t.Errorf("it was told %q", got)
	}
}

func TestBarsThatAreNoNumbersAreNotGiven(t *testing.T) {
	r, _ := playing(t, "["+hello+","+fine+"]", Options{})
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, price := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		made := trialMade(1)
		made[0].Low = price
		if text, err := Text(made, false); err == nil {
			t.Errorf("they are written %s", text)
		}
		// As any line that cannot be written, it leaves the runner stopped.
		if _, err := r.Append(t.Context(), "a", made); down(err) == "" || r.Running() {
			t.Errorf("%v, running %v", err, r.Running())
		}
	}
}

// ── the real runner, where it is built and Node is there ──

func TestThisInstallationIsTried(t *testing.T) {
	node, program := runnertest.Real(t)
	said, err := Try(t.Context(), node, program, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	versions, _ := said.Get("runner").(*pyjson.Object)
	if pinets, _ := versions.Get("pinets").(string); !strings.HasSuffix(pinets, "+zone-format") || said.Get("bars") != int64(50) || said.Get("alerts") != 33 {
		t.Errorf("%s", pyjson.MustMarshal(said, pyjson.Style{}))
	}
}

func TestAnInstallationThatLacksSomething(t *testing.T) {
	log, folder := slog.New(slog.DiscardHandler), t.TempDir()
	part := filepath.Join(folder, "part")
	if err := os.WriteFile(part, []byte("["+hello+","+says(`, "bars": 50, "alerts": []`)+"]"), 0o666); err != nil {
		t.Fatal(err)
	}
	node := runnertest.Node(t)
	for _, one := range []struct{ node, program, want string }{
		{"no-such-node", part, "No Node ('no-such-node') here"},
		{node, part + "less", "No runner at " + part + "less: package.sh builds it (npm run build:runner in admin_ui)"},
		{node, folder, "No runner at " + folder + ": package.sh builds it (npm run build:runner in admin_ui)"},
		{node, part, "The runner answered, but not what the check expects: {'id': 2, 'ok': True, 'bars': 50, 'alerts': []}"},
	} {
		if said, err := Try(t.Context(), one.node, one.program, log); err == nil || err.Error() != one.want {
			t.Errorf("%v, %v; not %s", said, err, one.want)
		}
	}
}

const cross = `//@version=6
indicator("Cross")
fast = input.int(5, "Fast")
plot(ta.ema(close, fast), "Fast")
alertcondition(ta.crossover(ta.ema(close, fast), ta.ema(close, 13)), title = "Up", message = '{"action": "long"}')
alertcondition(ta.crossunder(ta.ema(close, fast), ta.ema(close, 13)), title = "Down", message = '{"action": "short"}')
`

func TestTheRealRunnerContinuesARunAsAWholeOneGoes(t *testing.T) {
	node, path := runnertest.Real(t)
	r := New(Command(node, path, 256), Options{Timeout: time.Minute, Log: slog.New(slog.DiscardHandler)})
	defer r.Stop()
	if _, err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(cross))
	program := &pine.Program{Source: cross, Rule: pine.Rule{
		Asset: pine.Asset{Provider: pine.Capital, Key: "US100"}, Side: bars.BidSide, Bars: pine.Bars{Kind: pine.TimeBars, Timeframe: "1"},
		Script: pine.Pin{SHA256: hex.EncodeToString(digest[:])}, Inputs: []pine.Input{{ID: "in_0", Value: int64(8)}},
	}}
	made := waves(200)
	loaded, err := r.Load(t.Context(), &Load{Rule: "0123456789ab", Program: program, Bars: made[:160], Continued: new(true)})
	if err != nil || !loaded.Continued || loaded.Bars != 160 || len(loaded.Alerts) == 0 {
		t.Fatalf("%+v, %v", loaded, err)
	}
	if _, err := r.Load(t.Context(), &Load{Rule: "0123456789ac", Program: program, Bars: made[:160]}); err != nil {
		t.Fatal(err)
	}
	raised := 0
	for i := 160; i < 200; i++ {
		continued, err := r.Append(t.Context(), "0123456789ab", made[i:i+1])
		if err != nil {
			t.Fatal(err)
		}
		whole, err := r.Append(t.Context(), "0123456789ac", made[i:i+1])
		if err != nil {
			t.Fatal(err)
		}
		if !continued.Continued || whole.Continued || !reflect.DeepEqual(continued.Alerts, whole.Alerts) || !pyjson.Equal(continued.Plots, whole.Plots) {
			t.Errorf("bar %d: %+v, not %+v", i, continued, whole)
		}
		raised += len(continued.Alerts)
	}
	if checked, err := r.Check(t.Context(), "0123456789ab"); err != nil || checked.Same == nil || !*checked.Same || checked.Compared != 40 || !checked.Continued || raised == 0 {
		t.Errorf("%+v, %v, %d alerts", checked, err, raised)
	}
	if err := r.Unload(t.Context(), "0123456789ab"); err != nil {
		t.Error(err)
	}
	program.Script.SHA256 = strings.Repeat("0", 64)
	if _, err := r.Load(t.Context(), &Load{Rule: "0123456789ab", Program: program, Bars: made}); err == nil || !strings.Contains(err.Error(), "not the version the rule pinned") {
		t.Errorf("another source than the one pinned: %v", err)
	}
}

// waves are bars of a minute that rise and fall.
func waves(count int64) []bars.Candle {
	made, last := trialMade(count), 25_000.0
	for i := range made {
		price := math.Round(25_000 + 40*math.Sin(float64(i)/7) + 9*math.Sin(float64(i)/2))
		made[i].OHLC = bars.OHLC{Open: last, High: max(last, price) + 1, Low: min(last, price) - 1, Close: price}
		last = price
	}
	return made
}
