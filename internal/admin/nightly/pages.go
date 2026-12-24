package nightly

import (
	"context"
	"net/http"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are those of the configurations. They come before a run's own, whose addresses they would be taken for.
type Pages struct {
	*Backtests

	On bool // admin.backtests_enabled
	// Bot says whether a Telegram bot is set, and whether that is known.
	Bot func(ctx context.Context) (set, known bool)
}

func (p *Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(backtests.Switched(p.On))
	open.Get("/api/backtests/configurations", p.all)
	open.Get("/api/backtests/configurations/{config_id}", p.one)
	open.Patch("/api/backtests/configurations/{config_id}", p.change)
	open.Post("/api/backtests/configurations/{config_id}/extend", p.extend, http.StatusAccepted)
}

type aConfiguration struct {
	ID string `path:"config_id" pattern:"^[0-9a-f]{12}$"`
}

func (p *Pages) all(r *http.Request, _ *struct{}) (any, error) {
	found, err := p.Configurations(false)
	if err != nil {
		return nil, err
	}
	return found.Set("telegram", p.bot(r.Context())), nil
}

func (p *Pages) one(r *http.Request, in *aConfiguration) (any, error) {
	found, err := p.Page(in.ID)
	if err != nil {
		return nil, err
	}
	return found.Set("telegram", p.bot(r.Context())), nil
}

// bot says whether a Telegram bot is set, null when it cannot be told: a nightly run may say its end there.
func (p *Pages) bot(ctx context.Context) any {
	if set, known := p.Bot(ctx); known {
		return set
	}
	return nil
}

func (p *Pages) change(_ *http.Request, in *struct {
	aConfiguration

	Body struct {
		Name    *string `json:"name" max_length:"200"`
		Nightly *struct {
			On       *bool        `json:"on"`
			From     *pytime.Date `json:"from"`
			Telegram *bool        `json:"telegram"`
		} `json:"nightly"`

		web.Given
	} `body:"json"`
},
) (any, error) {
	change := Change{Name: in.Body.Name, AsRuns: in.Body.Given["name"] && in.Body.Name == nil}
	if set := in.Body.Nightly; set != nil {
		change.Nightly = &Switch{On: set.On, From: set.From, Telegram: set.Telegram}
	}
	found, err := p.Update(in.ID, change)
	if err != nil {
		return nil, err
	}
	p.Wake() // it may have been switched on
	return found, nil
}

func (p *Pages) extend(r *http.Request, in *aConfiguration) (any, error) {
	return p.BringUpToDate(r.Context(), in.ID)
}
