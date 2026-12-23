package editor

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Pages are those of the configuration.
type Pages struct {
	*Editor

	Desk *operator.Desk
	// Live are the indices a signal rule is live on.
	Live func() []string
	// Restart says whether a service runs without a change saved since it started.
	Restart func(ctx context.Context) bool
}

func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/config/catalog", p.catalog)
	doors.SignedIn.Get("/api/config/history", p.history)
	doors.SignedIn.Get("/api/config", p.config)
	doors.Editing.Post("/api/config/validate", p.validate)
	doors.Editing.Put("/api/config", p.save)
	doors.SignedIn.Get("/api/config/backups", p.backups)
	doors.SignedIn.Get("/api/config/backups/{name}", p.backup)
	doors.Editing.Post("/api/config/backups/{name}/restore", p.restore)
}

func (p *Pages) catalog(*http.Request, *struct{}) (any, error) { return catalog.Object(), nil }

func (p *Pages) history(_ *http.Request, in *struct {
	Limit int64 `query:"limit" default:"100"`
}) (any, error) {
	return pyjson.Obj("items", p.History(int(min(max(in.Limit, 1), 1000)))), nil
}

func (p *Pages) config(r *http.Request, _ *struct{}) (any, error) {
	loaded, err := p.Load()
	if err != nil {
		return nil, err
	}
	modified, err := p.ModifiedAt()
	if err != nil {
		return nil, err
	}
	return loaded.
		Set("unknown", catalog.Unknown(loaded.Get("config"))). // a mistake or a leftover, which nothing reads
		Set("editable", p.Desk.EditingOn).
		Set("restart_required", p.Restart(r.Context())).
		Set("modified_at", pytime.FromTimestamp(pytime.Timestamp(modified), modified.UTC().Location())), nil
}

// configured is a configuration as the page sends it.
type configured struct {
	Config *pyjson.Object `json:"config"`
}

func (p *Pages) validate(_ *http.Request, in *struct {
	Body configured `body:"json"`
}) (any, error) {
	preview, err := p.Preview(in.Body.Config, p.Live())
	if err != nil {
		return nil, err
	}
	answer := pyjson.Obj("valid", true)
	for key, value := range preview.All() {
		answer.Set(key, value)
	}
	return answer, nil
}

func (p *Pages) save(r *http.Request, in *struct {
	Body struct {
		Config   *pyjson.Object `json:"config"`
		Revision string         `json:"revision"`
	} `body:"json"`
}) (any, error) {
	saved, err := p.Save(in.Body.Config, in.Body.Revision, p.Desk.Address(r), "saved")
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "configuration saved", fmt.Sprintf("%s Previous version kept as %s.", saved.Said(), saved.Backup))
	return saved.answer(), nil
}

func (s *Saved) answer() *pyjson.Object {
	return s.Object().Set("restart_required", len(s.Impact.Services) > 0)
}

func (p *Pages) backups(*http.Request, *struct{}) (any, error) {
	kept, err := p.Backups()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", kept), nil
}

type named struct {
	Name string `path:"name"`
}

func (p *Pages) backup(_ *http.Request, in *named) (any, error) { return p.Backup(in.Name) }

func (p *Pages) restore(r *http.Request, in *struct {
	named

	Body struct {
		Revision string `json:"revision"`
	} `body:"json"`
}) (any, error) {
	saved, err := p.Restore(in.Name, in.Body.Revision, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "configuration restored", fmt.Sprintf(
		"From %s; the replaced version is kept as %s. %s", saved.Restored, saved.Backup, saved.Said(),
	))
	return saved.answer(), nil
}

// What an audit entry, and so Telegram, names of a save.
const (
	mostNamed = 8
	longest   = 120 // a key's name is the saver's, and Telegram refuses what is too long
)

// Said is what an audit entry says of a save: the keys changed, and where they apply.
func (s *Saved) Said() string {
	if len(s.Changes) == 0 {
		return "Nothing changed."
	}
	var paths []string
	for _, change := range s.Changes[:min(len(s.Changes), mostNamed)] {
		path := change.Path
		if pytext.Len(path) > longest {
			path = pytext.Head(path, longest-1) + "…"
		}
		paths = append(paths, path)
	}
	said := "Changed " + strings.Join(paths, ", ")
	if more := len(s.Changes) - mostNamed; more > 0 {
		said += fmt.Sprintf(" and %d more", more)
	}
	said += "."
	var services []string
	for _, service := range catalog.Services() {
		for _, id := range s.Impact.Services {
			if id == service.ID {
				services = append(services, service.Name)
			}
		}
	}
	if len(services) > 0 {
		said += " Applies at the next start of: " + strings.Join(services, ", ") + "."
	}
	return said
}
