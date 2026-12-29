package tools

// Portfolios, for Claude and the AI agent: several backtest configurations on one account, read from the runs they left, and
// what would complement one of them. Nothing here makes a run. What portfolio_save keeps is marked as Claude's, and it
// removes no other.

import (
	"context"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Portfolios are those of the admin, as the tools use them.
type Portfolios interface {
	All(ctx context.Context) (*pyjson.Object, error)
	One(ctx context.Context, id string) (*pyjson.Object, error)
	Try(ctx context.Context, asked portfolios.Asked) (*pyjson.Object, error)
	Partners(ctx context.Context, wanted portfolios.Wanted) (*pyjson.Object, error)
	Save(ctx context.Context, asked portfolios.Asked, by portfolios.By) (*pyjson.Object, error)
	Remove(id string, revision *string, by portfolios.By) error
	Judged(ctx context.Context, id string) (*verdict.Judgement, *pyjson.Object, error)
}

var portfolioParts = []string{"list", "one", "try", "partners"}

const (
	// The sessions of a portfolio that are listed one by one, the newest.
	listedSessions = 60
	// The partners of a base that are listed, the best ranked.
	listedPartners = 25
)

func (r *Research) portfolioTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "portfolio", Run: r.portfolio},
		{Name: "portfolio_save", Run: r.portfolioSave},
	}
}

func (r *Research) allPortfolios() (Portfolios, error) {
	if r.Portfolios == nil {
		return nil, errNoBacktests
	}
	return r.Portfolios, nil
}

// portfolioAsked reads a combination as the arguments give it.
func portfolioAsked(a *pyjson.Object) (portfolios.Asked, error) {
	words := []string{}
	for _, one := range listOf(a.Get("members")) {
		words = append(words, pytext.Str(one))
	}
	members, err := portfolios.Shares(words)
	if err != nil {
		return portfolios.Asked{}, err
	}
	// 0 is what an argument left out says: none.
	given := func(name string) *float64 {
		if value, is := pyjson.Number(a.Get(name)); is && value != 0 {
			return &value
		}
		return nil
	}
	return portfolios.Asked{Members: members, Capital: given("capital"), Loss: given("loss_percent"), Target: given("target_percent"),
		Experiment: a.Text("experiment_id")}, nil
}

func (r *Research) portfolio(ctx context.Context, a *pyjson.Object) (any, error) {
	of, err := r.allPortfolios()
	if err != nil {
		return nil, err
	}
	part := a.Text("part")
	switch part {
	case "list":
		all, err := of.All(ctx)
		if err != nil {
			return nil, err
		}
		return compacted(pyjson.Obj("portfolios", all.Get("portfolios"),
			"note", "Each on the sessions all of its members tested; alone is its best member's. part one reads one whole.")), nil
	case "one":
		id := a.Text("portfolio_id")
		if id == "" {
			return nil, refuse.NotPossiblef("part one needs portfolio_id, as part list gives it")
		}
		whole, err := of.One(ctx, id)
		if err != nil {
			return nil, err
		}
		return compacted(portfolioSaid(whole)), nil
	case "try":
		asked, err := portfolioAsked(a)
		if err != nil {
			return nil, err
		}
		whole, err := of.Try(ctx, asked)
		if err != nil {
			return nil, err
		}
		return compacted(portfolioSaid(whole)), nil
	case "partners":
		found, err := of.Partners(ctx, portfolios.Wanted{Base: a.Text("base"), About: a.Text("about"), Cause: a.Text("cause"), MadeUp: a.Get("made_up") == true})
		if err != nil {
			return nil, err
		}
		return compacted(partnersSaid(found)), nil
	}
	return nil, refuse.NotPossiblef("part is one of %s", strings.Join(portfolioParts, ", "))
}

// portfolioSaid is what Claude reads of a portfolio: the page's figures, its sessions in short.
func portfolioSaid(whole *pyjson.Object) *pyjson.Object {
	said := whole.Clone()
	said.Delete("revision")
	columns := []any{"day", "shape", "made"}
	for _, member := range whole.Objects("members") {
		columns = append(columns, member.Get("configuration"))
	}
	all := whole.Objects("by_day")
	days := []any{}
	for _, day := range all[max(0, len(all)-listedSessions):] {
		days = append(days, append([]any{day.Get("day"), day.Get("shape"), day.Get("made")}, day.List("members")...))
	}
	said.Set("day_columns", columns).Set("by_day", days)
	if left := len(all) - len(days); left > 0 {
		said.Set("earlier_sessions_left_out", left)
	}
	return said.Set("note", "In percent of the account, each member's day times its share, the shares put back each morning. "+
		"A member's day of null did not trade. The sizes are those of each run: a small account buys fewer whole turbos for a share. "+
		"A portfolio is a hypothesis: it was read on the days it was put together on.")
}

// partnersSaid is what Claude reads of a search: the best ranked, and what it left out.
func partnersSaid(found *pyjson.Object) *pyjson.Object {
	rows := found.Objects("rows")
	said := found.Clone().Set("rows", rows[:min(len(rows), listedPartners)])
	if left := len(rows) - listedPartners; left > 0 {
		said.Set("rows_left_out", left)
	}
	return said.Set("note", "Ranked by earlier.mean: their mean result on the sessions asked for, among the earlier 60 % of those they share "+
		"with the base. later is the same on the others, which chose nothing: read it before believing the rank, with screened, the number "+
		"it was chosen among. near are copies and neighbours by one input, put under the most tested.")
}

func (r *Research) portfolioSave(ctx context.Context, a *pyjson.Object) (any, error) {
	of, err := r.allPortfolios()
	if err != nil {
		return nil, err
	}
	by := portfolios.By{Maker: portfolios.Claude, Via: madeVia(ctx)}
	if id := a.Text("remove"); id != "" {
		if err := of.Remove(id, nil, by); err != nil {
			return nil, err
		}
		return pyjson.Obj("removed", id), nil
	}
	asked, err := portfolioAsked(a)
	if err != nil {
		return nil, err
	}
	if asked.Experiment == "" {
		return nil, refuse.NotPossiblef("A portfolio of Claude's belongs to an open experiment, experiment_id: choosing it counts as a try of its family")
	}
	asked.Name, asked.Screened = a.Text("name"), whole(a, "screened")
	made, err := of.Save(ctx, asked, by)
	if err != nil {
		return nil, err
	}
	return compacted(pyjson.Obj("saved", made, "trials", max(1, asked.Screened),
		"next", "portfolio part one reads it. exp_conclude kept with this id as the candidate has it judged on the days after it, against its best member alone.")), nil
}

// portfolioChecks are what a conclusion keeps of a portfolio: how far it can be believed, and the experiment's criteria.
func (r *Research) portfolioChecks(ctx context.Context, found *experiments.Experiment, id string) (*pyjson.Object, error) {
	of, err := r.allPortfolios()
	if err != nil {
		return nil, err
	}
	judged, whole, err := of.Judged(ctx, id)
	if err != nil {
		return nil, err
	}
	if whole.In("kept").In("experiment").Get("id") != any(found.ID) &&
		!slices.ContainsFunc(found.Runs, func(run experiments.Run) bool { return run.Run == id }) {
		return nil, refuse.NotPossiblef("Portfolio %s is not one of experiment %s's tries", id, found.ID)
	}
	trades := int64(0)
	for _, member := range whole.Objects("members") {
		count, _ := pyjson.Whole(member.Get("trades"))
		trades += count
	}
	// The figures a portfolio has among those that a criterion may bound; the others are not known of it.
	run := pyjson.Obj("headline", pyjson.Obj("total_percent", whole.In("portfolio").Get("total_percent"),
		"worst_drawdown", whole.In("portfolio").Get("worst_drawdown"), "days", whole.Get("sessions"), "trades", trades))
	criteria := found.Criteria
	if criteria == nil {
		criteria = []any{}
	}
	return checksSaid(judged).Set("criteria", verdict.CriteriaMet(criteria, run)).Set("family", nil).Set("motivated", whole.Get("without_motivating")), nil
}
