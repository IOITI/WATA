package forward

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

const followed = "pabcdef01"

// kept is one portfolio of two members, both made again from the same run.
type kept struct {
	of  *portfolios.Followed
	run string
	why error
}

func (k *kept) Followed(_ context.Context, id string) (*portfolios.Followed, error) {
	if id != k.of.ID {
		return nil, refuse.NotFoundf("No portfolio %s", id)
	}
	return k.of, nil
}

func (k *kept) RunOf(context.Context, string) (string, error) { return k.run, k.why }

// together is an evening with a portfolio's check on it, begun on a kept conclusion of its own.
func together(t *testing.T) (*evening, *kept) {
	t.Helper()
	e := anEvening(t)
	journal := e.checks.Journal
	opened, err := journal.New(experiments.Opening{Title: "Two together", Hypothesis: "h", Family: "Together"})
	if err != nil {
		t.Fatal(err)
	}
	experiment := opened.Text("experiment")
	of := &kept{run: e.template, of: &portfolios.Followed{ID: followed, Name: "Two", Experiment: experiment, Best: "aaaaaaaaaaaa",
		Members: []portfolios.FollowedMember{{Configuration: "aaaaaaaaaaaa", Name: "A", LastDay: "2026-10-08", Share: 50},
			{Configuration: "bbbbbbbbbbbb", Name: "B", LastDay: "2026-10-09", Share: 50}}}}
	e.checks.Portfolios = of
	if _, err := e.checks.Start(t.Context(), experiment, followed, nil); err == nil || !strings.Contains(err.Error(), "Only a concluded") {
		t.Errorf("started before its conclusion: %v", err)
	}
	if _, err := journal.Conclude(experiment, experiments.Kept, "n", followed, nil); err != nil {
		t.Fatal(err)
	}
	entry, err := e.checks.Start(t.Context(), experiment, followed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Get("start") != "2026-10-12" { // the Monday after the last day of any member
		t.Errorf("it starts on %v", entry.Get("start"))
	}
	e.id = entry.Text("id")
	return e, of
}

// night asks what is due, after a restart, and gives the last run of each member.
func (e *evening) night(of *kept) (first, second string) {
	e.t.Helper()
	e.made()
	e.checks.Portfolios = of
	for range 12 { // one run a look, the run check's own among them
		if _, err := e.checks.CatchUp(context.Background()); err != nil {
			e.t.Fatal(err)
		}
		for run := range e.listed() {
			if strings.Contains(e.read("runs", run, "status.json"), "queued") && !strings.Contains(e.read("runs", run, "request.json"), e.id) {
				e.finish(run, []any{"cancelled"})
			}
		}
		members := e.entry().In(portfolioKey).Objects("members")
		first, second = members[0].In("last").Text("run"), members[1].In("last").Text("run")
		for i, run := range []string{first, second} {
			if run != "" && strings.Contains(e.read("runs", run, "status.json"), "queued") {
				e.days(run, []float64{1, -0.5}[i])
			}
		}
		e.made()
		e.checks.Portfolios = of
	}
	return first, second
}

// days makes a run end with each of its weekdays at so many percent of an account of 1,000 €.
func (e *evening) days(run string, percent float64) {
	request := read(e.t, e.read("runs", run, "request.json")).(*pyjson.Object)
	first, last, equity := day(e.t, request.Text("from")), day(e.t, request.Text("to")), 1000.0
	rows, trades := []any{}, []any{}
	for of := first; !of.After(last); of = of.Add(1) {
		if of.Weekend() {
			continue
		}
		won := equity * percent / 100
		equity += won
		rows = append(rows, pyjson.Obj("day", of.String(), "status", "tested", "profit_loss", won, "equity", equity))
		trades = append(trades, pyjson.Obj("day", of.String(), "direction", "long", "performance_percent", percent, "profit_loss", won,
			"entry", pyjson.Obj("filled_at", of.String()+"T09:00:00Z"), "exit", pyjson.Obj("filled_at", of.String()+"T09:30:00Z")))
	}
	folder := filepath.Join(e.root, "runs", run)
	e.write(filepath.Join(folder, "status.json"), `{"state": "done"}`)
	e.write(filepath.Join(folder, "days.json"), written(rows))
	e.write(filepath.Join(folder, "trades.json"), written(trades))
	e.write(filepath.Join(folder, "summary.json"), `{"made_with": {"code": "c"}, "figures": {}}`)
}

func figure(value any) float64 { x, _ := pyjson.Number(value); return x }

// Each member is made again on the days that no run had seen, one run at a time, and the whole is set beside the member that
// had done best alone: here 0.25 % a day against 1 %.
func TestAPortfolioIsJudgedAgainstItsBestMemberAlone(t *testing.T) {
	e, of := together(t)
	first, second := e.night(of)
	if first == "" || second == "" || first == second {
		t.Fatalf("asked %q and %q", first, second)
	}
	entry := e.entry()
	judged := entry.In("judgement")
	days := entry.List("days")
	if len(days) < 5 || days[0].([]any)[1] != 0.25 || figure(days[0].([]any)[2]) != 2 {
		t.Fatalf("its days %v", days)
	}
	if judged.Get("verdict") != "behind" || judged.In("against_best").Get("worse_days") == nil {
		t.Errorf("%v", judged)
	}
	if total := figure(judged.Get("cumulative")); total <= 0 || total >= figure(judged.In("alone").Get("total_percent")) {
		t.Errorf("%v", judged)
	}
	// Judged behind for so few days, it goes on: only its days end it.
	if entry.Get("state") != Active {
		t.Errorf("it ended: %v", entry.Get("why"))
	}
	for _, short := range e.checks.All() {
		if short.Get("id") == e.id && short.In(portfolioKey).Objects("members")[0].Has("days") {
			t.Error("its members' days are in the list")
		}
	}
	if board := written(e.checks.Board()); strings.Contains(board, e.id) {
		t.Errorf("set beside the live configuration, whose days are counted otherwise: %s", board)
	}
	if whole, err := e.checks.Check(e.id); err != nil || whole.In(portfolioKey).Get("name") != "Two" {
		t.Errorf("%v, %v", whole, err)
	}
	// Tomorrow each is asked again over a day more, and the run before goes.
	e.now = e.now.AddDate(0, 0, 1)
	again, _ := e.night(of)
	if again == first || e.listed()[first] || !e.listed()[again] {
		t.Errorf("%s then %s, left %v", first, again, e.listed())
	}
}

func TestAPortfoliosCheckEndsAfterItsDaysAndSaysSo(t *testing.T) {
	e, of := together(t)
	e.now = e.now.AddDate(0, 0, 100)
	e.night(of)
	e.checks.Wait()
	if entry := e.entry(); entry.Get("why") != "days" || len(entry.List("days")) < mostTestedDays {
		t.Errorf("after %d days: %v", len(entry.List("days")), entry.Get("why"))
	}
	said := written(e.said)
	if !strings.Contains(said, "Forward check of the portfolio 'Two together' ended") || !strings.Contains(said, "behind its best member alone") {
		t.Errorf("said %s", said)
	}
	if strings.Count(said, "portfolio 'Two together'") != 1 {
		t.Errorf("said more than at its end: %s", said)
	}
}

func TestAPortfolioWhoseConfigurationIsGoneEnds(t *testing.T) {
	e, of := together(t)
	of.why = refuse.NotFoundf("gone")
	e.night(of)
	if entry := e.entry(); entry.Get("why") != endedGone {
		t.Errorf("%v %v", entry.Get("state"), entry.Get("why"))
	}
}

func TestAPortfolioOfAnotherExperimentIsNotJudged(t *testing.T) {
	e, of := together(t)
	of.of.Experiment = ""
	opened, err := e.checks.Journal.New(experiments.Opening{Title: "Another", Hypothesis: "h", Family: "Another"})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Text("experiment")
	if _, err := e.checks.Journal.Conclude(id, experiments.Kept, "n", followed, nil); err != nil {
		t.Fatal(err)
	}
	for candidate, words := range map[string]string{followed: "is not one of experiment", "p00000000": "No portfolio p00000000"} {
		if _, err := e.checks.Start(t.Context(), id, candidate, nil); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v", candidate, err)
		}
	}
}
