package runstest

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// ── what a step is given ──

// rows are those given as the database would give them: their moments and their days are marked.
func rows(given *pyjson.Object, key string) []*pyjson.Object {
	if given.Get(key) == nil {
		return nil
	}
	rows := []*pyjson.Object{}
	for _, row := range given.Objects(key) {
		read := &pyjson.Object{}
		for name, value := range row.All() {
			if marked, is := value.(*pyjson.Object); is && marked.Len() == 1 {
				if at := marked.Text("$at"); at != "" {
					value, _, _ = pytime.Parse(at)
				} else if on := marked.Text("$on"); on != "" {
					value, _ = pytime.ParseDate(on)
				} else if number := marked.Text("$decimal"); number != "" {
					value, _ = strconv.ParseFloat(number, 64)
				}
			}
			read.Set(name, value)
		}
		rows = append(rows, read)
	}
	return rows
}

func by(given *pyjson.Object) backtests.By {
	who := given.In("by")
	return backtests.By{Maker: who.Text("made_by"), Through: who.Text("made_via"), Experiment: who.Text("experiment"), LockBox: who.In("lockbox")}
}

func orders(given *pyjson.Object) *backtests.Orders {
	of := given.In("orders")
	if of == nil {
		return nil
	}
	samples := map[string][]float64{}
	for name := range of.In("samples").Keys() {
		samples[name] = []float64{}
		for _, one := range of.In("samples").List(name) {
			number, _ := pyjson.Number(one)
			samples[name] = append(samples[name], number)
		}
	}
	return &backtests.Orders{From: day(of, "from"), To: day(of, "to"), Samples: samples}
}

// day is one given.
func day(of *pyjson.Object, key string) pytime.Date {
	found, err := pytime.ParseDate(of.Text(key))
	if err != nil {
		panic(err)
	}
	return found
}

// texts are those given, nil when there are none.
func texts(of *pyjson.Object, key string) []string {
	if of.Get(key) == nil {
		return nil
	}
	all := []string{}
	for _, one := range of.List(key) {
		all = append(all, one.(string))
	}
	return all
}

// number is one given, nil when none is.
func number(of *pyjson.Object, key string) *float64 {
	if found, is := pyjson.Number(of.Get(key)); is {
		return &found
	}
	return nil
}

// count is a whole number given, 0 when none is.
func count(of *pyjson.Object, key string) int {
	found, _ := pyjson.Whole(of.Get(key))
	return int(found)
}

// Text is what is given as Python writes it.
func Text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// namedAsItPasses says a verdict as the Python did, a failed check by the name it has when it passes, and its percentages with
// their space: the rest of the answer stays held. The words a failure is said in now are held by the verdict's own tests.
func namedAsItPasses(found *verdict.Judgement) *verdict.Judgement {
	var failed []string
	for i, check := range found.Checks {
		found.Checks[i].Detail = reference.Spaced(check.Detail)
		if check.State == verdict.Fail {
			failed = append(failed, pytext.Lower(check.Label))
		}
	}
	if len(failed) > 0 {
		found.Verdict.Sentence = "Not to be believed yet: " + strings.Join(failed, ", ") + "."
	}
	return found
}

// several is what became of runs that something was asked of together.
func several(name string, made []string, left []backtests.Left, err error) (any, error) {
	kept := []any{}
	for _, one := range left {
		kept = append(kept, one.Object())
	}
	return pyjson.Obj(name, made, "kept", kept), err
}

// with are the rows that say this under a key, every one for "".
func with(rows []*pyjson.Object, key, said string) []*pyjson.Object {
	kept := []*pyjson.Object{}
	for _, row := range rows {
		if said == "" || row.Get(key) == said {
			kept = append(kept, row)
		}
	}
	return kept
}

// ofTheRuns are the steps of the service itself.
var ofTheRuns = map[string]do{
	"create": func(l *Living, given *pyjson.Object) (any, error) {
		body, _ := given.Get("body").(*pyjson.Object)
		return l.Create(body, backtests.Given{
			Signals: rows(given, "signals"), Positions: rows(given, "positions"), Orders: orders(given),
			Capital: number(given, "capital"), By: by(given),
		})
	},
	"extend": func(l *Living, given *pyjson.Object) (any, error) {
		return l.Extend(given.Text("run"), &backtests.Again{
			First: day(given, "from"), Last: day(given, "to"), Name: given.Text("name"), Nightly: given.In("nightly"), Forward: given.In("forward"),
			Signals: rows(given, "signals"), Positions: rows(given, "positions"),
		})
	},
	"calibrate": func(l *Living, given *pyjson.Object) (any, error) {
		return l.Calibrate(given.Text("run"), &backtests.Calibration{
			Name: given.Text("name"), Changes: given.In("changes"), Orders: orders(given), Said: given.In("calibrated"),
		})
	},
	"cell": func(l *Living, given *pyjson.Object) (any, error) {
		return l.RunCell(given.Text("run"), count(given, "cell"), nil, by(given))
	},
	"model_check": func(l *Living, given *pyjson.Object) (any, error) {
		return l.ModelCheck(given.Text("run"), by(given))
	},
	"stress": func(l *Living, given *pyjson.Object) (any, error) {
		return l.Stress(given.Text("run"), given.Text("kind"), by(given))
	},
	"without_caps": func(l *Living, given *pyjson.Object) (any, error) {
		return l.WithoutCaps(given.Text("run"), by(given))
	},
	"cancel": func(l *Living, given *pyjson.Object) (any, error) { return l.Cancel(given.Text("run")) },
	"delete": func(l *Living, given *pyjson.Object) (any, error) { return nil, l.Delete(given.Text("run")) },
	"delete_many": func(l *Living, given *pyjson.Object) (any, error) {
		removed, left, err := l.DeleteAll(texts(given, "runs"))
		return several("removed", removed, left, err)
	},
	"update": func(l *Living, given *pyjson.Object) (any, error) {
		of := given.In("changes")
		changes := backtests.Changes{Tags: texts(of, "tags")}
		if name, is := of.Get("name").(string); is {
			changes.Name = &name
		}
		if favourite, is := of.Get("favourite").(bool); is {
			changes.Favourite = &favourite
		}
		return l.Update(given.Text("run"), changes)
	},
	"favourites": func(l *Living, given *pyjson.Object) (any, error) {
		changed, left, err := l.SetFavourites(texts(given, "runs"), given.Get("favourite") == true)
		return several("changed", changed, left, err)
	},
	"remake": func(l *Living, given *pyjson.Object) (any, error) {
		if given.Get("stale") == true {
			return l.Remake(l.Stale())
		}
		chosen, err := l.CheckRemakes(texts(given, "runs"))
		if err != nil {
			return nil, err
		}
		return l.Remake(chosen)
	},
	"remake_preview": func(l *Living, _ *pyjson.Object) (any, error) { return l.RemakePreview(), nil },
	"remaking":       func(l *Living, _ *pyjson.Object) (any, error) { return l.Remaking(), nil },
	"stop_remaking":  func(l *Living, _ *pyjson.Object) (any, error) { return l.StopRemaking() },
	"newest_of":      func(l *Living, given *pyjson.Object) (any, error) { return l.NewestOf(given.Text("run")), nil },

	"no_entry": func(l *Living, given *pyjson.Object) (any, error) { return nil, l.MarkNoEntry(day(given, "day")) },
	"keep_since": func(l *Living, given *pyjson.Object) (any, error) {
		return nil, l.KeepReportSince(given.Text("owner"), day(given, "day"))
	},
	"nothing_to": func(l *Living, given *pyjson.Object) (any, error) {
		return nil, l.MarkNothingToReport(given.Text("owner"), day(given, "day"))
	},
	"report_since": func(l *Living, given *pyjson.Object) (any, error) {
		since, nothingTo := l.ReportSince(given.Text("owner"))
		return []any{pyjson.TextOrNull(since), pyjson.TextOrNull(nothingTo)}, nil
	},
	"newest_report": func(l *Living, given *pyjson.Object) (any, error) {
		newest, is := l.NewestReport(given.Text("owner"))
		if !is {
			return nil, nil
		}
		return pyjson.Obj("run_id", newest.Run, "from", pyjson.TextOrNull(newest.From), "to", pyjson.TextOrNull(newest.To), "state", string(newest.State)), nil
	},
	"settle_reports": func(l *Living, _ *pyjson.Object) (any, error) { return l.SettleReports() },
	"set_reference":  func(l *Living, given *pyjson.Object) (any, error) { return l.SetReference(given.Text("run")) },
	"reference":      func(l *Living, given *pyjson.Object) (any, error) { return l.ReferenceOf(given.Text("run")), nil },
	"paper":          func(l *Living, given *pyjson.Object) (any, error) { return l.Paper(given.Get("reports") == true), nil },
	"stale_paper": func(l *Living, _ *pyjson.Object) (any, error) {
		days := []any{}
		for _, one := range l.StalePaperDays() {
			days = append(days, []any{one.Owner, one.Day, one.Run})
		}
		return days, nil
	},
	"prune_paper": func(l *Living, given *pyjson.Object) (any, error) {
		kept := map[string]bool{}
		for _, owner := range texts(given, "keep") {
			kept[owner] = true
		}
		return l.PrunePaper(count(given, "days"), day(given, "today"), kept)
	},

	"measure": func(l *Living, given *pyjson.Object) (any, error) {
		return l.MeasureTurbos(day(given, "from"), day(given, "to"))
	},
	"turbo_model": func(l *Living, _ *pyjson.Object) (any, error) { return l.TurboModel(), nil },
	"storage":     func(l *Living, _ *pyjson.Object) (any, error) { return l.Storage(), nil },
	"clear_answers": func(l *Living, _ *pyjson.Object) (any, error) {
		gone, freed, err := l.ClearAnswers()
		return pyjson.Obj("removed", gone, "bytes", freed), err
	},
	"prune_answers": func(l *Living, _ *pyjson.Object) (any, error) { return l.PruneAnswers() },
	"delete_former": func(l *Living, _ *pyjson.Object) (any, error) { return pyjson.Obj("removed", l.DeleteFormer()), nil },

	"get":   func(l *Living, given *pyjson.Object) (any, error) { return l.Get(given.Text("run")) },
	"state": func(l *Living, given *pyjson.Object) (any, error) { return l.StateOf(given.Text("run")) },
	"list": func(l *Living, given *pyjson.Object) (any, error) {
		return l.List(backtests.Filter{Maker: given.Text("made_by"), Experiment: given.Text("experiment"), Script: given.Text("script")}, count(given, "offset"), count(given, "limit")), nil
	},
	"line": func(l *Living, _ *pyjson.Object) (any, error) {
		return []any{l.OperatorWaiting(), l.WaitingOf("claude"), l.Idle(), l.UnderWay()}, nil
	},
	"results": func(l *Living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		days, err := l.Days(run)
		if err != nil {
			return nil, err
		}
		trades, err := l.Trades(run)
		if err != nil {
			return nil, err
		}
		signals, err := l.Signals(run)
		if err != nil {
			return nil, err
		}
		edge, _ := l.Edge(run)
		baseline, _ := l.Baseline(run)
		beside, _ := l.Reconciliation(run)
		check, _ := l.Checked(run)
		on := given.Text("day")
		return pyjson.Obj(
			"days", days, "trades", with(trades, "day", on), "signals", with(with(signals, "day", on), "fate", given.Text("fate")),
			"edge", edge, "baseline", baseline, "reconciliation", beside, "model_check", check,
		), nil
	},
	"sweep":      func(l *Living, given *pyjson.Object) (any, error) { return l.Sweep(given.Text("run")) },
	"breakdowns": func(l *Living, given *pyjson.Object) (any, error) { return l.Breakdowns(given.Text("run")) },
	"risks": func(l *Living, given *pyjson.Object) (any, error) {
		risks, err := l.Risks(given.Text("run"))
		if err != nil {
			return nil, err
		}
		days := []any{}
		for day, risk := range risks {
			said := risk.Object()
			if given.Get("short") == true {
				said = risk.Short()
			}
			days = append(days, []any{day, said})
		}
		return days, nil
	},
	"to_live": func(l *Living, given *pyjson.Object) (any, error) { return l.ToLive(given.Text("run")) },
	"kept": func(l *Living, given *pyjson.Object) (any, error) {
		return l.Kept(given.Text("run"), given.Text("name"))
	},
	"keep": func(l *Living, given *pyjson.Object) (any, error) {
		return nil, l.Keep(given.Text("run"), given.Text("name"), given.Get("content"))
	},
	"judged": func(l *Living, given *pyjson.Object) (any, error) {
		judged, err := l.Judged(given.Text("run"))
		if judged == nil {
			return nil, err
		}
		return namedAsItPasses(judged).Object(), err
	},
	"chosen_in": func(l *Living, given *pyjson.Object) (any, error) { return l.ChosenIn(given.Text("run")) },
	"identity": func(l *Living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		request, err := l.RequestOf(run)
		if err != nil {
			return nil, err
		}
		version, err := l.MadeWith(run)
		return []any{pyjson.TextOrNull(l.ConfigurationOf(run)), l.StrategyOf(run), pyjson.TextOrNull(version), request.In("source").In("from_rule").Get("id")}, err
	},
	"twins": func(l *Living, given *pyjson.Object) (any, error) {
		return []any{pyjson.TextOrNull(l.TwinUnderWay(given.Text("run"))), pyjson.TextOrNull(l.TwinOf(given.Text("run")))}, nil
	},
	"decomposition": func(l *Living, given *pyjson.Object) (any, error) { return l.Decomposition(given.Text("run")) },
	"offered":       offered,

	"file": func(l *Living, given *pyjson.Object) (any, error) {
		path := filepath.Join(l.root, given.Text("path"))
		content, is := given.Get("text").(string)
		if !is {
			_ = os.Remove(path)
			return nil, nil
		}
		if err := write(path, content); err != nil {
			return nil, err
		}
		if used, is := pyjson.Whole(given.Get("used")); is {
			return nil, os.Chtimes(path, time.Unix(used, 0), time.Unix(used, 0))
		}
		return nil, nil
	},
	"end": func(l *Living, given *pyjson.Object) (any, error) {
		run := given.Text("run")
		folder := filepath.Join(l.root, "backtests", "runs", run)
		if run == "measure" {
			folder = filepath.Join(l.root, "backtests", "_turbo_model")
		}
		for name, content := range given.In("files").All() {
			if err := write(filepath.Join(folder, name), content.(string)); err != nil {
				return nil, err
			}
		}
		if said := given.Text("said"); said != "" {
			output := filepath.Join(folder, "output.log")
			before, err := os.ReadFile(output)
			if err == nil {
				err = write(output, string(before)+said)
			}
			if err != nil {
				return nil, err
			}
		}
		for name, content := range given.In("kernel").All() {
			if err := write(filepath.Join(l.root, "cgroup", name), content.(string)); err != nil {
				return nil, err
			}
		}
		l.mu.Lock()
		program := l.programs[run]
		l.mu.Unlock()
		if program == nil {
			return nil, fmt.Errorf("no program makes %s", run)
		}
		program.end(process.Exit(count(given, "code")))
		return nil, nil
	},
	"stop": func(l *Living, _ *pyjson.Object) (any, error) {
		l.Stop()
		return nil, nil
	},
	"start": func(l *Living, given *pyjson.Object) (any, error) {
		l.code = given.Text("code")
		l.born()
		l.Work()
		return nil, nil
	},
	"wait": func(l *Living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.now = l.now.Add(time.Duration(count(given, "seconds")) * time.Second)
		return nil, nil
	},
	"cannot_start": func(l *Living, given *pyjson.Object) (any, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.fails = given.Text("why")
		return nil, nil
	},
}

// offered is the form without the settings that came after the Python, which has none of them.
func offered(l *Living, given *pyjson.Object) (any, error) {
	form, err := l.Offered(number(given, "balance"))
	if err != nil {
		return nil, err
	}
	came := []string{"size_to_day_loss", "stop_overshoot_percent"}
	for _, rule := range backtests.OwnRules {
		came = append(came, rule.Settings()...)
	}
	fields, _ := form.Get("fields").([]*pyjson.Object)
	return form.Set("fields", slices.DeleteFunc(fields, func(one *pyjson.Object) bool {
		return slices.Contains(came, one.Text("name"))
	})), nil
}
