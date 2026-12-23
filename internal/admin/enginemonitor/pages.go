package enginemonitor

import (
	"context"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are what the console says of the TA engine: what it raised, how it is and how fast it runs.
type Pages struct {
	Records Records
	Config  interface{ Value(path string) any }
	// Rules are the signal rules as rules.json has them now.
	Rules     *pine.Rules
	ShadowDay int
	Now       func() time.Time
}

// Routes gives the pages their paths, each behind the session.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/ta/signals", p.signals)
	in.Get("/api/ta/engine", p.engine)
	in.Get("/api/ta/monitor/now", p.monitorNow)
	in.Get("/api/ta/monitor", p.monitor)
}

func (p *Pages) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return pytime.Now().UTC()
}

type signalsAsked struct {
	From  *pytime.Date `query:"from"`
	To    *pytime.Date `query:"to"`
	Rule  *string      `query:"rule" pattern:"^[0-9a-f]{12}$"`
	Limit int64        `query:"limit" default:"500" ge:"1" le:"2000"`
}

func (p *Pages) signals(r *http.Request, in *signalsAsked) (any, error) {
	which := Which{From: in.From, To: in.To, Rule: in.Rule}
	items, err := p.Records.Signals(r.Context(), which, int(in.Limit))
	if err != nil {
		return nil, err
	}
	total, err := p.Records.SignalsTotal(r.Context(), which)
	if items == nil {
		items = []*pyjson.Object{}
	}
	return pyjson.Obj("items", items, "total", total), err
}

// watched is what the monitor judges by; the rules and their states are those of now, none without a readable file.
func (p *Pages) watched(settings pine.EngineSettings, states *pyjson.Object) Watched {
	rules := &pyjson.Object{}
	if loaded, err := p.Rules.Load(); err == nil {
		for i := range loaded.Rules {
			rules.Set(loaded.Rules[i].ID, loaded.Rules[i].Kept)
		}
	}
	return Watched{Settings: settings, ShadowDay: p.ShadowDay, Rules: rules, States: states, Zone: p.Records.Zone}
}

// Warning is what the monitor's checks of the last minutes find wrong while the engine runs, "" for nothing: what health,
// and the Signal rules and Engine monitor pages, add to the engine's state.
func (p *Pages) Warning(ctx context.Context) string {
	settings, _ := pine.ReadEngineSettings(p.Config)
	recent, err := p.Records.Recent(ctx, p.now().Add(-windowMinutes*time.Minute), tickSeconds*1000)
	if err != nil {
		return ""
	}
	states, err := p.Records.RuleStates(ctx)
	if err != nil {
		states = &pyjson.Object{}
	}
	checks, err := p.watched(settings, states).Checks(recent)
	if err != nil {
		return ""
	}
	return HealthWarning(checks)
}

func (p *Pages) engine(r *http.Request, _ *struct{}) (any, error) {
	ctx := r.Context()
	state, err := p.Records.State(ctx)
	if err != nil {
		return nil, err
	}
	enabled, status, detail := false, health.Down, ""
	settings, invalid := pine.ReadEngineSettings(p.Config)
	if invalid != nil {
		detail = "Invalid configuration: " + invalid.Error()
	} else {
		enabled = settings.Enabled
		var last *health.Sign
		if state != nil {
			at, _ := state.Get("updated_at").(time.Time)
			said, _ := state.Get("state").(string)
			why, _ := state.Get("detail").(string)
			last = &health.Sign{At: at, State: said, Detail: why, Figures: state.In("figures")}
		}
		status, detail = health.EngineState(enabled, last, p.now())
		if status == health.OK {
			if wrong := p.Warning(ctx); wrong != "" {
				status, detail = health.Warning, wrong
			}
		}
	}
	states, err := p.Records.RuleStates(ctx)
	return pyjson.Obj("enabled", enabled, "status", string(status), "detail", detail, "engine", state, "rules", states), err
}

// EngineNow is the Engine monitor's Now panel: the route's answer, and what the AI agent reads of the engine.
func (p *Pages) EngineNow(ctx context.Context) (*pyjson.Object, error) {
	settings, _ := pine.ReadEngineSettings(p.Config)
	now := p.now()
	state, err := p.Records.State(ctx)
	if err != nil {
		return nil, err
	}
	recent, err := p.Records.Recent(ctx, now.Add(-windowMinutes*time.Minute), tickSeconds*1000)
	if err != nil {
		return nil, err
	}
	states, err := p.Records.RuleStates(ctx)
	if err != nil {
		return nil, err
	}
	return p.watched(settings, states).Now(state, recent, now)
}

func (p *Pages) monitorNow(r *http.Request, _ *struct{}) (any, error) {
	return p.EngineNow(r.Context())
}

type periodAsked struct {
	Hours int64   `query:"hours" default:"24" ge:"1" le:"720"`
	Rule  *string `query:"rule" pattern:"^[0-9a-f]{12}$"`
}

func (p *Pages) monitor(r *http.Request, in *periodAsked) (any, error) {
	ctx := r.Context()
	settings, _ := pine.ReadEngineSettings(p.Config)
	state, err := p.Records.State(ctx)
	if err != nil {
		return nil, err
	}
	w := p.watched(settings, nil)
	days := w.KeptDays(state)
	hours, err := PeriodOf(in.Hours, days)
	if err != nil {
		return nil, web.Refuse(http.StatusUnprocessableEntity, err.Error())
	}
	bucket := BucketOf(hours)
	now := p.now()
	start := PeriodStart(now, hours, bucket)
	measures, err := p.Records.Period(ctx, Asked{
		Start: start, End: now, Bucket: bucket, Rule: in.Rule,
		SignalAge: seconds(settings.MaxSignalAge), SlowTickMS: tickSeconds * 1000,
	})
	if err != nil {
		return nil, err
	}
	if w.States, err = p.Records.RuleStates(ctx); err != nil {
		return nil, err
	}
	return w.Page(Span{Hours: hours, Days: days, Bucket: bucket, Start: start, End: now, Rule: in.Rule}, state, measures), nil
}
