package portfolios

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	calm  = "aaaaaaaaaaaa"
	other = "bbbbbbbbbbbb"
	copy1 = "cccccccccccc"
	short = "dddddddddddd"
)

// world is an admin of runs made up: each configuration's days, their results in percent of an account of 1,000 €.
type world struct {
	t       *testing.T
	folder  string
	service *Service
	of      []*pyjson.Object
}

func runID(number int) string { return fmt.Sprintf("20261201-100000-%06x", number) }

// dayAt is the weekday so many weekdays after 2 November 2026, a Monday.
func dayAt(n int) string {
	return pytime.DateOf(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)).Add(n/5*7 + n%5).String()
}

func (w *world) write(path, content string) {
	w.t.Helper()
	path = filepath.Join(w.folder, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// run writes a finished run: made is the result of each of its days, hour when its one trade of each was bought.
func (w *world) run(number int, extra string, hour int, made ...float64) string {
	id, account := runID(number), 1000.0
	var days, trades []string
	for i, percent := range made {
		won := account * percent / 100
		account += won
		days = append(days, fmt.Sprintf(`{"day": %q, "status": "tested", "profit_loss": %v, "equity": %v}`, dayAt(i), won, account))
		if percent != 0 {
			trades = append(trades, fmt.Sprintf(`{"day": %q, "direction": "long", "profit_loss": %v, "performance_percent": %v, "entry": {"filled_at": "%sT%02d:00:00Z"}, "exit": {"filled_at": "%sT%02d:30:00Z"}}`,
				dayAt(i), won, percent, dayAt(i), hour, dayAt(i), hour))
		}
	}
	w.write("runs/"+id+"/status.json", `{"state": "done"}`)
	w.write("runs/"+id+"/request.json", fmt.Sprintf(`{"kind": "run", "name": "run", "from": %q, "to": %q%s}`, dayAt(0), dayAt(len(made)-1), extra))
	w.write("runs/"+id+"/settings.json", `{}`)
	w.write("runs/"+id+"/summary.json", fmt.Sprintf(`{"made_with": {"code": "x"}, "figures": {"trades": %d, "days": %d}, "days": {"tested": %d}}`, len(trades), len(made), len(made)))
	w.write("runs/"+id+"/days.json", "["+strings.Join(days, ",")+"]")
	w.write("runs/"+id+"/trades.json", "["+strings.Join(trades, ",")+"]")
	return id
}

func (w *world) configuration(id, name string, runs ...string) {
	listed := []any{}
	for _, run := range runs {
		listed = append(listed, pyjson.Obj("run", run))
	}
	w.of = append(w.of, pyjson.Obj("id", id, "name", name, "run", runs[0], "runs", listed, "indice", "us100", "modelled", false, "stale", true,
		"nightly", false, "from", dayAt(0), "to", dayAt(20), "total_percent", 1.0, "experiment", nil))
}

func aWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, folder: t.TempDir()}
	now := func() time.Time { return time.Date(2026, 12, 20, 21, 0, 0, 0, time.UTC) }
	w.service = &Service{
		Folder: filepath.Join(w.folder, "portfolios"), Now: now,
		Runs:       backtests.New(backtests.Options{Folder: w.folder, Log: slog.New(slog.DiscardHandler)}),
		Journal:    experiments.Open(filepath.Join(w.folder, "_research", "experiments.jsonl"), filepath.Join(w.folder, "_research", "lockbox.json"), now),
		Strategies: func(context.Context) ([]*pyjson.Object, error) { return w.of, nil },
	}
	// The base loses every other day, what complements it wins those, a third takes the base's own trades, a fourth is short.
	base, won, same := []float64{}, []float64{}, []float64{}
	for i := range 20 {
		if i%2 == 0 {
			base, won, same = append(base, -2), append(won, 1.5), append(same, -1.9)
		} else {
			base, won, same = append(base, 3), append(won, -1), append(same, 3.1)
		}
	}
	w.configuration(calm, "Base", w.run(1, "", 10, base...))
	w.configuration(other, "Other", w.run(2, "", 14, won...))
	w.configuration(copy1, "Same", w.run(3, "", 10, same...))
	w.configuration(short, "Short", w.run(4, "", 12, 1, 1, 1))
	return w
}

func (w *world) refused(err error, kind refuse.Kind, words string) {
	w.t.Helper()
	if !refuse.Is(err, kind) || !strings.Contains(err.Error(), words) {
		w.t.Errorf("refused %v, not %q", err, words)
	}
}

func half(ids ...string) []Share {
	found := []Share{}
	for _, id := range ids {
		found = append(found, Share{Configuration: id})
	}
	return found
}

func TestATryReadsTheRunsAndKeepsNothing(t *testing.T) {
	w := aWorld(t)
	whole, err := w.service.Try(t.Context(), Asked{Members: half(calm, other)})
	if err != nil {
		t.Fatal(err)
	}
	first := whole.Objects("by_day")[0]
	if whole.Get("sessions") != 20 || whole.Get("capital") != 1000.0 || first.Get("made") != -0.25 { // half of -2 and half of +1.5
		t.Errorf("%v sessions of %v €, the first %v", whole.Get("sessions"), whole.Get("capital"), first.Get("made"))
	}
	if member := whole.Objects("members")[0]; member.Get("share") != 50.0 || member.Get("run") != runID(1) || member.Get("stale") != true {
		t.Errorf("%v", member)
	}
	if judged := whole.In("judged"); len(judged.Objects("checks")) < 5 || judged.In("verdict").Get("tone") != "fail" { // its members rest on 20 trades each
		t.Errorf("%v", judged)
	}
	if _, err := os.Stat(w.service.path()); err == nil {
		t.Error("a try was kept")
	}
}

// A day is read from the newest run that tested it, whichever run made the others.
func TestAMemberIsReadFromEachOfItsRuns(t *testing.T) {
	w := aWorld(t)
	newest := w.run(9, "", 10, 7, 7)
	w.of[0].Set("run", newest).Set("runs", []any{pyjson.Obj("run", newest), pyjson.Obj("run", runID(1)), pyjson.Obj("run", runID(77))}) // the last is gone
	whole, err := w.service.Try(t.Context(), Asked{Members: half(calm, other)})
	if err != nil {
		t.Fatal(err)
	}
	days := whole.Objects("by_day")
	if days[0].List("members")[0] != 7.0 || days[2].List("members")[0] != -2.0 {
		t.Errorf("%v then %v", days[0], days[2])
	}
}

func TestWhatNoPortfolioIs(t *testing.T) {
	w := aWorld(t)
	for _, one := range []struct {
		asked Asked
		kind  refuse.Kind
		said  string
	}{
		{Asked{Members: half(calm)}, refuse.Invalid, "2 to 4 configurations"},
		{Asked{Members: half(calm, other, copy1, short, "eeeeeeeeeeee")}, refuse.Invalid, "2 to 4 configurations"},
		{Asked{Members: half(calm, calm)}, refuse.Invalid, "in a portfolio once"},
		{Asked{Members: half(calm, "../x")}, refuse.Invalid, "is no configuration"},
		{Asked{Members: []Share{{calm, 60}, {other, 50}}}, refuse.Invalid, "The shares come to over 100% of the account"},
		{Asked{Members: []Share{{calm, 60}, {other, 0}}}, refuse.Invalid, "Each share is over 0% and 100% at most"},
		{Asked{Members: half(calm, "eeeeeeeeeeee")}, refuse.NotFound, "No configuration eeeeeeeeeeee"},
		{Asked{Members: half(calm, other), Capital: new(0.5)}, refuse.Invalid, "The account starts with"},
		{Asked{Members: half(calm, other), Loss: new(-3.0)}, refuse.Invalid, "The loss of the shared day is over 0% and "},
		{Asked{Members: half(calm, other), Target: new(101.0)}, refuse.Invalid, "The target of the shared day"},
	} {
		_, err := w.service.Try(t.Context(), one.asked)
		w.refused(err, one.kind, one.said)
	}
}

func TestAPortfolioIsKeptChangedAndRemoved(t *testing.T) {
	w := aWorld(t)
	made, err := w.service.Save(t.Context(), Asked{Name: "  Two \n sides ", Members: []Share{{calm, 60}, {other, 30}}}, By{Maker: Operator})
	if err != nil {
		t.Fatal(err)
	}
	id := made.Text("id")
	if !IsID(id) || made.Get("name") != "Two sides" || made.Get("made_by") != Operator {
		t.Errorf("%v", made)
	}
	_, err = w.service.Save(t.Context(), Asked{Name: "two sides", Members: half(calm, other)}, By{Maker: Operator})
	w.refused(err, refuse.NotPossible, "There is a portfolio named")
	all, err := w.service.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	line, revision := all.Objects("portfolios")[0], all.Text("revision")
	if line.In("headline").Get("sessions") != 20 || line.Get("why_not") != nil {
		t.Errorf("%v", line)
	}
	if err := w.service.Change(id, revision, Changes{Name: new("Renamed"), Capital: new(5000.0), Limits: true, Loss: new(3.0)}); err != nil {
		t.Fatal(err)
	}
	w.refused(w.service.Change(id, revision, Changes{Name: new("Again")}), refuse.NotPossible, "changed meanwhile")
	whole, err := w.service.One(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	kept := whole.In("kept")
	if kept.Get("name") != "Renamed" || whole.Get("capital") != 5000.0 || whole.In("shared_limit").Get("loss_percent") != 3.0 || kept.Objects("members")[0].Get("share") != 60.0 {
		t.Errorf("%v", kept)
	}
	w.refused(w.service.Remove(id, nil, By{Maker: Claude}), refuse.NotPossible, "is the operator's")
	if err := w.service.Remove(id, new(whole.Text("revision")), By{Maker: Operator}); err != nil {
		t.Fatal(err)
	}
	_, err = w.service.One(t.Context(), id)
	w.refused(err, refuse.NotFound, "No portfolio "+id)
}

// A file that cannot be read is said, never taken for none and written over.
func TestAFileThatCannotBeReadIsNotWrittenOver(t *testing.T) {
	w := aWorld(t)
	w.write("portfolios/portfolios.json", `{"portfolios": [`)
	_, err := w.service.Save(t.Context(), Asked{Name: "A", Members: half(calm, other)}, By{Maker: Operator})
	w.refused(err, refuse.NotPossible, "cannot be read")
	if kept, _ := os.ReadFile(w.service.path()); string(kept) != `{"portfolios": [` {
		t.Errorf("written over: %s", kept)
	}
}

// One whose configuration is gone stays in the list, which says why it cannot be read.
func TestAPortfolioWhoseMemberIsGoneIsListed(t *testing.T) {
	w := aWorld(t)
	made, err := w.service.Save(t.Context(), Asked{Name: "A", Members: half(calm, other)}, By{Maker: Claude, Via: "mac"})
	if err != nil {
		t.Fatal(err)
	}
	w.of = w.of[1:]
	all, err := w.service.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if line := all.Objects("portfolios")[0]; line.Get("headline") != nil || !strings.Contains(line.Text("why_not"), calm) || line.Get("made_via") != "mac" {
		t.Errorf("%v", line)
	}
	// It is there, so its page says why it cannot be read: a 404 would say that there is no such portfolio.
	_, err = w.service.One(t.Context(), made.Text("id"))
	w.refused(err, refuse.NotPossible, "can no longer be read")
}

// Choosing among candidates is as many tries of the experiment's family, one at least.
func TestAPortfolioCountsItsTries(t *testing.T) {
	w := aWorld(t)
	opened, err := w.service.Journal.New(experiments.Opening{Title: "T", Hypothesis: "h", Family: "f", MotivatedBy: []any{dayAt(0)}})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Text("experiment")
	made, err := w.service.Save(t.Context(), Asked{Name: "A", Members: half(calm, other), Experiment: id, Screened: 12}, By{Maker: Claude})
	if err != nil {
		t.Fatal(err)
	}
	found, err := w.service.Journal.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if found.Trials != 12 || len(found.Runs) != 1 || found.Runs[0].Run != made.Text("id") || found.Runs[0].Kind != "portfolio" {
		t.Errorf("%d trials, %+v", found.Trials, found.Runs)
	}
	if made.In("experiment").Get("title") != "T" {
		t.Errorf("%v", made)
	}
	// Its motivating day is taken out beside the whole.
	whole, err := w.service.One(t.Context(), made.Text("id"))
	if err != nil {
		t.Fatal(err)
	}
	if whole.In("without_motivating").Get("left_out") != 1 {
		t.Errorf("%v", whole.Get("without_motivating"))
	}
	if _, err := w.service.Journal.Conclude(id, experiments.Rejected, "n", "", nil); err != nil {
		t.Fatal(err)
	}
	_, err = w.service.Save(t.Context(), Asked{Name: "B", Members: half(calm, copy1), Experiment: id}, By{Maker: Claude})
	w.refused(err, refuse.NotPossible, "")
}

func TestClaudeKeepsThirtyAtMost(t *testing.T) {
	w := aWorld(t)
	for i := range mostClaudes {
		if _, err := w.service.Save(t.Context(), Asked{Name: fmt.Sprint(i), Members: half(calm, other)}, By{Maker: Claude}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := w.service.Save(t.Context(), Asked{Name: "more", Members: half(calm, other)}, By{Maker: Claude})
	w.refused(err, refuse.NotPossible, "Claude keeps 30")
	if _, err := w.service.Save(t.Context(), Asked{Name: "mine", Members: half(calm, other)}, By{Maker: Operator}); err != nil {
		t.Error(err)
	}
}

func TestPartnersOfAConfiguration(t *testing.T) {
	w := aWorld(t)
	w.of = append(w.of, w.of[1].Clone().Set("id", "ffffffffffff").Set("name", "Made up").Set("modelled", true),
		w.of[1].Clone().Set("id", "999999999999").Set("indice", "ger40"))
	found, err := w.service.Partners(t.Context(), Wanted{About: "configuration:" + calm})
	if err != nil {
		t.Fatal(err)
	}
	rows, copies := found.Objects("rows"), found.Objects("copies_of_base")
	if len(rows) != 1 || rows[0].Get("configuration") != other || len(copies) != 1 || copies[0].Get("configuration") != copy1 ||
		found.Get("too_short") != 1 || found.Get("made_up_left_out") != 1 || found.Get("screened") != 2 {
		t.Errorf("%v", found)
	}
	if found, err = w.service.Partners(t.Context(), Wanted{Base: calm, MadeUp: true}); err != nil || found.Get("made_up_left_out") != 0 || found.Get("screened") != 3 {
		t.Errorf("%v, %v", found, err)
	}
	_, err = w.service.Partners(t.Context(), Wanted{})
	w.refused(err, refuse.Invalid, "Say which configuration")
	_, err = w.service.Partners(t.Context(), Wanted{Base: "eeeeeeeeeeee"})
	w.refused(err, refuse.NotFound, "No configuration")
}

// On a cause, only the sessions noted with it rank: those its measure alone met are none of them.
func TestPartnersOnACause(t *testing.T) {
	w := aWorld(t)
	asked := ""
	w.service.Cause = func(_ context.Context, about, cause string) (*pyjson.Object, error) {
		asked = about + " " + cause
		return pyjson.Obj("strategy", about, "base", runID(1), "sessions", []*pyjson.Object{
			pyjson.Obj("day", dayAt(0), "noted", true), pyjson.Obj("day", dayAt(1), "noted", false), pyjson.Obj("day", dayAt(2), "noted", true)}), nil
	}
	found, err := w.service.Partners(t.Context(), Wanted{Base: calm, Cause: "whipsaw"})
	if err != nil {
		t.Fatal(err)
	}
	if on := found.In("on"); asked != "configuration:"+calm+" whipsaw" || on.Get("sessions") != 2 || on.Get("hypothesis_only") != true ||
		found.In("cause").Get("cause") != "whipsaw" {
		t.Errorf("%s: %v", asked, found)
	}
}

func TestSharesOfAnAddress(t *testing.T) {
	found, err := Shares([]string{calm + ":60", " " + other})
	if err != nil || found[0] != (Share{calm, 60}) || found[1] != (Share{other, 0}) {
		t.Errorf("%v, %v", found, err)
	}
	for _, wrong := range []string{calm + ":", calm + ":x", calm + ":-3", calm + ":nan"} {
		if _, err := Shares([]string{wrong}); err == nil {
			t.Errorf("%s was taken", wrong)
		}
	}
}

func TestAPortfolioToFollow(t *testing.T) {
	w := aWorld(t)
	made, err := w.service.Save(t.Context(), Asked{Name: "A", Members: half(calm, other)}, By{Maker: Operator})
	if err != nil {
		t.Fatal(err)
	}
	found, err := w.service.Followed(t.Context(), made.Text("id"))
	if err != nil || found.Best != calm || len(found.Members) != 2 || found.Members[1].LastDay != dayAt(19) {
		t.Errorf("%+v, %v", found, err)
	}
	if run, err := w.service.RunOf(t.Context(), other); run != runID(2) || err != nil {
		t.Errorf("%s, %v", run, err)
	}
}
