package releases

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/web"
)

// Pages are those of the releases. Reading them is for whoever is signed in. Asking for one to be applied is an action of the
// operator's: it is refused while something holds a container back, unless it is forced.
type Pages struct {
	*Releases

	Desk *operator.Desk
	// Situation is what holds a service back now, as the console sees it.
	Situation func(ctx context.Context) (*deploy.Situation, error)
	ActionsOn bool
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/system/release", p.release)
	doors.Acting.Post("/api/system/release/apply", p.apply, http.StatusAccepted)
}

// Held is what holds each container that waits back now, by its name, and what that was read from. watadeploy reads it again
// on the server.
func (p *Pages) Held(ctx context.Context, status *pyjson.Object) (*pyjson.Object, *deploy.Situation, error) {
	situation, err := p.Situation(ctx)
	if err != nil {
		return nil, nil, err
	}
	held := &pyjson.Object{}
	for name, container := range Waiting(status).All() {
		service := container.(*pyjson.Object).Text("role")
		if !slices.Contains(deploy.Order, service) {
			continue
		}
		if why := situation.HoldsDeploy(service); why != "" {
			held.Set(name, why)
		}
	}
	return held, situation, nil
}

func (p *Pages) release(r *http.Request, _ *struct{}) (any, error) {
	status := p.Status()
	if status.Len() == 0 {
		return pyjson.Obj(
			"available", false, "error", nothingSaid, "actions_enabled", p.ActionsOn, "status", status, "held", &pyjson.Object{},
			"applying", nil, "situation", nil,
		), nil
	}
	held, situation, err := p.Held(r.Context(), status)
	if err != nil {
		return nil, err
	}
	var applying any
	if apply := p.Applying(status); apply != nil {
		applying = apply
	}
	return pyjson.Obj(
		"available", true, "error", nil, "actions_enabled", p.ActionsOn, "status", status, "held", held,
		"applying", applying, "situation", situation.Object(),
	), nil
}

func (p *Pages) apply(r *http.Request, in *struct {
	Body struct {
		Containers []string `json:"containers" min_length:"1" max_length:"20"`
		Force      bool     `json:"force" default:"false"`
	} `body:"json"`
},
) (any, error) {
	var holds []string
	if status := p.Status(); status.Len() > 0 {
		held, _, err := p.Held(r.Context(), status)
		if err != nil {
			return nil, err
		}
		for name, why := range held.All() {
			if slices.Contains(in.Body.Containers, name) {
				holds = append(holds, fmt.Sprintf("%s: %s", name, why))
			}
		}
	}
	said := strings.Join(holds, "; ")
	if said != "" && !in.Body.Force {
		return nil, web.Refuse(http.StatusConflict,
			fmt.Sprintf("Held back: %s. Apply anyway to go ahead all the same: that is recorded", said))
	}
	asked, err := p.Ask(in.Body.Containers, in.Body.Force, "the System page, "+p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	containers, _ := asked.Get("containers").([]string)
	action, detail := fmt.Sprintf("apply %s to %s", pytext.Str(asked.Get("version")), strings.Join(containers, ", ")), ""
	if said != "" {
		action += " ANYWAY (" + said + ")"
	}
	if slices.Contains(containers, "admin1") {
		detail = "The admin goes last: its sessions end"
	}
	p.Desk.Record(r, action, detail)
	return pyjson.Obj("request", asked), nil
}
