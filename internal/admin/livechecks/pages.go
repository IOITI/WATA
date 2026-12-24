package livechecks

import (
	"errors"
	"net/http"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the live check of a rule. Read only, but for the link of a configuration to it, which changes nothing live.
type Pages struct {
	Checks *Checks
	On     bool // admin.backtests_enabled
}

func (p *Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(func(*http.Request) error {
		if !p.On {
			return web.Refuse(http.StatusForbidden, "Backtests are disabled in the configuration: the live check reads them")
		}
		return nil
	})
	open.Get("/api/ta/rules/{rule_id}/live-check", p.summary)
	open.Get("/api/ta/rules/{rule_id}/live-check/days/{day}", p.day)
	open.Get("/api/ta/rules/{rule_id}/live-check/candidates", p.candidates)
	open.Put("/api/ta/rules/{rule_id}/live-check/backtest", p.link)
	open.Delete("/api/ta/rules/{rule_id}/live-check/backtest", p.unlink)
}

// Said gives the scripts' and rules' refusals the answers the admin has for them.
func Said(err error) error {
	switch {
	case errors.Is(err, pine.ErrNotFound):
		return refuse.NotFoundf("%s", err.Error())
	case errors.Is(err, pine.ErrInvalid):
		return refuse.Invalidf("%s", err.Error())
	case errors.Is(err, pine.ErrConflict):
		return refuse.NotPossiblef("%s", err.Error())
	}
	return err
}

func (p *Pages) summary(r *http.Request, in *struct {
	ID    string       `path:"rule_id"`
	First *pytime.Date `query:"from"`
	Last  *pytime.Date `query:"to"`
},
) (any, error) {
	found, err := p.Checks.Summary(r.Context(), in.ID, in.First, in.Last)
	return found, Said(err)
}

func (p *Pages) day(r *http.Request, in *struct {
	ID  string      `path:"rule_id"`
	Day pytime.Date `path:"day"`
},
) (any, error) {
	found, err := p.Checks.Day(r.Context(), in.ID, in.Day)
	return found, Said(err)
}

type ofRule struct {
	ID string `path:"rule_id"`
}

func (p *Pages) candidates(_ *http.Request, in *ofRule) (any, error) {
	found, err := p.Checks.Candidates(in.ID)
	if err != nil {
		return nil, Said(err)
	}
	return pyjson.Obj("items", found), nil
}

func (p *Pages) link(_ *http.Request, in *struct {
	ID   string `path:"rule_id"`
	Body struct {
		Configuration string `json:"configuration"`
	} `body:"json"`
},
) (any, error) {
	found, err := p.Checks.Link(in.ID, in.Body.Configuration)
	return found, Said(err)
}

func (p *Pages) unlink(_ *http.Request, in *ofRule) (any, error) {
	if err := p.Checks.Unlink(in.ID); err != nil {
		return nil, Said(err)
	}
	return pyjson.Obj("ok", true), nil
}
