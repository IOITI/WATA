package forward

import (
	"errors"
	"net/http"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the forward checks as the Experiments page has them. Nothing there trades: no audit entry.
type Pages struct {
	Checks *Checks
	On     bool // admin.backtests_enabled
}

func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/research/forward", p.all)
	doors.SignedIn.Get("/api/research/forward/{check_id}", p.one)
	doors.SignedIn.Post("/api/research/forward", p.start)
	doors.SignedIn.Post("/api/research/forward/{check_id}/stop", p.stop)
}

func (p *Pages) on() error {
	if !p.On {
		return web.Refuse(http.StatusConflict, "Backtests are switched off in the configuration (admin.backtests_enabled)")
	}
	return nil
}

func (p *Pages) all(*http.Request, *struct{}) (any, error) {
	if err := p.on(); err != nil {
		return nil, err
	}
	found, active := p.Checks.All(), 0
	for _, check := range found {
		if check.Get("state") == Active {
			active++
		}
	}
	return pyjson.Obj("checks", found, "active", active, "most", MaxActive, "board", p.Checks.Board()), nil
}

func unknown(err error) error {
	if errors.Is(err, ErrUnknown) {
		return refuse.NotFoundf("No such forward check")
	}
	return err
}

func (p *Pages) one(_ *http.Request, in *struct {
	ID string `path:"check_id"`
}) (any, error) {
	if err := p.on(); err != nil {
		return nil, err
	}
	found, err := p.Checks.Check(in.ID)
	return found, unknown(err)
}

func (p *Pages) start(r *http.Request, in *struct {
	Body struct {
		Experiment string `json:"experiment" min_length:"1" max_length:"40"`
		Candidate  string `json:"candidate" min_length:"1" max_length:"40"`
	} `body:"json"`
},
) (any, error) {
	if err := p.on(); err != nil {
		return nil, err
	}
	return p.Checks.Start(r.Context(), in.Body.Experiment, in.Body.Candidate, "operator")
}

func (p *Pages) stop(_ *http.Request, in *struct {
	ID string `path:"check_id"`
}) (any, error) {
	if err := p.on(); err != nil {
		return nil, err
	}
	found, err := p.Checks.Stop(in.ID)
	return found, unknown(err)
}
