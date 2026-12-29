package proposals

import (
	"context"

	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Portfolios are what a proposal of one is read with, and kept as the operator's by.
type Portfolios interface {
	Try(ctx context.Context, asked portfolios.Asked) (*pyjson.Object, error)
	Save(ctx context.Context, asked portfolios.Asked, by portfolios.By) (*pyjson.Object, error)
}

// ForPortfolio proposes a portfolio of the operator's: configurations and shares, with what they made together when it was
// proposed.
func (p *Proposals) ForPortfolio(ctx context.Context, conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
	if p.Portfolios == nil {
		return nil, refusedf("Backtests are switched off on this admin: there is no portfolio to propose")
	}
	name, err := text(arguments.Get("name"), "A name", maxName)
	if err != nil {
		return nil, err
	}
	words := []string{}
	for _, one := range arguments.List("members") {
		words = append(words, pytext.Str(one))
	}
	members, err := portfolios.Shares(words)
	if err != nil {
		return nil, refusal(err)
	}
	asked := portfolios.Asked{Name: name, Members: members, Capital: given(arguments, "capital"), Loss: given(arguments, "loss_percent"),
		Target: given(arguments, "target_percent"), Experiment: arguments.Text("experiment_id")}
	asked.Screened, _ = pyjson.Whole(arguments.Get("screened"))
	whole, err := p.Portfolios.Try(ctx, asked)
	if err != nil {
		return nil, refusal(err)
	}
	if sessions, _ := pyjson.Whole(whole.Get("sessions")); sessions == 0 {
		return nil, refusedf("There is no session that all of them tested: nothing can be said of them together")
	}
	proposal, err := p.begun(Portfolio, request, arguments)
	if err != nil {
		return nil, err
	}
	shares := []any{}
	for _, member := range whole.Objects("members") {
		shares = append(shares, pyjson.Obj("configuration", member.Get("configuration"), "name", member.Get("name"), "share", member.Get("share"),
			"total_percent", member.In("alone").Get("total_percent"), "worst_drawdown", member.In("alone").Get("worst_drawdown")))
	}
	proposal.Set("portfolio", pyjson.Obj("name", name, "members", shares, "capital", whole.Get("capital"), "loss_percent", pyjson.OrNull(asked.Loss),
		"target_percent", pyjson.OrNull(asked.Target), "experiment", pyjson.TextOrNull(asked.Experiment), "screened", asked.Screened,
		"sessions", whole.Get("sessions"), "first", whole.Get("first"), "last", whole.Get("last"),
		"total_percent", whole.In("portfolio").Get("total_percent"), "worst_drawdown", whole.In("portfolio").Get("worst_drawdown")))
	return p.recorded(conversation, proposal)
}

func given(arguments *pyjson.Object, name string) *float64 {
	if value, is := pyjson.Number(arguments.Get(name)); is && value != 0 {
		return &value
	}
	return nil
}

// refusal says to the agent what a portfolio was refused for; a failure goes on as one.
func refusal(err error) error {
	if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotFound) || refuse.Is(err, refuse.NotPossible) {
		return refusedf(err.Error())
	}
	return err
}

// applyPortfolio keeps the portfolio as the operator's, as its page keeps one.
func (p *Proposals) applyPortfolio(ctx context.Context, one *pyjson.Object) (*pyjson.Object, error) {
	if p.Portfolios == nil {
		return nil, refuse.NotPossiblef("Backtests are switched off on this admin")
	}
	of := object(one, "portfolio")
	asked := portfolios.Asked{Name: of.Text("name"), Capital: given(of, "capital"), Loss: given(of, "loss_percent"), Target: given(of, "target_percent"),
		Experiment: of.Text("experiment")}
	asked.Screened, _ = pyjson.Whole(of.Get("screened"))
	for _, member := range of.Objects("members") {
		share, _ := pyjson.Real(member.Get("share"))
		asked.Members = append(asked.Members, portfolios.Share{Configuration: member.Text("configuration"), Percent: share})
	}
	made, err := p.Portfolios.Save(ctx, asked, portfolios.By{Maker: portfolios.Operator, Via: "agent"})
	if refuse.Is(err, refuse.NotFound) || refuse.Is(err, refuse.Invalid) {
		return nil, refuse.NotPossiblef("%s", err.Error())
	}
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("portfolio_id", made.Get("id"), "name", made.Get("name")), nil
}
