package routines

import (
	"net/http"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the Routines page's routes.
type Pages struct {
	Routines *Routines // nil while they are not available
	Settings agent.Settings
	LuxAlgo  bool // the agent has LuxAlgo's tools
	Desk     *operator.Desk
}

// Routes puts them behind the operator's doors.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/agent/routines", p.list)
	in.Get("/api/agent/routines/templates", p.templates)
	in.Post("/api/agent/routines", p.create, http.StatusCreated)
	in.Put("/api/agent/routines/{routine_id}", p.change)
	in.Delete("/api/agent/routines/{routine_id}", p.remove)
	in.Post("/api/agent/routines/{routine_id}/run", p.run, http.StatusCreated)
}

func (p *Pages) routines() (*Routines, error) {
	if !p.Settings.On {
		return nil, web.Refuse(http.StatusForbidden, "The AI agent is off: switch it on in Configuration \u203a AI agent")
	}
	if p.Routines == nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The routines are not available")
	}
	return p.Routines, nil
}

func (p *Pages) list(_ *http.Request, _ *struct{}) (any, error) {
	routines, err := p.routines()
	if err != nil {
		return nil, err
	}
	loaded, err := routines.Store.Load()
	if err != nil {
		return nil, err
	}
	config, err := jsonfile.Object(routines.Config)
	if err != nil {
		return nil, err
	}
	now := routines.Now()
	said := []any{}
	for _, routine := range loaded.Objects("routines") {
		next, err := NextTurn(routine.In("schedule"), config, now)
		if err != nil {
			return nil, err
		}
		with := routine.Clone()
		if next == "" {
			with.Set("next", nil)
		} else {
			with.Set("next", next)
		}
		said = append(said, with)
	}
	return pyjson.Obj("revision", loaded.Get("revision"), "routines", said, "max", p.Settings.Routines), nil
}

func (p *Pages) templates(_ *http.Request, _ *struct{}) (any, error) {
	if _, err := p.routines(); err != nil {
		return nil, err
	}
	return pyjson.Obj("templates", Templates(p.Settings, p.LuxAlgo)), nil
}

type fields struct {
	Revision string         `json:"revision" max_length:"64"`
	Name     string         `json:"name" max_length:"200"`
	Goal     string         `json:"goal" max_length:"8000"`
	Schedule *pyjson.Object `json:"schedule"`
	Budget   struct {
		USD       float64 `json:"usd"`
		Backtests int64   `json:"backtests"`
		Hours     float64 `json:"hours"`
	} `json:"budget"`
	Model    *string `json:"model" max_length:"40"`
	Effort   *string `json:"effort" max_length:"10"`
	Telegram bool    `json:"telegram" default:"true"`
	Enabled  bool    `json:"enabled" default:"true"`
	Kind     *string `json:"kind" oneof:"autopilot"` // the research autopilot's, made from its template
}

type made struct {
	Body fields `body:"json"`
}

type named struct {
	ID   string `path:"routine_id"`
	Body fields `body:"json"`
}

func (p *Pages) saved(r *http.Request, body fields, id string) (any, error) {
	routines, err := p.routines()
	if err != nil {
		return nil, err
	}
	optional := func(text *string) any {
		if text == nil {
			return nil
		}
		return *text
	}
	checked, err := CheckedFields(pyjson.Obj("name", body.Name, "goal", body.Goal, "schedule", body.Schedule,
		"budget", pyjson.Obj("usd", body.Budget.USD, "backtests", body.Budget.Backtests, "hours", body.Budget.Hours),
		"model", optional(body.Model), "effort", optional(body.Effort), "telegram", body.Telegram,
		"enabled", body.Enabled, "kind", optional(body.Kind)), p.Settings)
	if err != nil {
		return nil, err
	}
	revision, routine, err := routines.Store.Save(checked, body.Revision, p.Desk.Address(r), id, p.Settings.Routines)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision, "routine", routine), nil
}

func (p *Pages) create(r *http.Request, in *made) (any, error) { return p.saved(r, in.Body, "") }

func (p *Pages) change(r *http.Request, in *named) (any, error) {
	return p.saved(r, in.Body, in.ID)
}

type removed struct {
	ID       string `path:"routine_id"`
	Revision string `query:"revision" max_length:"64"`
}

func (p *Pages) remove(_ *http.Request, in *removed) (any, error) {
	routines, err := p.routines()
	if err != nil {
		return nil, err
	}
	revision, err := routines.Store.Remove(in.ID, in.Revision)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision), nil
}

type ran struct {
	ID string `path:"routine_id"`
}

func (p *Pages) run(r *http.Request, in *ran) (any, error) {
	routines, err := p.routines()
	if err != nil {
		return nil, err
	}
	conversation, err := routines.RunNow(r.Context(), in.ID)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("conversation", conversation), nil
}
