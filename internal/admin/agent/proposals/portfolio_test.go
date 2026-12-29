package proposals

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// shares are portfolios made up, which keep what they are asked to.
type shares struct {
	sessions int
	refused  error
	saved    []string
}

func (s *shares) Try(_ context.Context, asked portfolios.Asked) (*pyjson.Object, error) {
	members := []*pyjson.Object{}
	for _, one := range asked.Members {
		members = append(members, pyjson.Obj("configuration", one.Configuration, "name", "Named", "share", 50.0, "alone", pyjson.Obj("total_percent", 3.0)))
	}
	return pyjson.Obj("sessions", s.sessions, "capital", 1000.0, "members", members, "portfolio", pyjson.Obj("total_percent", 2.0, "worst_drawdown", -1.0)), s.refused
}

func (s *shares) Save(_ context.Context, asked portfolios.Asked, by portfolios.By) (*pyjson.Object, error) {
	if s.refused != nil {
		return nil, s.refused
	}
	s.saved = append(s.saved, fmt.Sprintf("%s %v %v %s %d %s", asked.Name, asked.Members, *asked.Loss, asked.Experiment, asked.Screened, by.Maker))
	return pyjson.Obj("id", "p0123abcd", "name", asked.Name), nil
}

// It is the operator's once they apply it, with the shares they read on the card.
func TestAPortfolioProposedIsKeptAsTheOperators(t *testing.T) {
	kept := &shares{sessions: 20}
	p := &Proposals{Store: &memory{}, Now: time.Now, Portfolios: kept}
	asked := pyjson.Obj("name", "Two", "members", []any{"aaaaaaaaaaaa", "bbbbbbbbbbbb"}, "loss_percent", 3.0, "screened", 12, "experiment_id", "e1",
		"title", "Two sides", "rationale", "They lose on different days.")
	proposal, err := p.ForPortfolio(t.Context(), conversation, 1, asked)
	if err != nil {
		t.Fatal(err)
	}
	card := proposal.In("portfolio")
	if proposal.Get("kind") != Portfolio || card.Get("sessions") != 20 || card.Objects("members")[1].Get("share") != 50.0 || len(kept.saved) != 0 {
		t.Errorf("%v", proposal)
	}
	applied, err := p.Apply(t.Context(), conversation, proposal.Text("id"), "operator")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Two [{aaaaaaaaaaaa 50} {bbbbbbbbbbbb 50}] 3 e1 12 operator"; len(kept.saved) != 1 || kept.saved[0] != want {
		t.Errorf("kept %q", kept.saved)
	}
	if applied.In("result").Get("portfolio_id") != "p0123abcd" || applied.Get("status") != Applied {
		t.Errorf("%v", applied)
	}
}

func TestWhatPortfolioIsNotProposed(t *testing.T) {
	kept := &shares{sessions: 20}
	p := &Proposals{Store: &memory{}, Now: time.Now}
	asked := pyjson.Obj("name", "Two", "members", []any{"aaaaaaaaaaaa", "bbbbbbbbbbbb"}, "title", "T", "rationale", "R")
	refused := func(words string) {
		t.Helper()
		if _, err := p.ForPortfolio(t.Context(), conversation, 1, asked); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%v, not %q", err, words)
		} else if _, is := err.(*Refused); !is { //nolint:errorlint // the kind itself is asked
			t.Errorf("a failure, not a refusal: %v", err)
		}
	}
	refused("switched off")
	p.Portfolios = kept
	kept.sessions = 0
	refused("no session that all of them tested")
	kept.refused = refuse.NotFoundf("No configuration")
	refused("No configuration")
	asked.Set("members", []any{"aaaaaaaaaaaa:half"})
	refused("its share of the account")
	// One that can no longer be kept stays proposed.
	kept.refused, kept.sessions = nil, 20
	asked.Set("members", []any{"aaaaaaaaaaaa", "bbbbbbbbbbbb"})
	proposal, err := p.ForPortfolio(t.Context(), conversation, 1, asked)
	if err != nil {
		t.Fatal(err)
	}
	kept.refused = refuse.NotFoundf("No configuration")
	if _, err := p.Apply(t.Context(), conversation, proposal.Text("id"), "operator"); !refuse.Is(err, refuse.NotPossible) {
		t.Errorf("applied: %v", err)
	}
	if found, _ := p.Store.Proposals(conversation); found.In(proposal.Text("id")).Get("status") != Proposed {
		t.Errorf("%v", found)
	}
}
