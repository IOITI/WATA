// Package researchpages are the routes of Claude's research on the server as the operator watches it
// (src/admin/routers/research.py): the MCP endpoint (on or off in the configuration, paused or not here), its tokens, the
// last calls Claude made and what its share of the server holds; the experiments of the journal Claude keeps, and the
// lock box. The forward checks' routes are package forward's.
//
// Pausing the endpoint, making a token and revoking one are operator actions: recorded in the audit trail and announced on
// Telegram. A token made here is shown once and never again. Moving or clearing the lock box is the operator's own
// research and changes nothing that trades: no audit.
package researchpages

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/forward"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/studies"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
	"github.com/IOITI/wata/internal/web"
)

const (
	recentCalls = 100
	claude      = "claude" // who Claude's runs, scripts and rules are made by
)

// Tokens are what opens the endpoint, as the operator manages them.
type Tokens interface {
	Entries() []*pyjson.Object
	Readable() bool
	Create(ctx context.Context, name string, days int) (string, *pyjson.Object, error)
	Revoke(ctx context.Context, nameOrID string) ([]*pyjson.Object, error)
}

// Pages are the routes.
type Pages struct {
	Enabled bool // admin.mcp_enabled
	Pause   *endpoint.Pause
	Tokens  Tokens
	Limits  endpoint.Limits
	Calls   *endpoint.Calls

	// What Claude's work holds of the server now.
	Backtests *backtests.Runs
	Scripts   *pine.Scripts
	Rules     *pine.Rules
	Studies   *studies.Service

	Journal *experiments.Journal
	Forward *forward.Checks // nil while backtests are switched off

	// StrategyName refuses a strategy that no day can be noted for (marketdays.Service).
	StrategyName func(ctx context.Context, strategy string) (string, error)

	Desk *operator.Desk
}

// Routes puts them behind the operator's doors.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/mcp", p.state)
	doors.Acting.Post("/api/mcp/tokens", p.create)
	in.Post("/api/mcp/tokens/{token_id}/revoke", p.revoke)
	in.Put("/api/mcp/paused", p.pause)
	in.Get("/api/research/experiments", p.experiments)
	in.Post("/api/research/experiments", p.open, http.StatusCreated)
	in.Put("/api/research/lockbox", p.lockbox)
}

// share is what Claude's work holds of the server now: its runs, scripts and rules, and the hour's studies.
func (p *Pages) share() (*pyjson.Object, error) {
	var scripts, rules, live, studied any
	day, today := time.Now().UTC().Format("20060102"), 0
	for _, id := range p.Backtests.IDs(backtests.Filter{Maker: claude}) {
		if strings.HasPrefix(id, day) {
			today++
		}
	}
	if p.Scripts != nil {
		loaded, err := p.Rules.Load()
		if err != nil {
			return nil, err
		}
		kept, running := 0, 0
		for _, rule := range loaded.Rules {
			switch {
			case rule.MadeBy != claude:
			case rule.Mode == pine.Live:
				running++
			default:
				kept++
			}
		}
		scripts, rules, live = p.Scripts.CountMadeBy(claude), kept, running
	}
	if p.Studies != nil {
		studied = int64(math.RoundToEven(p.Studies.Spent().Seconds()))
	}
	return pyjson.Obj("waiting_runs", p.Backtests.WaitingOf(claude), "runs_today", today, "scripts", scripts, "rules", rules, "live_rules", live,
		"study_seconds_last_hour", studied), nil
}

func (p *Pages) state(_ *http.Request, _ *struct{}) (any, error) {
	share, err := p.share()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("enabled", p.Enabled, "paused", p.Pause.State(), "tokens_readable", p.Tokens.Readable(),
		"tokens", p.Tokens.Entries(), "limits", p.Limits.Object(), "share", share, "calls", p.Calls.Recent(recentCalls)), nil
}

type newToken struct {
	Body struct {
		Name string `json:"name" min_length:"1" max_length:"40"`
		Days int64  `json:"days" default:"90" ge:"1" le:"365"`
	} `body:"json"`
}

// create gives a token for Claude on a machine, shown in this answer once: only its sha256 is kept.
func (p *Pages) create(r *http.Request, in *newToken) (any, error) {
	token, entry, err := p.Tokens.Create(r.Context(), in.Body.Name, int(in.Body.Days))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "MCP token created",
		"name="+entry.Text("name")+" id="+entry.Text("id")+" until "+entry.Text("expires_at"))
	return pyjson.Obj("token", token, "entry", entry), nil
}

type revoking struct {
	ID string `path:"token_id"`
}

func (p *Pages) revoke(r *http.Request, in *revoking) (any, error) {
	entries := p.Tokens.Entries()
	// By id only: a name could revoke several tokens at once.
	place := slices.IndexFunc(entries, func(entry *pyjson.Object) bool { return entry.Text("id") == in.ID })
	if place < 0 {
		return nil, web.Refuse(http.StatusNotFound, "No such token")
	}
	revoked, err := p.Tokens.Revoke(r.Context(), in.ID)
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "MCP token revoked", "name="+entries[place].Text("name")+" id="+in.ID)
	return pyjson.Obj("revoked", revoked), nil
}

type pausing struct {
	Body struct {
		Paused bool `json:"paused"`
	} `body:"json"`
}

func (p *Pages) pause(r *http.Request, in *pausing) (any, error) {
	before := p.Pause.Paused()
	state, err := p.Pause.Set(in.Body.Paused, time.Now())
	if err != nil {
		return nil, err
	}
	if before != in.Body.Paused {
		said := "MCP endpoint resumed"
		if in.Body.Paused {
			said = "MCP endpoint paused"
		}
		p.Desk.Record(r, said, "")
	}
	return state, nil
}

// experiments gives the journal, newest first, each experiment with its newest forward check in short; the families with
// their trials, the track record, and the lock box.
func (p *Pages) experiments(_ *http.Request, _ *struct{}) (any, error) {
	found, err := p.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	checks := map[string]*pyjson.Object{}
	if p.Forward != nil {
		for id, check := range p.Forward.OfExperiments().All() {
			checks[id], _ = check.(*pyjson.Object)
		}
	}
	listed := []any{}
	for _, experiment := range slices.Backward(found) {
		var check any
		if held := checks[experiment.ID]; held != nil {
			check = held
		}
		listed = append(listed, experiment.Object().Set("forward_check", check))
	}
	families, err := p.Journal.Families()
	if err != nil {
		return nil, err
	}
	trials := &pyjson.Object{}
	for _, family := range families {
		trials.Set(family.Name, family.Trials)
	}
	var running any
	if p.Forward != nil {
		active := 0
		for _, check := range checks {
			if check.Get("state") == forward.Active {
				active++
			}
		}
		running = pyjson.Obj("active", active, "most", forward.MaxActive)
	}
	return pyjson.Obj("experiments", listed, "families", trials, "track_record", record.Of(found, checks).Object(),
		"forward", running, "lockbox", boxed(p.Journal.LockBox())), nil
}

type opening struct {
	Body struct {
		Title       string   `json:"title" min_length:"1" max_length:"200"`
		Hypothesis  string   `json:"hypothesis" min_length:"1" max_length:"2000"`
		Family      string   `json:"family" min_length:"1" max_length:"80"`
		Plan        string   `json:"plan" max_length:"2000" default:""`
		MotivatedBy []string `json:"motivated_by" max_length:"20" default:"[]"`
		Criteria    []any    `json:"criteria" max_length:"6" default:"[]"`
		Cause       string   `json:"cause" max_length:"24" default:""`
		About       string   `json:"about" max_length:"40" default:""`
		NewFamily   bool     `json:"new_family" default:"false"`
	} `body:"json"`
}

// open opens an experiment of the operator's, under the same checks as Claude's.
func (p *Pages) open(r *http.Request, in *opening) (any, error) {
	said, operator := &in.Body, "operator"
	days := make([]any, len(said.MotivatedBy))
	for i, day := range said.MotivatedBy {
		days[i] = day
	}
	asked := experiments.Opening{Title: said.Title, Hypothesis: said.Hypothesis, Family: said.Family, Plan: said.Plan, MadeBy: &operator,
		MotivatedBy: days, Criteria: said.Criteria, Cause: said.Cause, About: said.About}
	if err := record.MayOpen(p.Journal, asked, said.NewFamily); err != nil {
		return nil, err
	}
	if asked.About != "" && p.StrategyName != nil {
		if _, err := p.StrategyName(r.Context(), asked.About); err != nil {
			return nil, err
		}
	}
	opened, err := p.Journal.New(asked)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("id", opened.Get("experiment"), "family", opened.Get("family")), nil
}

func boxed(box *experiments.LockBox) any {
	if box == nil {
		return nil
	}
	return box.Object()
}

// lockboxAsked: neither day for no lock box any more; no end for every day after the start.
type lockboxAsked struct {
	Body struct {
		Start *pytime.Date `json:"start"`
		End   *pytime.Date `json:"end"`
	} `body:"json"`
}

func (p *Pages) lockbox(_ *http.Request, in *lockboxAsked) (any, error) {
	start, end := in.Body.Start, in.Body.End
	if start == nil {
		if end != nil {
			return nil, web.Refuse(http.StatusUnprocessableEntity, "A lock box starts on a day")
		}
		p.Journal.ClearLockBox()
		return pyjson.Obj("lockbox", nil), nil
	}
	if end != nil && end.Before(*start) {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The lock box ends before it starts")
	}
	setBy := "operator"
	box, err := p.Journal.SetLockBox(*start, end, &setBy, false)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("lockbox", boxed(box)), nil
}
