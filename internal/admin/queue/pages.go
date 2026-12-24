package queue

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the Research queue page's routes.
type Pages struct {
	Queue *Queue // nil while it is not kept
	Agent bool   // the agent is on
	// Tired gives the families tried long with nothing that held on later days; nil for none.
	Tired func(context.Context) (map[string]bool, error)
	// Autopilot gives the autopilot routine, nil without one.
	Autopilot func() (*pyjson.Object, error)
}

// Routes puts them behind the operator's doors.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/agent/queue", p.list)
	in.Post("/api/agent/queue", p.add, http.StatusCreated)
	in.Patch("/api/agent/queue/{item_id}", p.change)
	in.Delete("/api/agent/queue/{item_id}", p.remove)
}

func (p *Pages) queue() (*Queue, error) {
	if p.Queue == nil {
		return nil, web.Refuse(http.StatusNotFound, "The research queue is not kept here")
	}
	return p.Queue, nil
}

// today is the last day a hypothesis may come from: today in UTC and a day more, as the journal takes it.
func (p *Pages) today() pytime.Date { return pytime.DateOf(p.Queue.now().UTC()).Add(1) }

func (p *Pages) list(r *http.Request, _ *struct{}) (any, error) {
	queue, err := p.queue()
	if err != nil {
		return nil, err
	}
	var tired map[string]bool
	if p.Tired != nil {
		if tired, err = p.Tired(r.Context()); err != nil {
			return nil, err
		}
	}
	loaded, err := queue.Load(tired)
	if err != nil {
		return nil, err
	}
	var autopilot any
	if p.Autopilot != nil {
		found, err := p.Autopilot()
		if err != nil {
			return nil, err
		}
		if found != nil {
			enabled := any(true)
			if found.Has("enabled") {
				enabled = found.Get("enabled")
			}
			autopilot = pyjson.Obj("id", found.Get("id"), "name", found.Get("name"), "enabled", enabled)
		}
	}
	families := []any{}
	for _, family := range slices.Sorted(maps.Keys(tired)) {
		families = append(families, family)
	}
	return loaded.Set("tired", families).Set("agent", p.Agent).Set("autopilot", autopilot).
		Set("limits", pyjson.Obj("agent_waiting", AgentWaiting, "per_conversation", PerConversation)), nil
}

type added struct {
	Body struct {
		Revision    *string          `json:"revision" max_length:"64"`
		Title       string           `json:"title" max_length:"200"`
		Hypothesis  string           `json:"hypothesis" max_length:"4000"`
		Family      string           `json:"family" max_length:"200"`
		Rationale   *string          `json:"rationale" max_length:"4000"`
		Criteria    []*pyjson.Object `json:"criteria" max_length:"10" empty:""`
		MotivatedBy []string         `json:"motivated_by" max_length:"40" empty:""`
		Source      *string          `json:"source" max_length:"120"`
	} `body:"json"`
}

func listOf[T any](values []T) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = value
	}
	return list
}

func orNil(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func (p *Pages) add(_ *http.Request, in *added) (any, error) {
	queue, err := p.queue()
	if err != nil {
		return nil, err
	}
	body := in.Body
	source := ""
	if body.Source != nil {
		source = *body.Source
	}
	fields := pyjson.Obj("title", body.Title, "hypothesis", body.Hypothesis, "family", body.Family,
		"rationale", orNil(body.Rationale), "criteria", listOf(body.Criteria), "motivated_by", listOf(body.MotivatedBy))
	revision, item, err := queue.Add(fields, Filed{By: Operator, Source: source, Today: p.today(), Revision: body.Revision})
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision, "item", item), nil
}

type changed struct {
	ID   string `path:"item_id"`
	Body struct {
		Revision    string            `json:"revision" max_length:"64"`
		Title       *string           `json:"title" max_length:"200"`
		Hypothesis  *string           `json:"hypothesis" max_length:"4000"`
		Family      *string           `json:"family" max_length:"200"`
		Rationale   *string           `json:"rationale" max_length:"4000"`
		Criteria    *[]*pyjson.Object `json:"criteria" max_length:"10"`
		MotivatedBy *[]string         `json:"motivated_by" max_length:"40"`
		State       *string           `json:"state" oneof:"waiting dropped"`
		Move        *int64            `json:"move" ge:"0" le:"10000"`
	} `body:"json"`
}

func (p *Pages) change(_ *http.Request, in *changed) (any, error) {
	queue, err := p.queue()
	if err != nil {
		return nil, err
	}
	body := in.Body
	fields := &pyjson.Object{}
	for _, one := range []struct {
		key   string
		value *string
	}{{"title", body.Title}, {"hypothesis", body.Hypothesis}, {"family", body.Family}, {"rationale", body.Rationale}} {
		if one.value != nil {
			fields.Set(one.key, *one.value)
		}
	}
	if body.Criteria != nil {
		fields.Set("criteria", listOf(*body.Criteria))
	}
	if body.MotivatedBy != nil {
		fields.Set("motivated_by", listOf(*body.MotivatedBy))
	}
	edit := Edit{Fields: fields, State: body.State, Today: p.today()}
	if body.Move != nil {
		move := int(*body.Move)
		edit.Move = &move
	}
	revision, item, err := queue.Edit(in.ID, body.Revision, edit)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision, "item", item), nil
}

type gone struct {
	ID       string `path:"item_id"`
	Revision string `query:"revision" max_length:"64"`
}

func (p *Pages) remove(_ *http.Request, in *gone) (any, error) {
	queue, err := p.queue()
	if err != nil {
		return nil, err
	}
	revision, err := queue.Remove(in.ID, in.Revision)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision), nil
}
