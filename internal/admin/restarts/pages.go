package restarts

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// costs are what a restart costs each service, said before it is asked.
var costs = map[string]string{
	"web_server":        "The latest signal it keeps for each index is emptied, and a webhook arriving meanwhile is refused.",
	"trader":            "A signal arriving while it starts again is taken only if it is still recent once the trader polls.",
	"position_monitor":  "Sales still being tried wait, and no exit is decided, until its stream is back (seconds).",
	"scheduler":         "A job due while it starts again is missed.",
	"watchlist_manager": "Until it has found the turbos again, the trader searches Saxo itself (seconds more per entry).",
	"telegram":          "Messages wait in the queue meanwhile, and are sent once it is back.",
	"admin": "You are signed out, and the backtests and studies running are stopped; the AI agent's requests are " +
		"taken up again once it is back.",
	"price_recorder": "About ten seconds of bars are not recorded, and cannot be fetched afterwards.",
	"capital_feed":   "About ten seconds of bars are not recorded; the TA engine waits for them.",
	"ta_engine":      "Every rule loads its history again, seconds to minutes; no signal is sent meanwhile.",
}

// ofContainer is what the control service says of a container that is passed on as it is.
var ofContainer = []string{
	"container", "state", "running", "started_at", "finished_at", "exit_code", "oom_killed", "restart_count", "image",
	"restarting", "last_restart",
}

const noControl = "No control service runs beside this admin: restart the services on the server (docker restart)"

// soon is how long what is held waits for the control service to say when a service started.
const soon = 2 * time.Second

// Pages are those of the services.
type Pages struct {
	Desk     *operator.Desk
	Proposed *proposed.Actions
	Control  *Control
	Plans    *Plans
	// Situation is what holds a restart back now, and Saves what was changed of the configuration.
	Situation func(ctx context.Context) (*deploy.Situation, error)
	Saves     func() Saves
	// AsOf is config.json as it was at a moment, nil when that is not known, and whether it is the file still.
	AsOf func(moment time.Time) (config *pyjson.Object, current bool)
	// Deploying says whether a deploy is applying a release: a restart waits for its end.
	Deploying func() bool
	ActionsOn bool
	// Started is the console's own start, which stands for every service's when nothing says when each did: they all start
	// together.
	Started time.Time
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/system/services", p.services)
	doors.Acting.Post("/api/system/services/restart", p.restart, http.StatusAccepted)
	doors.Acting.Post("/api/system/services/{service}/restart", p.restartOne, http.StatusAccepted)
}

// Needed are the services that run without a change saved since they started, by their ids and names, in the order they are
// restarted. It is false when the control service cannot say when each did.
func (p *Pages) Needed(ctx context.Context) ([]*pyjson.Object, bool) {
	if !p.Control.There() {
		return nil, false
	}
	found, err := p.Control.Services(ctx, recent)
	if err != nil {
		return nil, false
	}
	saves, pending := p.Saves(), map[string]Pending{}
	for _, one := range found {
		if pyjson.Truthy(one.Get("running")) {
			service := one.Text("service")
			pending[service] = saves.Since(service, startOf(one))
		}
	}
	var needed []*pyjson.Object
	for _, service := range deploy.Order {
		if pending[service].Any() {
			needed = append(needed, pyjson.Obj("id", service, "name", nameOf(service)))
		}
	}
	return needed, true
}

// RunsWith is config.json as a service runs with it, which reads it once, as it starts: one that does not run takes it as it
// is now. It is false when that cannot be known. While the control service does not say when the service started, this
// console's own start stands for it, as long as nothing was saved since.
func (p *Pages) RunsWith(ctx context.Context, service string) (*pyjson.Object, bool) {
	started, said := p.startedAt(ctx, service)
	if !said {
		config, current := p.AsOf(p.Started)
		return config, current && config != nil
	}
	if started.IsZero() {
		started = time.Now()
	}
	config, _ := p.AsOf(started)
	return config, config != nil
}

// startedAt is when a service's container started, the zero moment while it does not run: false when nobody says.
func (p *Pages) startedAt(ctx context.Context, service string) (time.Time, bool) {
	if !p.Control.There() {
		return time.Time{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, soon)
	defer cancel()
	found, err := p.Control.Services(ctx, recent)
	if err != nil {
		return time.Time{}, false
	}
	for _, one := range found {
		if one.Text("service") == service {
			return startOf(one), true
		}
	}
	return time.Time{}, false
}

// startOf is when a container started, the zero moment while it does not run.
func startOf(container *pyjson.Object) time.Time {
	if !pyjson.Truthy(container.Get("running")) {
		return time.Time{}
	}
	started, _ := deploy.Moment(container.Text("started_at"))
	return started
}

// services are each service with its container as Docker has it, the saved changes it does not run with, what holds its
// restart back now and what one costs.
func (p *Pages) services(r *http.Request, _ *struct{}) (any, error) {
	found, wrong, err := p.containers(r.Context())
	if err != nil {
		return nil, err
	}
	situation, err := p.Situation(r.Context())
	if err != nil {
		return nil, err
	}
	saves, all := p.Saves(), make([]*pyjson.Object, len(deploy.Order))
	for i, service := range deploy.Order {
		started := p.Started
		if len(found) > 0 {
			started = startOf(found[service])
		}
		all[i] = pyjson.Obj("id", service, "name", nameOf(service), "trading_path", deploy.Trades(service))
		for _, key := range ofContainer {
			all[i].Set(key, found[service].Get(key))
		}
		all[i].Set("pending", saves.Since(service, started).Object()).Set("refusal", pyjson.TextOrNull(situation.HoldsRestart(service))).
			Set("cost", costs[service])
	}
	var latest any
	if plan := p.Plans.Latest(); plan != nil {
		latest = plan
	}
	return pyjson.Obj(
		"available", wrong == "",
		"error", pyjson.TextOrNull(wrong),
		"starts_known", len(found) > 0, // or the changes are counted from the console's own
		"actions_enabled", p.ActionsOn,
		"services", all,
		"plan", latest,
		"situation", situation.Object(),
	), nil
}

// containers are what the control service says of each service's, or in words what keeps it from saying it.
func (p *Pages) containers(ctx context.Context) (found map[string]*pyjson.Object, wrong string, err error) {
	if !p.Control.There() {
		return nil, noControl, nil
	}
	all, err := p.Control.Services(ctx, 0)
	if refuse.Is(err, refuse.Unavailable) {
		return nil, fmt.Sprintf("The control service cannot be reached (%s)", err), nil
	}
	found = map[string]*pyjson.Object{}
	for _, one := range all {
		found[one.Text("service")] = one
	}
	return found, "", err
}

func (p *Pages) restart(r *http.Request, in *struct {
	Body struct {
		Services []string `json:"services" min_length:"1" max_length:"10"`
		Force    bool     `json:"force" default:"false"`
		Proposal *string  `json:"proposal" max_length:"40"`
	} `body:"json"`
},
) (any, error) {
	return p.begin(r, in.Body.Services, in.Body.Force, in.Body.Proposal)
}

func (p *Pages) restartOne(r *http.Request, in *struct {
	Service string `path:"service"`
	Body    struct {
		Force    bool    `json:"force" default:"false"`
		Proposal *string `json:"proposal" max_length:"40"`
	} `body:"json"`
},
) (any, error) {
	if !slices.Contains(deploy.Order, in.Service) {
		return nil, web.Refuse(http.StatusNotFound, in.Service+" is not one of WATA's services")
	}
	return p.begin(r, []string{in.Service}, in.Body.Force, in.Body.Proposal)
}

// begin restarts services one after the other, unless something holds one of them back and it is not forced.
func (p *Pages) begin(r *http.Request, services []string, force bool, card *string) (any, error) {
	wanted, err := deploy.Ordered(services)
	if err != nil {
		return nil, web.Refuse(http.StatusUnprocessableEntity, err.Error())
	}
	proposal, err := p.Proposed.Pending(card, proposed.Restart)
	if err != nil {
		return nil, err
	}
	if proposal != nil && !same(proposal.Parts.Objects("services"), wanted) {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The proposal restarts other services")
	}
	switch {
	case !p.Control.There():
		return nil, web.Refuse(http.StatusServiceUnavailable, noControl)
	case p.Plans.Busy():
		return nil, web.Refuse(http.StatusConflict, "A restart is already under way: wait for it to end")
	case p.Deploying():
		return nil, web.Refuse(http.StatusConflict, "A deploy is applying a release: wait for it to end")
	}
	situation, err := p.Situation(r.Context())
	if err != nil {
		return nil, err
	}
	var names, holds []string
	for _, service := range wanted {
		names = append(names, nameOf(service))
		if why := situation.HoldsRestart(service); why != "" {
			holds = append(holds, nameOf(service)+": "+why)
		}
	}
	said := strings.Join(holds, "; ")
	if said != "" && !force {
		return nil, web.Refuse(http.StatusConflict,
			fmt.Sprintf("Held back: %s. Restart anyway to go ahead all the same: that is recorded", said))
	}
	by := p.Desk.Address(r)
	begun, err := p.Plans.Start(wanted, force, by)
	if err != nil {
		return nil, err
	}
	action, detail := "restart "+strings.Join(names, ", "), ""
	if said != "" {
		action += " ANYWAY (" + said + ")"
	}
	if slices.Contains(wanted, console) {
		detail = "The admin restarts last: its sessions end"
	}
	p.Desk.Record(r, action, strings.TrimSpace(detail+" "+proposal.Said()))
	p.Proposed.Settled(proposal, by, pyjson.Obj("services", wanted))
	return pyjson.Obj("plan", begun), nil
}

// same says whether a proposal names these services, and no other.
func same(proposal []*pyjson.Object, wanted []string) bool {
	named := map[string]bool{}
	for _, one := range proposal {
		named[one.Text("id")] = true
	}
	return slices.Equal(slices.Sorted(maps.Keys(named)), slices.Sorted(slices.Values(wanted)))
}
