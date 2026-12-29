package portfolios

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/portfolio"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// Wanted is what a partner is looked for.
type Wanted struct {
	// Base is the configuration to complement; "" for the one that the strategy About is tested from.
	Base string
	// Cause and About, a strategy (rule:<id>, configuration:<id>, script:<id>), have the candidates ranked on the sessions
	// noted with that cause for it, and no others. About is the base when it is not said.
	Cause, About string
	// MadeUp takes the configurations read on made-up turbos too.
	MadeUp bool
}

const configurationPrefix = "configuration:"

// Partners ranks every other configuration by how it complements a base.
func (s *Service) Partners(ctx context.Context, wanted Wanted) (*pyjson.Object, error) {
	var sessions []string
	var cause *pyjson.Object
	if wanted.Cause != "" {
		about := wanted.About
		if about == "" && wanted.Base != "" {
			about = configurationPrefix + wanted.Base
		}
		found, err := s.Cause(ctx, about, wanted.Cause)
		if err != nil {
			return nil, err
		}
		sessions, cause = []string{}, found
		for _, session := range found.Objects("sessions") {
			if session.Get("noted") == true {
				sessions = append(sessions, session.Text("day"))
			}
		}
		if wanted.Base == "" {
			wanted.Base = s.Runs.ConfigurationOf(found.Text("base"))
		}
	} else if of, is := strings.CutPrefix(wanted.About, configurationPrefix); wanted.Base == "" && is {
		wanted.Base = of
	}
	if wanted.Base == "" {
		return nil, refuse.Invalidf("Say which configuration to complement: base")
	}
	strategies, err := s.Strategies(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(strategies, func(one *pyjson.Object) bool { return one.Text("id") == wanted.Base })
	if at < 0 {
		return nil, refuse.NotFoundf("No configuration %s with a finished run of one combination", wanted.Base)
	}
	search := &portfolio.Search{Sessions: sessions, Locked: s.locked()}
	if search.Base, err = s.candidate(strategies[at]); err != nil {
		return nil, err
	}
	madeUp := 0
	for _, strategy := range strategies {
		switch {
		case strategy.Text("id") == wanted.Base:
		case strategy.Get("indice") != strategies[at].Get("indice"):
			// Another index: its turbos are not those of this account's rule.
		case strategy.Get("modelled") == true && strategies[at].Get("modelled") != true && !wanted.MadeUp:
			madeUp++
		default:
			one, err := s.candidate(strategy)
			if err != nil {
				return nil, err
			}
			search.Candidates = append(search.Candidates, one)
		}
	}
	days := []string{}
	for day := range search.Base.Days {
		days = append(days, day)
	}
	slices.Sort(days)
	if search.Kinds, err = s.kinds(ctx, days); err != nil {
		return nil, err
	}
	answer := search.Object().Set("made_up_left_out", madeUp)
	if cause != nil {
		answer.Set("cause", pyjson.Obj("cause", wanted.Cause, "strategy", cause.Get("strategy"), "sessions", sessions))
	}
	return answer, nil
}

// candidate is a configuration with what it is told apart by.
func (s *Service) candidate(strategy *pyjson.Object) (*portfolio.Candidate, error) {
	member, err := s.member(strategy, 100)
	if err != nil {
		return nil, err
	}
	run := strategy.Text("run")
	found := &portfolio.Candidate{Member: member, About: pyjson.Obj("run", run, "from", strategy.Get("from"), "to", strategy.Get("to"),
		"stale", strategy.Get("stale"), "modelled", strategy.Get("modelled"), "nightly", strategy.Get("nightly"), "total_percent", strategy.Get("total_percent"))}
	request, err := s.Runs.RequestOf(run)
	if err != nil {
		if errors.Is(err, backtests.ErrUnknown) {
			return found, nil
		}
		return nil, err
	}
	found.Strategy, found.Inputs = portfolio.StrategyOf(request)
	if bars := request.In("chart").In("bars"); bars != nil {
		found.About.Set("bars", bars)
	}
	return found, nil
}

// Followed is a portfolio as a forward check follows it.
type Followed struct {
	ID, Name, Experiment string
	Best                 string // the member that did best alone, "" when nothing can be said
	Members              []FollowedMember
}

// FollowedMember is one of its members, with the last day any run of it tested.
type FollowedMember struct {
	Configuration, Name, LastDay string
	Share                        float64
}

// RunOf is the run that a configuration is made again from: its newest finished one.
func (s *Service) RunOf(ctx context.Context, configuration string) (string, error) {
	strategies, err := s.Strategies(ctx)
	if err != nil {
		return "", err
	}
	for _, one := range strategies {
		if one.Text("id") == configuration {
			return one.Text("run"), nil
		}
	}
	return "", refuse.NotFoundf("No configuration %s with a finished run of one combination", configuration)
}

// Followed gives a portfolio to be judged on the days after it.
func (s *Service) Followed(ctx context.Context, id string) (*Followed, error) {
	entry, err := s.entry(id)
	if err != nil {
		return nil, err
	}
	of, err := s.gather(ctx, askedOf(entry))
	if err != nil {
		return nil, err
	}
	found := &Followed{ID: id, Name: entry.Text("name"), Experiment: entry.Text("experiment")}
	days, _ := of.Shared()
	if len(days) == 0 {
		return nil, refuse.NotPossiblef("There is no session that all of them tested: nothing can be said of them together")
	}
	found.Best = of.Members[of.Best(days)].ID
	for _, member := range of.Members {
		last := ""
		for day := range member.Days {
			last = max(last, day)
		}
		found.Members = append(found.Members, FollowedMember{member.ID, member.Name, last, member.Share})
	}
	return found, nil
}
