package study

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/rulecheck"
)

// A check reads no data: it runs the script on so many made-up minutes, and reads a library through an indicator that
// imports it.
const (
	checkBars    = 300
	libraryCheck = "//@version=6\nindicator(\"Library check\")\nimport user/%s/1 as checked\nplot(close)\n"
)

// madeUp are bars of so many seconds over the made-up minutes, their prices going round every so many bars, the close
// faster than the rest.
func madeUp(seconds, round, faster int) []bars.Candle {
	length := int64(seconds) * 1000
	made := make([]bars.Candle, int(math.Ceil(checkBars*60_000/float64(length))))
	for i := range made {
		turn, closed := float64(i%round), float64(i*faster%round)
		made[i] = bars.Candle{
			OpenTime: int64(i) * length, Volume: 1, CloseTime: int64(i+1) * length,
			OHLC: bars.OHLC{Open: 100 + turn, High: 101 + turn, Low: 99 + turn, Close: 100 + closed},
		}
	}
	return made
}

// madeUpSeries answers another series a check asks, in bars of the length asked. A ticker WATA has not is refused, as a
// run would refuse it.
func madeUpSeries(_ context.Context, ask runner.Ask) ([]bars.Candle, error) {
	if _, is := pine.ParseTicker(ask.Ticker); !is {
		return nil, fmt.Errorf("No such asset in WATA: %s", pytext.Repr(ask.Ticker)) //nolint:staticcheck // the sentence of the Python
	}
	seconds, is := pine.TimeframeSeconds(ask.Timeframe)
	if !is {
		seconds = 60
	}
	return slices.DeleteFunc(madeUp(int(seconds), 5, 2), func(bar bars.Candle) bool {
		at := float64(bar.OpenTime)
		return ask.From != nil && at < *ask.From || ask.To != nil && at > *ask.To
	}), nil
}

// checked is the load a check asks of the runner.
type checked struct {
	script    string // what the runner runs: the source, or the indicator that reads a library
	libraries []rulecheck.Library
	digests   []string // the libraries' sha256
	kind      pine.Kind
	source    string // the one TradingView's rules are read on
}

func (s *Study) checkLoad(request *pyjson.Object) (*checked, error) {
	rules := pine.NewRules(s.Scripts)
	var source, name string
	own := rulecheck.Library{ID: draftID}
	var facts pine.Facts
	var err error
	if request.Get("source") != nil {
		source, _ = request.Get("source").(string)
		if facts, err = pine.ReadFacts(source); err != nil {
			return nil, err
		}
		name = pytext.Str(or(request.Get("name"), "Draft"))
	} else {
		script, version, err := s.saved(request)
		if err != nil {
			return nil, err
		}
		number, whole := pyjson.Whole(version)
		if !whole {
			return nil, refuse("No version %s", pytext.ReprOf(version))
		}
		if source, err = s.Scripts.Source(script.ID, int(number)); err != nil {
			return nil, err
		}
		if facts, err = pine.ReadFacts(source); err != nil {
			return nil, err
		}
		name, own.ID, own.Version = script.Name, script.ID, int(number)
	}
	own.Name, own.Source = facts.LibraryName, source
	pins, err := rules.LibrariesOf(facts, name)
	if err != nil {
		return nil, err
	}
	sources, err := s.sources(pins)
	if err != nil {
		return nil, err
	}
	load := &checked{script: source, kind: facts.Kind, source: source}
	for i, pin := range pins {
		load.libraries = append(load.libraries, rulecheck.Library{ID: pin.ID, Name: pin.Name, Version: pin.Version, Source: sources[i]})
		load.digests = append(load.digests, pin.SHA256)
	}
	if facts.Kind == pine.Library {
		// A library runs through an indicator that imports it, its own dependencies beside it.
		load.script = fmt.Sprintf(libraryCheck, facts.LibraryName)
		load.libraries, load.digests = append(load.libraries, own), append(load.digests, digestOf(source))
	}
	return load, nil
}

// checkerAnswers are what the checker finds in a source: TradingView's rules (v6) and WATA's tickers, and its rule
// check. Both are null where the checker is not built, or cannot say.
func (s *Study) checkerAnswers(ctx context.Context, source string, libraries []rulecheck.Library, probe bool) ([]any, *rulecheck.Read, error) {
	checker := &rulecheck.Checker{Node: s.Node, Path: s.Checker, Log: s.Log}
	defer checker.Stop()
	rules, err := checker.Validate(ctx, source)
	var read *rulecheck.Read
	if err == nil {
		read, err = checker.RuleCheck(ctx, source, libraries, probe)
	}
	var failed *runner.Failed
	var down *runner.Down
	if errors.Is(err, rulecheck.ErrNoChecker) || errors.As(err, &failed) || errors.As(err, &down) {
		s.doubts(err)
		return nil, nil, nil
	}
	return rules, read, err
}

func listOrNull(list []any) any {
	if list == nil {
		return nil
	}
	return list
}

func (s *Study) check(ctx context.Context, request *pyjson.Object) (*pyjson.Object, error) {
	command := s.Command
	if command == nil {
		node, found := runner.FindNode(s.Node)
		if info, err := os.Stat(s.Runner); !found || err != nil || !info.Mode().IsRegular() {
			return nil, refused("The Pine runner is not there: Node 24 and runner.mjs (npm run build:runner)")
		}
		command = runner.Command(node, s.Runner, s.Memory)
	}
	load, err := s.checkLoad(request)
	if err != nil {
		return nil, err
	}
	read := load.libraries
	if load.kind == pine.Library {
		read = nil
	}
	rules, found, err := s.checkerAnswers(ctx, load.source, read, false)
	if err != nil {
		return nil, err
	}
	var static any
	if found != nil {
		static = pyjson.Obj("check", found.Check, "tradingview_rules", found.TradingView)
	}

	runs := runner.New(command, runner.Options{Timeout: s.Timeout, Series: madeUpSeries, Log: s.Log})
	defer runs.Stop()
	if _, err := runs.Start(ctx); err != nil {
		return nil, err
	}
	libraries := make([]any, len(load.libraries))
	for i, one := range load.libraries {
		libraries[i] = pyjson.Obj("id", one.ID, "name", one.Name, "version", one.Version, "source", one.Source, "sha256", load.digests[i])
	}
	answer, err := runs.Request(ctx, pyjson.Obj(
		"op", "load", "rule", "check0000000", "script", pyjson.Obj("source", load.script, "sha256", digestOf(load.script)),
		"libraries", libraries, "inputs", &pyjson.Object{}, "ticker", "CAPITAL_US100", "timeframe", "1",
		"bars", madeUp(60, 7, 3), "detail", true,
	))
	var failed *runner.Failed
	if errors.As(err, &failed) {
		return pyjson.Obj("ok", false, "error", failed.Said, "tradingview_rules", listOrNull(rules), "rule_check", static), nil
	}
	if err != nil {
		return nil, err
	}

	alerts := &pyjson.Object{}
	for _, one := range answer.Objects("alerts") {
		title := pytext.Str(or(one.Get("title"), or(one.Get("id"), one.Get("type"))))
		count, _ := pyjson.Whole(alerts.Get(title))
		alerts.Set(title, count+1)
	}
	inputs := []any{}
	for _, entry := range answer.Objects("inputs") {
		said := &pyjson.Object{}
		for _, key := range []string{"id", "title", "type", "defval", "options", "minval", "maxval", "step", "tooltip"} {
			if value := entry.Get(key); value != nil {
				said.Set(key, value)
			}
		}
		inputs = append(inputs, said)
	}
	plots := []string{}
	if series := answer.In("series"); series != nil && series.In("plots") != nil {
		plots = slices.Sorted(series.In("plots").Keys())
	}
	versions := runs.Versions().Object()
	return pyjson.Obj(
		"ok", true, "kind", string(load.kind), "title", answer.Get("title"), "inputs", inputs, "plots", plots,
		"alerts_on_made_up_bars", alerts, "warnings", or(answer.Get("warnings"), []any{}),
		"runtime_warnings", or(answer.Get("runtimeWarnings"), []any{}),
		// TradingView's rules (v6 only) and WATA's tickers: null where the checker is not built here.
		"tradingview_rules", listOrNull(rules),
		// What keeps it from being a signal rule as written: the source's part of the rule check (the rule mode).
		"rule_check", static, "milliseconds", answer.Get("milliseconds"),
		// What it ran on: a verdict kept of it is made again on another PineTS.
		"runner", versions, "note", "Made-up bars: what the alerts do on real ones is pine_run's",
	), nil
}
