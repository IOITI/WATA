package portfolios

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// Pages are those of the portfolios. They act on nothing that trades, as the backtests'.
type Pages struct {
	Portfolios *Service
	On         bool // admin.backtests_enabled
}

// Routes are its addresses.
func (p Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(backtests.Switched(p.On))
	open.Get("/api/portfolios", p.all)
	open.Post("/api/portfolios", p.save, http.StatusCreated)
	open.Get("/api/portfolios/try", p.try)
	open.Get("/api/portfolios/partners", p.partners)
	open.Get("/api/portfolios/{portfolio_id}", p.one)
	open.Patch("/api/portfolios/{portfolio_id}", p.change)
	open.Delete("/api/portfolios/{portfolio_id}", p.remove)
}

func (p Pages) all(r *http.Request, _ *struct{}) (any, error) { return p.Portfolios.All(r.Context()) }

type named struct {
	ID string `path:"portfolio_id"`
}

func (p Pages) one(r *http.Request, in *named) (any, error) {
	return p.Portfolios.One(r.Context(), in.ID)
}

// Shares reads members as an address holds them: "<configuration>:<share>", or the configuration alone for even shares.
func Shares(words []string) ([]Share, error) {
	found := []Share{}
	for _, word := range words {
		configuration, share, said := strings.Cut(strings.TrimSpace(word), ":")
		one := Share{Configuration: configuration}
		if said {
			percent, err := strconv.ParseFloat(share, 64)
			if err != nil || !(percent > 0) {
				return nil, refuse.Invalidf("A member is a configuration and its share of the account, as 0123456789ab:50")
			}
			one.Percent = percent
		}
		found = append(found, one)
	}
	return found, nil
}

func (p Pages) try(r *http.Request, in *struct {
	Members    string   `query:"members" max_length:"200"`
	Capital    *float64 `query:"capital"`
	Loss       *float64 `query:"loss_percent"`
	Target     *float64 `query:"target_percent"`
	Experiment *string  `query:"experiment" max_length:"40"`
},
) (any, error) {
	members, err := Shares(strings.Split(in.Members, ","))
	if err != nil {
		return nil, err
	}
	asked := Asked{Members: members, Capital: in.Capital, Loss: in.Loss, Target: in.Target}
	if in.Experiment != nil {
		asked.Experiment = *in.Experiment
	}
	return p.Portfolios.Try(r.Context(), asked)
}

func (p Pages) partners(r *http.Request, in *struct {
	Base   *string `query:"base" max_length:"40"`
	About  *string `query:"about" max_length:"60"`
	Cause  *string `query:"cause" max_length:"24"`
	MadeUp *bool   `query:"made_up"`
},
) (any, error) {
	wanted := Wanted{MadeUp: in.MadeUp != nil && *in.MadeUp}
	for _, one := range []struct {
		into  *string
		given *string
	}{{&wanted.Base, in.Base}, {&wanted.About, in.About}, {&wanted.Cause, in.Cause}} {
		if one.given != nil {
			*one.into = *one.given
		}
	}
	return p.Portfolios.Partners(r.Context(), wanted)
}

type member struct {
	Configuration string  `json:"configuration" max_length:"12"`
	Share         float64 `json:"share"`
}

func (p Pages) save(r *http.Request, in *struct {
	Body struct {
		Name       string   `json:"name" max_length:"200"`
		Members    []member `json:"members" max_length:"4"`
		Capital    *float64 `json:"capital"`
		Loss       *float64 `json:"loss_percent"`
		Target     *float64 `json:"target_percent"`
		Experiment *string  `json:"experiment" max_length:"40"`
		Screened   int64    `json:"screened" default:"0" ge:"0" le:"10000"`
	} `body:"json"`
},
) (any, error) {
	body := in.Body
	asked := Asked{Name: body.Name, Capital: body.Capital, Loss: body.Loss, Target: body.Target, Screened: body.Screened}
	if body.Experiment != nil {
		asked.Experiment = *body.Experiment
	}
	for _, one := range body.Members {
		asked.Members = append(asked.Members, Share{one.Configuration, one.Share})
	}
	return p.Portfolios.Save(r.Context(), asked, By{Maker: Operator})
}

func (p Pages) change(r *http.Request, in *struct {
	named

	Body struct {
		Revision string   `json:"revision" max_length:"64"`
		Name     *string  `json:"name" max_length:"200"`
		Capital  *float64 `json:"capital"`
		Limits   *struct {
			Loss   *float64 `json:"loss_percent"`
			Target *float64 `json:"target_percent"`
		} `json:"limits"`
	} `body:"json"`
},
) (any, error) {
	changes := Changes{Name: in.Body.Name, Capital: in.Body.Capital}
	if in.Body.Limits != nil {
		changes.Limits, changes.Loss, changes.Target = true, in.Body.Limits.Loss, in.Body.Limits.Target
	}
	if err := p.Portfolios.Change(in.ID, in.Body.Revision, changes); err != nil {
		return nil, err
	}
	return p.Portfolios.One(r.Context(), in.ID)
}

func (p Pages) remove(_ *http.Request, in *struct {
	named

	Revision string `query:"revision" max_length:"64"`
},
) (any, error) {
	if err := p.Portfolios.Remove(in.ID, &in.Revision, By{Maker: Operator}); err != nil {
		return nil, err
	}
	return pyjson.Obj("removed", in.ID), nil
}
