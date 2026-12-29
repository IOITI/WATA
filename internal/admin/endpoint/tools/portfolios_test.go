package tools

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

const portfolioID = "p0123abcd"

// several are portfolios made up: one is kept, in the experiment it says.
type several struct {
	experiment string
	asked      []string
	sessions   int
}

func (s *several) say(what string, of any) {
	s.asked = append(s.asked, fmt.Sprintf("%s %+v", what, of))
}

func (s *several) whole() *pyjson.Object {
	days := []*pyjson.Object{}
	for i := range s.sessions {
		days = append(days, pyjson.Obj("day", fmt.Sprintf("day %d", i), "shape", "up", "size", "wide", "made", 0.5, "members", []any{1.0, nil}))
	}
	return pyjson.Obj("sessions", s.sessions, "portfolio", pyjson.Obj("total_percent", 4.0, "worst_drawdown", -2.0),
		"members", []*pyjson.Object{pyjson.Obj("configuration", "aaaaaaaaaaaa", "trades", 20), pyjson.Obj("configuration", "bbbbbbbbbbbb", "trades", 15)},
		"by_day", days, "without_motivating", pyjson.Obj("left_out", 1), "kept", pyjson.Obj("id", portfolioID, "experiment", pyjson.Obj("id", s.experiment)))
}

func (s *several) All(context.Context) (*pyjson.Object, error) {
	return pyjson.Obj("revision", "r", "portfolios", []*pyjson.Object{pyjson.Obj("id", portfolioID)}, "most", 100), nil
}

func (s *several) One(_ context.Context, id string) (*pyjson.Object, error) {
	if id != portfolioID {
		return nil, refuse.NotFoundf("No portfolio %s", id)
	}
	return s.whole().Set("revision", "r"), nil
}

func (s *several) Try(_ context.Context, asked portfolios.Asked) (*pyjson.Object, error) {
	s.say("try", fmt.Sprint(asked.Members, *asked.Loss, asked.Target == nil, asked.Capital == nil))
	return s.whole(), nil
}

func (s *several) Partners(_ context.Context, wanted portfolios.Wanted) (*pyjson.Object, error) {
	s.say("partners", wanted)
	rows := []*pyjson.Object{}
	for i := range 30 {
		rows = append(rows, pyjson.Obj("configuration", fmt.Sprint(i)))
	}
	return pyjson.Obj("screened", 30, "rows", rows), nil
}

func (s *several) Save(_ context.Context, asked portfolios.Asked, by portfolios.By) (*pyjson.Object, error) {
	s.say("save", fmt.Sprintf("%s %v %s %d %v", asked.Name, asked.Members, asked.Experiment, asked.Screened, by))
	return pyjson.Obj("id", portfolioID, "name", asked.Name), nil
}

func (s *several) Remove(id string, _ *string, by portfolios.By) error {
	s.say("remove", fmt.Sprintf("%s %v", id, by))
	return nil
}

func (s *several) Judged(ctx context.Context, id string) (*verdict.Judgement, *pyjson.Object, error) {
	whole, err := s.One(ctx, id)
	return &verdict.Judgement{Checks: []verdict.Check{{ID: "sample", State: "fail"}, {ID: "worth", State: "open"}}, Verdict: verdict.Verdict{Tone: "fail"}}, whole, err
}

func TestAPortfolioIsReadWithItsNewestSessions(t *testing.T) {
	b, _, _ := writing(t)
	b.refuses("Backtests are switched off", "portfolio", &pyjson.Object{})
	of := &several{sessions: 75}
	b.research.Portfolios = of
	if listed := b.answer("portfolio", &pyjson.Object{}); listed.Objects("portfolios")[0].Get("id") != portfolioID || listed.Has("revision") {
		t.Errorf("%v", listed)
	}
	whole := b.answer("portfolio", pyjson.Obj("part", "one", "portfolio_id", portfolioID))
	days := whole.List("by_day")
	if last, _ := days[len(days)-1].([]any); len(days) != 60 || last[0] != "day 74" || last[4] != nil || whole.Get("earlier_sessions_left_out") != int64(15) ||
		len(whole.List("day_columns")) != 5 || whole.Has("revision") {
		t.Errorf("%v", whole)
	}
	b.answer("portfolio", pyjson.Obj("part", "try", "members", []any{"aaaaaaaaaaaa:60", "bbbbbbbbbbbb:40"}, "loss_percent", 3.0))
	found := b.answer("portfolio", pyjson.Obj("part", "partners", "about", "rule:r1", "cause", "whipsaw", "made_up", true))
	if len(found.List("rows")) != 25 || found.Get("rows_left_out") != int64(5) {
		t.Errorf("%d partners", len(found.List("rows")))
	}
	if want := "try [{aaaaaaaaaaaa 60} {bbbbbbbbbbbb 40}] 3 true true; partners {Base: Cause:whipsaw About:rule:r1 MadeUp:true}"; strings.Join(of.asked, "; ") != want {
		t.Errorf("asked %q", of.asked)
	}
	b.refuses("part is one of list, one, try, partners", "portfolio", pyjson.Obj("part", "all"))
	b.refuses("part one needs portfolio_id", "portfolio", pyjson.Obj("part", "one"))
	b.refuses("its share of the account", "portfolio", pyjson.Obj("part", "try", "members", []any{"aaaaaaaaaaaa:much"}))
}

// Claude's portfolio is a try of an open experiment, as many as it was chosen among.
func TestClaudeKeepsAPortfolioInAnExperiment(t *testing.T) {
	b, _, id := writing(t)
	of := &several{}
	b.research.Portfolios = of
	members := []any{"aaaaaaaaaaaa", "bbbbbbbbbbbb"}
	b.refuses("belongs to an open experiment", "portfolio_save", pyjson.Obj("name", "Two", "members", members))
	said := b.answer("portfolio_save", pyjson.Obj("name", "Two", "members", members, "experiment_id", id, "screened", 7))
	if said.Get("trials") != int64(7) || said.In("saved").Get("id") != portfolioID {
		t.Errorf("%v", said)
	}
	b.answer("portfolio_save", pyjson.Obj("remove", portfolioID))
	if !strings.HasPrefix(of.asked[0], "save Two [{aaaaaaaaaaaa 0} {bbbbbbbbbbbb 0}] "+id+" 7 {claude ") || !strings.HasPrefix(of.asked[1], "remove "+portfolioID+" {claude ") {
		t.Errorf("asked %q", of.asked)
	}
}

// A conclusion may keep a portfolio of its experiment, with its own checks and the criteria that it has figures for.
func TestAPortfolioIsACandidate(t *testing.T) {
	b, _, _ := writing(t)
	opened := b.answer("exp_new", pyjson.Obj("title", "Together", "hypothesis", "h", "family", "together", "criteria", []any{
		pyjson.Obj("figure", "worst_drawdown", "bound", "at_least", "value", -3.0), pyjson.Obj("figure", "beaten", "bound", "at_least", "value", 95.0),
		pyjson.Obj("figure", "trades", "bound", "at_least", "value", 40.0)}))
	id := opened.Text("id")
	ahead, of := &forwards{}, &several{experiment: "another"}
	b.research.Forward, b.research.Portfolios = ahead, of
	asked := pyjson.Obj("experiment_id", id, "verdict", experiments.Kept, "notes", "n", "candidate", portfolioID)
	b.refuses("is not one of experiment", "exp_conclude", asked)
	b.refuses("No portfolio p00000000", "exp_conclude", asked.Clone().Set("candidate", "p00000000"))
	of.experiment = id
	said := b.answer("exp_conclude", asked)
	checks := said.In("checks")
	met := checks.Objects("criteria")
	if checks.Get("bar") != "fail" || met[0].Get("met") != true || met[1].Get("met") != nil || met[2].Get("met") != false ||
		len(ahead.started) != 1 || ahead.started[0] != id+" "+portfolioID {
		t.Errorf("%v, started %v", said, ahead.started)
	}
}
