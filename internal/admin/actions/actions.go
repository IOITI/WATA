// Package actions is what the operator does to WATA as it trades: a signal of their own, a pause of new entries, a
// position to close, the day's report. Each is written in the audit trail and said on Telegram, and all can be switched
// off together (admin.actions_enabled).
package actions

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/events"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/web"
)

var (
	opening = []string{"long", "short"}
	closing = []string{"close-long", "close-short", "close-position"}
)

// noIndex is what a signal to close names: it applies to every position WATA manages, as the scheduler's do.
const noIndex = "n/a"

// Saxo is WATA's login to Saxo, as the operator renews it.
type Saxo interface {
	// Authorize gives the address of Saxo's sign-in page, for an account or for the one the services use.
	Authorize(ctx context.Context, environment *string) (string, error)
	// HandOver gives the services the code that Saxo sent back, checked against its state when there is one, and says for
	// which account.
	HandOver(ctx context.Context, code string, state *string, by string) (environment string, err error)
}

// Pages are the operator's actions.
type Pages struct {
	Desk     *operator.Desk
	Services *services.Services
	Hub      *events.Hub
	Proposed *proposed.Actions
	Entries  *postgres.DB // a connection that may write
	// Position is one by its id, nil when there is none.
	Position func(ctx context.Context, id string) (*pyjson.Object, error)
	Saxo     Saxo
	Indices  []string // those the trader takes
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.Acting.Post("/api/actions/signal", p.signal)
	doors.Acting.Post("/api/actions/pause-entries", p.pause)
	doors.Acting.Post("/api/actions/resume-entries", p.resume)
	doors.Acting.Post("/api/actions/close-position", p.close, http.StatusAccepted)
	doors.Acting.Post("/api/actions/daily-stats", p.report, http.StatusAccepted)
	doors.Acting.Post("/api/system/saxo/authorize", p.authorize)
	doors.Acting.Post("/api/system/saxo/auth-code", p.handOver, http.StatusNoContent)
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// signal sends one to the trader through the web server, as an alert would. The trader's rules apply to it.
func (p *Pages) signal(r *http.Request, in *struct {
	Body struct {
		Action     string   `json:"action"`
		Index      *string  `json:"indice"`
		Confidence *float64 `json:"confidence" ge:"0" le:"2"`
	} `body:"json"`
},
) (any, error) {
	action, index := in.Body.Action, noIndex
	switch {
	case slices.Contains(closing, action):
	case !slices.Contains(opening, action):
		return nil, web.Refuse(http.StatusUnprocessableEntity, fmt.Sprintf("Unsupported action '%s'", action))
	case in.Body.Index == nil || !slices.Contains(p.Indices, *in.Body.Index):
		var asked any
		if in.Body.Index != nil {
			asked = *in.Body.Index
		}
		return nil, web.Refuse(http.StatusUnprocessableEntity, fmt.Sprintf("Indice '%s' is not in the allowed indices", pytext.Str(asked)))
	default:
		index = *in.Body.Index
	}
	at := now()
	signal := pyjson.Obj("action", action, "indice", index, "signal_timestamp", at, "alert_timestamp", at)
	if in.Body.Confidence != nil && index != noIndex {
		signal.Set("confidence", *in.Body.Confidence)
	}
	id, err := p.Services.SendSignal(r.Context(), signal)
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "manual signal "+action, "indice="+index+" signal_uuid="+id)
	return pyjson.Obj("signal_uuid", id, "signal", signal), nil
}

// ofACard names the agent's proposal that an action applies.
type ofACard struct {
	Body *struct {
		Proposal *string `json:"proposal" max_length:"40"`
	} `body:"json"`
}

func (in *ofACard) proposal() *string {
	if in.Body == nil {
		return nil
	}
	return in.Body.Proposal
}

// pause makes the trader refuse every signal that would open a position. What closes one goes on.
func (p *Pages) pause(r *http.Request, in *ofACard) (any, error) {
	proposal, err := p.Proposed.Pending(in.proposal(), proposed.Pause)
	if err != nil {
		return nil, err
	}
	var state postgres.RiskState
	if err = p.Entries.PauseEntries(r.Context(), time.Now()); err == nil {
		state, err = p.Entries.RiskState(r.Context())
	}
	if err != nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The database is unavailable: the pause was NOT set")
	}
	var since any
	if !state.PausedSince.IsZero() {
		since = state.PausedSince
	}
	return p.done(r, proposal, "new entries paused", "entries_paused", since), nil
}

func (p *Pages) resume(r *http.Request, in *ofACard) (any, error) {
	proposal, err := p.Proposed.Pending(in.proposal(), proposed.Resume)
	if err != nil {
		return nil, err
	}
	if err := p.Entries.ResumeEntries(r.Context()); err != nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The database is unavailable: entries are still paused")
	}
	return p.done(r, proposal, "new entries resumed", "entries_resumed", nil), nil
}

// done says that new entries were paused, or resumed.
func (p *Pages) done(r *http.Request, proposal *proposed.Action, action, event string, since any) *pyjson.Object {
	p.Desk.Record(r, action, proposal.Said())
	p.Hub.Publish(event, &pyjson.Object{})
	answer := pyjson.Obj("entries_paused_since", since)
	p.Proposed.Settled(proposal, p.Desk.Address(r), answer)
	return answer
}

// close asks the position monitor to sell a position: it owns the exits, and knows which sales are under way.
func (p *Pages) close(r *http.Request, in *struct {
	Body struct {
		Proposal *string `json:"proposal" max_length:"40"`
		Position string  `json:"position_id" min_length:"1" max_length:"64"`
	} `body:"json"`
},
) (any, error) {
	id := in.Body.Position
	proposal, err := p.Proposed.Pending(in.Body.Proposal, proposed.Close)
	if err != nil {
		return nil, err
	}
	if proposal != nil && proposal.Parts.Get("position_id") != id {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The proposal closes another position")
	}
	position, err := p.Position(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if position == nil {
		return nil, web.Refuse(http.StatusNotFound, "Position not found")
	}
	if position.Get("position_status") != "Open" {
		return nil, web.Refuse(http.StatusConflict, "This position is not open")
	}
	// What is asked lives a minute in the queue: with nobody to read it, it would be lost in silence.
	queues, err := p.Services.Queues(r.Context())
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(queues, func(q services.Queue) bool { return q.Name == rabbit.Ops.Name && q.Consumers > 0 }) {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The position monitor is not running: nothing was sent")
	}
	if err := p.Services.PublishOps(r.Context(), pyjson.Obj("action", "close_position", "position_id", id, "requested_at", now())); err != nil {
		return nil, err
	}
	name, _ := position.Get("instrument_name").(string)
	if name == "" {
		name = "unknown instrument"
	}
	p.Desk.Record(r, "close of one position requested", strings.TrimSpace(fmt.Sprintf("position_id=%s (%s) %s", id, name, proposal.Said())))
	answer := pyjson.Obj("status", "queued", "position_id", id)
	p.Proposed.Settled(proposal, p.Desk.Address(r), answer)
	return answer, nil
}

// report asks for the day's figures now, as the scheduler does at 22:00.
func (p *Pages) report(r *http.Request, _ *struct{}) (any, error) {
	at := now()
	if err := p.Services.PublishOps(r.Context(), pyjson.Obj(
		"action", "daily_stats", "indice", noIndex, "signal_timestamp", at, "alert_timestamp", at, "mqsend_timestamp", at,
	)); err != nil {
		return nil, err
	}
	p.Desk.Record(r, "daily stats requested", "")
	return pyjson.Obj("status", "queued"), nil
}

func (p *Pages) authorize(r *http.Request, in *struct {
	Body struct {
		Environment *string `json:"environment" max_length:"16"`
	} `body:"json"`
},
) (any, error) {
	address, err := p.Saxo.Authorize(r.Context(), in.Body.Environment)
	return pyjson.Obj("url", address), err
}

func (p *Pages) handOver(r *http.Request, in *struct {
	Body struct {
		Code  string  `json:"code" min_length:"1" max_length:"2048"`
		State *string `json:"state" max_length:"256"`
	} `body:"json"`
},
) (any, error) {
	environment, err := p.Saxo.HandOver(r.Context(), in.Body.Code, in.Body.State, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "Saxo authorization code submitted", environment+" account")
	return nil, nil
}
