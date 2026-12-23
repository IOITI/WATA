package storage

import (
	"net/http"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the Disk page's.
type Pages struct {
	Desk      *operator.Desk
	Cleanups  *Cleanups
	ActionsOn bool
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/system/disk", p.overview)
	doors.SignedIn.Post("/api/system/disk/projection", p.projection)
	doors.SignedIn.Get("/api/system/disk/cleanups", p.cleanups)
	doors.Acting.Post("/api/system/disk/cleanups/{action}", p.run)
}

type nothing struct{}

func (p *Pages) overview(*http.Request, *nothing) (any, error) {
	return p.Cleanups.Watch.Overview(), nil
}

func (p *Pages) projection(_ *http.Request, in *struct {
	Body struct {
		Retentions *pyjson.Object `json:"retentions" values:"integer" empty:""`
		Horizons   *[]int64       `json:"horizons"`
	} `body:"json"`
},
) (any, error) {
	var horizons []int64
	if in.Body.Horizons != nil {
		horizons = *in.Body.Horizons
	}
	found, err := p.Cleanups.Watch.Projection(in.Body.Retentions, horizons)
	if err != nil {
		return nil, web.Refuse(http.StatusUnprocessableEntity, err.Error())
	}
	return found, nil
}

func (p *Pages) cleanups(*http.Request, *nothing) (any, error) {
	return pyjson.Obj("items", p.Cleanups.Offers(), "actions_enabled", p.ActionsOn), nil
}

func (p *Pages) run(r *http.Request, in *struct {
	Action string `path:"action"`
},
) (any, error) {
	found, err := p.Cleanups.Run(in.Action, "the Disk page, "+p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	if in.Action == server {
		p.Desk.Record(r, "disk cleanup on the server",
			"Older releases, untagged images, Docker's build cache no image holds, unused for a day")
	}
	return found, nil
}
