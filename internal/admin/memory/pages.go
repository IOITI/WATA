package memory

import (
	"context"
	"net/http"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the Memory page's routes. What the operator does there is not audited: the journal says who.
type Pages struct {
	Store *Store // nil while the memory is not kept
	// Agent says whether the agent is on, and whether it uses its memory.
	Agent, Used bool
	// Titles gives each conversation's title, by id; nil without the agent.
	Titles func(context.Context) (map[string]any, error)
	Desk   *operator.Desk
}

// Routes puts them behind the operator's doors.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/agent/memory", p.state)
	in.Get("/api/agent/memory/history", p.history)
	in.Post("/api/agent/memory", p.create, http.StatusCreated)
	in.Put("/api/agent/memory/{entry}", p.change)
	in.Post("/api/agent/memory/{entry}/lock", p.lock)
	in.Delete("/api/agent/memory/{entry}", p.forget, http.StatusNoContent)
	in.Post("/api/agent/memory/restore", p.restore)
	in.Post("/api/agent/memory/pause", p.pause)
	in.Post("/api/agent/memory/resume", p.resume)
}

func (p *Pages) store() (*Store, error) {
	if p.Store == nil {
		return nil, web.Refuse(http.StatusNotFound, "The AI agent's memory is not kept here")
	}
	return p.Store, nil
}

func (p *Pages) operator(r *http.Request) (*Store, Author, error) {
	store, err := p.store()
	return store, Operator(p.Desk.Address(r)), err
}

func (p *Pages) state(_ *http.Request, _ *struct{}) (any, error) {
	store, err := p.store()
	if err != nil {
		return nil, err
	}
	entries, err := store.Entries("")
	if err != nil {
		return nil, err
	}
	pause, err := store.Pause()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("entries", entries, "pause", pause, "agent", p.Agent, "used", p.Agent && p.Used,
		"kinds", Kinds(), "limits", pyjson.Obj("entries", MaxEntries, "description", MaxDescription, "body", MaxBody)), nil
}

type of struct {
	Name *string `query:"name" max_length:"80"`
}

func (p *Pages) history(r *http.Request, in *of) (any, error) {
	store, err := p.store()
	if err != nil {
		return nil, err
	}
	lines, err := store.History(in.Name)
	if err != nil {
		return nil, err
	}
	var titles map[string]any
	if p.Titles != nil {
		if titles, err = p.Titles(r.Context()); err != nil {
			return nil, err
		}
	}
	items := []any{}
	for _, line := range lines {
		conversation, _ := line.Get("conversation").(string)
		items = append(items, line.Set("title_of", titles[conversation]))
	}
	return pyjson.Obj("items", items), nil
}

type created struct {
	Body struct {
		Name        string `json:"name" max_length:"80"`
		Kind        string `json:"kind" max_length:"20"`
		Description string `json:"description" max_length:"400"`
		Body        string `json:"body" max_length:"8000"`
		Locked      bool   `json:"locked" default:"true"`
	} `body:"json"`
}

func (p *Pages) create(r *http.Request, in *created) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	entry, _, err := store.Save(author, in.Body.Name, Change{Kind: in.Body.Kind, Description: in.Body.Description,
		Body: in.Body.Body, Locked: &in.Body.Locked, Create: true})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

type rewritten struct {
	Entry string `path:"entry"`
	Body  struct {
		Name        string `json:"name" max_length:"80"`
		Kind        string `json:"kind" max_length:"20"`
		Description string `json:"description" max_length:"400"`
		Body        string `json:"body" max_length:"8000"`
		Revision    int64  `json:"revision"`
		Locked      *bool  `json:"locked"`
	} `body:"json"`
}

func (p *Pages) change(r *http.Request, in *rewritten) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	entry, _, err := store.Save(author, in.Entry, Change{Kind: in.Body.Kind, Description: in.Body.Description,
		Body: in.Body.Body, Revision: in.Body.Revision, Locked: in.Body.Locked, NewName: &in.Body.Name})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

type locking struct {
	Entry string `path:"entry"`
	Body  struct {
		Locked bool `json:"locked"`
	} `body:"json"`
}

func (p *Pages) lock(r *http.Request, in *locking) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	entry, err := store.SetLock(author, in.Entry, in.Body.Locked)
	if err != nil {
		return nil, err
	}
	return entry, nil
}

type forgetting struct {
	Entry    string `path:"entry"`
	Revision int64  `query:"revision"`
}

func (p *Pages) forget(r *http.Request, in *forgetting) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	if _, err := store.Forget(author, in.Entry, in.Revision, ""); err != nil {
		return nil, err
	}
	return &web.Content{Status: http.StatusNoContent}, nil
}

type restoring struct {
	Body struct {
		Seq int64 `json:"seq"`
	} `body:"json"`
}

func (p *Pages) restore(r *http.Request, in *restoring) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	entry, err := store.Restore(author, in.Body.Seq)
	if err != nil {
		return nil, err
	}
	return entry, nil
}

func (p *Pages) paused(r *http.Request, paused bool) (any, error) {
	store, author, err := p.operator(r)
	if err != nil {
		return nil, err
	}
	pause, err := store.SetPause(author, paused)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("pause", pause), nil
}

func (p *Pages) pause(r *http.Request, _ *struct{}) (any, error) { return p.paused(r, true) }

func (p *Pages) resume(r *http.Request, _ *struct{}) (any, error) { return p.paused(r, false) }
