package edgeguard

import (
	"net/http"
	"regexp"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are Edge Watch's verdicts, read only.
type Pages struct {
	Watch *Watch
	On    bool // admin.backtests_enabled
}

var ruleID = regexp.MustCompile(`^[0-9a-f]{12}\n?$`)

func (p *Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(func(*http.Request) error {
		if !p.On {
			return web.Refuse(http.StatusForbidden, "Backtests are disabled in the configuration: Edge Watch reads them")
		}
		return nil
	})
	open.Get("/api/edge-watch", p.all)
	open.Get("/api/edge-watch/{owner}", p.one)
}

func (p *Pages) all(r *http.Request, _ *struct{}) (any, error) {
	judged, err := p.Watch.Judgements(r.Context(), Fresh)
	if err != nil {
		return nil, err
	}
	return judged.Listed(), nil
}

func (p *Pages) one(r *http.Request, in *struct {
	Owner string `path:"owner"`
}) (any, error) {
	live := in.Owner == backtests.LivePaper
	if !live && !ruleID.MatchString(in.Owner) {
		return nil, refuse.NotFoundf("No owner %s: 'live' or a signal rule's id", pytext.Repr(in.Owner))
	}
	judged, err := p.Watch.Judgements(r.Context(), Fresh)
	if err != nil {
		return nil, err
	}
	entry := judged.Rule(in.Owner)
	if live {
		entry = judged.Live
	}
	switch {
	case entry != nil:
		return entry.Object().Set("guard", judged.Guard()).Set("judged_at", pytime.ISO(judged.At.UTC())), nil
	case live:
		return nil, refuse.NotFoundf("No live reference: choose one (a replay of the signals WATA received) on its run's page")
	}
	return nil, refuse.NotFoundf("This rule has no reference run: set one from a run made of the rule")
}
