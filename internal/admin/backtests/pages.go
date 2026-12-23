package backtests

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/projection"
	"github.com/IOITI/wata/internal/admin/propfirm"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

// Pages are those of the backtests, but for the days on paper and the configurations, whose own addresses come before
// a run's. They act on nothing that trades: no audit entry, and a switch of their own.
type Pages struct {
	Runs     *Runs
	Requests *Requests
	On       bool // admin.backtests_enabled
	Desk     *operator.Desk
	Editor   *editor.Editor
	Config   *config.Config // as the console started with it
	// Live are the indices a signal rule is live on.
	Live func() []string
	// Bars are the minutes of an asset on a day, which a trade is looked into with.
	Bars autopsy.Bars

	// Exports are the days written for a research machine, nil while nothing writes them.
	Exports Exports
	// Challenged is LuxAlgo's answer to a run set against funded challenges, whose refusals are said as they are; nil
	// while LuxAlgo's tools are switched off.
	Challenged func(ctx context.Context, arguments *pyjson.Object) (any, error)
	// Indicator is a day of a run with the script that made its signals, its inputs and the bars it ran on. Its page is
	// not there without it.
	Indicator func(ctx context.Context, run string, day pytime.Date) (any, error)
}

// Exports writes each finished day for a research machine.
type Exports interface {
	Status() (*pyjson.Object, error)
	// Update switches it, or changes how many days are kept: what is nil stays as it is.
	Update(enabled *bool, keepDays *int64) (*pyjson.Object, error)
}

// Switched lets a request through while the backtests are switched on.
func Switched(on bool) web.Guard {
	return func(*http.Request) error {
		if !on {
			return web.Refuse(http.StatusForbidden, "Backtests are disabled in the configuration")
		}
		return nil
	}
}

func (p *Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(Switched(p.On))
	open.Get("/api/backtests/options", p.options)
	open.Get("/api/backtests/coverage", p.coverage)
	open.Get("/api/backtests/execution", p.execution)
	open.Get("/api/backtests", p.list)
	open.Post("/api/backtests", p.create, http.StatusAccepted)
	open.Post("/api/backtests/remove", p.removeSeveral)
	open.Post("/api/backtests/favourites", p.setFavourites)
	open.Delete("/api/backtests/former", p.removeFormer)
	exported := open.Behind(p.exports)
	exported.Get("/api/backtests/research", p.exported)
	exported.Put("/api/backtests/research", p.export)
	open.Get("/api/backtests/turbo-model", p.turboModel)
	open.Post("/api/backtests/turbo-model", p.measureTurbos, http.StatusAccepted)
	open.Get("/api/backtests/remake", p.remakePreview)
	open.Post("/api/backtests/remake", p.remake, http.StatusAccepted)
	open.Delete("/api/backtests/remake", p.stopRemaking)

	open.Get("/api/backtests/{run_id}", p.run)
	open.Patch("/api/backtests/{run_id}", p.change)
	open.Post("/api/backtests/{run_id}/cancel", p.cancel)
	open.Delete("/api/backtests/{run_id}", p.remove, http.StatusNoContent)
	open.Get("/api/backtests/{run_id}/days", p.days)
	open.Get("/api/backtests/{run_id}/signals", p.signals)
	open.Get("/api/backtests/{run_id}/trades", p.trades)
	if p.Indicator != nil {
		open.Get("/api/backtests/{run_id}/days/{day}/indicator", p.indicator)
	}
	open.Get("/api/backtests/{run_id}/breakdowns", p.breakdowns)
	open.Get("/api/backtests/{run_id}/edge", orEmpty(p.Runs.Edge))
	open.Get("/api/backtests/{run_id}/reconciliation", orEmpty(p.Runs.Reconciliation))
	open.Get("/api/backtests/{run_id}/baseline", orEmpty(p.Runs.Baseline))
	open.Get("/api/backtests/{run_id}/sweep", p.sweep)
	open.Get("/api/backtests/{run_id}/autopsy", p.autopsy)
	open.Post("/api/backtests/{run_id}/caps-off", p.withoutCaps, http.StatusAccepted)
	open.Get("/api/backtests/{run_id}/decomposition", p.decomposition)
	open.Post("/api/backtests/{run_id}/reference", p.reference)
	open.Post("/api/backtests/{run_id}/stress", p.stress, http.StatusAccepted)
	open.Get("/api/backtests/{run_id}/propfirms", p.propfirms)
	open.Get("/api/backtests/{run_id}/projection", p.projection)
	open.Post("/api/backtests/{run_id}/propfirms", p.challenge)
	open.Post("/api/backtests/{run_id}/model-check", p.modelCheck, http.StatusAccepted)
	open.Post("/api/backtests/{run_id}/cells/{cell}/run", p.runCell, http.StatusAccepted)

	open.Get("/api/backtests/{run_id}/to-live", p.toLive)
	editing := doors.Editing.Behind(Switched(p.On))
	editing.Post("/api/backtests/{run_id}/to-live/preview", p.previewLive)
	editing.Post("/api/backtests/{run_id}/to-live/apply", p.applyLive)
}

type nothing struct{}

// ── what there is to ask for, and asking ──

func (p *Pages) options(r *http.Request, _ *nothing) (any, error) {
	balance, err := p.Requests.Balance(r.Context())
	if err != nil {
		return nil, err
	}
	return p.Runs.Offered(balance)
}

func (p *Pages) coverage(r *http.Request, in *struct {
	From   pytime.Date `query:"from"`
	To     pytime.Date `query:"to"`
	Indice string      `query:"indice" default:"us100" max_length:"32"`
	Asset  *string     `query:"asset" max_length:"80"`
	Source string      `query:"source" default:"pine"`
	Rule   *string     `query:"rule" pattern:"^[0-9a-f]{12}$"`
},
) (any, error) {
	return p.Requests.Coverage(r.Context(), Period{
		First: in.From, Last: in.To, Indice: in.Indice, Asset: given(in.Asset), Source: in.Source, Rule: given(in.Rule),
	})
}

// given is a text that need not be there, "" without it.
func given(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func (p *Pages) execution(r *http.Request, in *struct {
	From *pytime.Date `query:"from"`
	To   *pytime.Date `query:"to"`
},
) (any, error) {
	return p.Requests.Execution(r.Context(), in.From, in.To)
}

// list gives the runs, the newest first, or those that ran a Pine script, whichever its version.
func (p *Pages) list(_ *http.Request, in *struct {
	Script *string `query:"script" pattern:"^[0-9a-f]{12}$"`
},
) (any, error) {
	runs := p.Runs.List(Filter{Script: given(in.Script)}, 0, MostListed)
	return pyjson.Obj("items", runs, "storage", p.Runs.Storage(), "remaking", p.Runs.Remaking()), nil
}

func (p *Pages) create(r *http.Request, in *struct {
	Body *pyjson.Object `body:"json"`
},
) (any, error) {
	return p.Requests.Ask(r.Context(), in.Body, By{})
}

func (p *Pages) removeSeveral(_ *http.Request, in *struct {
	Body struct {
		IDs []string `json:"ids" max_length:"200"`
	} `body:"json"`
},
) (any, error) {
	removed, left, err := p.Runs.DeleteAll(in.Body.IDs)
	return pyjson.Obj("removed", removed, "kept", objects(left)), err
}

func (p *Pages) setFavourites(_ *http.Request, in *struct {
	Body struct {
		IDs       []string `json:"ids" max_length:"200"`
		Favourite bool     `json:"favourite"`
	} `body:"json"`
},
) (any, error) {
	changed, left, err := p.Runs.SetFavourites(in.Body.IDs, in.Body.Favourite)
	return pyjson.Obj("changed", changed, "kept", objects(left)), err
}

func (p *Pages) removeFormer(*http.Request, *nothing) (any, error) {
	return pyjson.Obj("removed", p.Runs.DeleteFormer()), nil
}

func (p *Pages) exports(*http.Request) error {
	if p.Exports == nil {
		return web.Refuse(http.StatusServiceUnavailable, "The research files are not available")
	}
	return nil
}

func (p *Pages) exported(*http.Request, *nothing) (any, error) { return p.Exports.Status() }

func (p *Pages) export(_ *http.Request, in *struct {
	Body struct {
		Enabled  *bool  `json:"enabled"`
		KeepDays *int64 `json:"keep_days"`
	} `body:"json"`
},
) (any, error) {
	return p.Exports.Update(in.Body.Enabled, in.Body.KeepDays)
}

func (p *Pages) turboModel(*http.Request, *nothing) (any, error) { return p.Runs.TurboModel(), nil }

func (p *Pages) measureTurbos(_ *http.Request, in *struct {
	Body struct {
		From pytime.Date `json:"from"`
		To   pytime.Date `json:"to"`
	} `body:"json"`
},
) (any, error) {
	return p.Runs.MeasureTurbos(in.Body.From, in.Body.To)
}

func (p *Pages) remakePreview(*http.Request, *nothing) (any, error) {
	return p.Runs.RemakePreview(), nil
}

// remake has runs made again on today's code, those named or every stale one: one at a time, once nothing else waits.
func (p *Pages) remake(_ *http.Request, in *struct {
	Body struct {
		Runs  *[]string `json:"runs" max_length:"200"`
		Stale bool      `json:"stale" default:"false"`
	} `body:"json"`
},
) (any, error) {
	var chosen []string
	switch {
	case in.Body.Stale:
		chosen = p.Runs.Stale()
	case in.Body.Runs == nil || len(*in.Body.Runs) == 0:
		return nil, refuse.Invalidf("Name the backtests to make again, or ask for every one made with older code")
	default:
		var err error
		if chosen, err = p.Runs.CheckRemakes(*in.Body.Runs); err != nil {
			return nil, err
		}
	}
	remaking, err := p.Runs.Remake(chosen)
	return pyjson.Obj("remaking", remaking), err
}

func (p *Pages) stopRemaking(*http.Request, *nothing) (any, error) {
	remaking, err := p.Runs.StopRemaking()
	return pyjson.Obj("remaking", remaking), err
}

// ── a run ──

type aRun struct {
	Run string `path:"run_id"`
}

// run is one, whole. The nightly run of a configuration, once the next one replaced it, says which configuration it was.
func (p *Pages) run(_ *http.Request, in *aRun) (any, error) {
	found, err := p.Runs.Get(in.Run)
	if refuse.Is(err, refuse.NotFound) && runID.MatchString(in.Run) {
		if replaced := p.Runs.Configurations.Replaced(in.Run); replaced != nil {
			return nil, web.Refuse(http.StatusNotFound, err.Error()).With("replaced", replaced)
		}
	}
	return found, err
}

func (p *Pages) change(_ *http.Request, in *struct {
	aRun

	Body struct {
		Name      *string   `json:"name"`
		Tags      *[]string `json:"tags"`
		Favourite *bool     `json:"favourite"`
	} `body:"json"`
},
) (any, error) {
	changes := Changes{Name: in.Body.Name, Favourite: in.Body.Favourite}
	if in.Body.Tags != nil {
		changes.Tags = *in.Body.Tags
	}
	return p.Runs.Update(in.Run, changes)
}

func (p *Pages) cancel(_ *http.Request, in *aRun) (any, error) { return p.Runs.Cancel(in.Run) }

func (p *Pages) remove(_ *http.Request, in *aRun) (any, error) { return nil, p.Runs.Delete(in.Run) }

func items(rows []*pyjson.Object, err error) (any, error) { return pyjson.Obj("items", rows), err }

func (p *Pages) days(_ *http.Request, in *aRun) (any, error) { return items(p.Runs.Days(in.Run)) }

// fates are what became of a signal in a run.
var fates = []string{"executed", "refused", "failed", "unpriced", "closed", "ignored", "not_a_signal"}

func (p *Pages) signals(_ *http.Request, in *struct {
	aRun

	Day  *pytime.Date `query:"day"`
	Fate *string      `query:"fate"`
},
) (any, error) {
	if in.Fate != nil && !slices.Contains(fates, *in.Fate) {
		return nil, refuse.Invalidf("A signal's fate is one of %s", strings.Join(fates, ", "))
	}
	rows, err := p.Runs.Signals(in.Run)
	return items(rowsWith(rowsWith(rows, "day", ofDay(in.Day)), "fate", given(in.Fate)), err)
}

func (p *Pages) trades(_ *http.Request, in *struct {
	aRun

	Day *pytime.Date `query:"day"`
},
) (any, error) {
	rows, err := p.Runs.Trades(in.Run)
	return items(rowsWith(rows, "day", ofDay(in.Day)), err)
}

func (p *Pages) indicator(r *http.Request, in *struct {
	aRun

	Day pytime.Date `path:"day"`
},
) (any, error) {
	return p.Indicator(r.Context(), in.Run, in.Day)
}

func (p *Pages) breakdowns(_ *http.Request, in *aRun) (any, error) { return p.Runs.Breakdowns(in.Run) }

// orEmpty answers what a run may have beside its results, an empty object without it.
func orEmpty(read func(id string) (any, error)) web.Handler[aRun] {
	return func(_ *http.Request, in *aRun) (any, error) {
		found, err := read(in.Run)
		if err == nil && !pyjson.Truthy(found) {
			found = &pyjson.Object{}
		}
		return found, err
	}
}

// sweep gives the combinations of a sweep, with the plateau each stands on and the pick that is robust.
func (p *Pages) sweep(_ *http.Request, in *aRun) (any, error) {
	found, err := p.Runs.Sweep(in.Run)
	if err != nil {
		return nil, err
	}
	run, err := p.Runs.Get(in.Run)
	if err != nil {
		return nil, err
	}
	return found.Clone().Set("plateau", orNothing(verdict.PlateauOf(found, run.In("summary").Get("walk_forward")))), nil
}

func (p *Pages) autopsy(r *http.Request, in *aRun) (any, error) {
	return p.Runs.Autopsy(r.Context(), in.Run, p.Bars)
}

func (p *Pages) withoutCaps(_ *http.Request, in *aRun) (any, error) {
	return p.Runs.WithoutCaps(in.Run, By{})
}

func (p *Pages) decomposition(_ *http.Request, in *aRun) (any, error) {
	found, err := p.Runs.Decomposition(in.Run)
	return pyjson.Obj("decomposition", orNothing(found), "making", orNull(p.Runs.TwinUnderWay(in.Run))), err
}

func (p *Pages) reference(_ *http.Request, in *aRun) (any, error) { return p.Runs.SetReference(in.Run) }

func (p *Pages) stress(_ *http.Request, in *struct {
	aRun

	Kind string `query:"kind" default:"fills"`
},
) (any, error) {
	return p.Runs.Stress(in.Run, in.Kind, By{})
}

func (p *Pages) modelCheck(_ *http.Request, in *aRun) (any, error) {
	return p.Runs.ModelCheck(in.Run, By{})
}

func (p *Pages) runCell(_ *http.Request, in *struct {
	aRun

	Cell int64 `path:"cell"`
},
) (any, error) {
	return p.Runs.RunCell(in.Run, int(in.Cell), By{})
}

// results are a run's trades and days, and the settings it was made with.
func (p *Pages) results(id string) (trades, days []*pyjson.Object, settings *pyjson.Object, err error) {
	if trades, err = p.Runs.Trades(id); err != nil {
		return nil, nil, nil, err
	}
	if days, err = p.Runs.Days(id); err != nil {
		return nil, nil, nil, err
	}
	settings, err = p.Runs.SettingsOf(id)
	return trades, days, settings, err
}

// projection is what a run would make at its own pace over the trading days to come.
func (p *Pages) projection(_ *http.Request, in *aRun) (any, error) {
	run, err := p.Runs.Get(in.Run)
	if err != nil {
		return nil, err
	}
	if why := projection.Check(run); why != "" {
		return projection.Refused(in.Run, why), nil
	}
	trades, days, settings, err := p.results(in.Run)
	if err != nil {
		return nil, err
	}
	rules, _ := p.Config.Value("trade.rules").([]any)
	return projection.Project(projection.Input{
		Run: run, Days: days, Trades: trades, Settings: settings,
		Signals: func() ([]*pyjson.Object, error) { return p.Runs.Signals(in.Run) },
		Rules:   rules, Zone: p.Requests.Zone.String(), Now: p.Runs.Now(), Calendar: market.Days(),
	})
}

// ── a run set against funded challenges ──

func (p *Pages) figures(id string) (*propfirm.Figures, error) {
	trades, days, settings, err := p.results(id)
	if err != nil {
		return nil, err
	}
	return propfirm.Of(trades, days, settings)
}

// propfirms gives the last check of a run, and its figures as they would be sent, or why there are none.
func (p *Pages) propfirms(_ *http.Request, in *aRun) (any, error) {
	kept, err := p.Runs.Kept(in.Run, propfirm.File)
	if err != nil {
		return nil, err
	}
	found, err := p.figures(in.Run)
	if refuse.Is(err, refuse.Invalid) {
		return pyjson.Obj("kept", kept, "figures", nil, "refused", err.Error()), nil
	}
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("kept", kept, "figures", found.Object(), "refused", nil), nil
}

// challenge has LuxAlgo's simulator say which funded challenges a run would pass. Its trades as multiples of what each
// risked leave, how many it made a day and the risk asked: nothing else.
func (p *Pages) challenge(r *http.Request, in *struct {
	aRun

	Body struct {
		Risk    float64  `json:"risk_percent" default:"0.5" ge:"0.1" le:"5.0"`
		Product string   `json:"product_type" default:"futures" pattern:"^(futures|cfd)$"`
		Least   *float64 `json:"account_min" ge:"1000" le:"1000000"`
		Most    *float64 `json:"account_max" ge:"1000" le:"1000000"`
	} `body:"json"`
},
) (any, error) {
	if p.Challenged == nil {
		return nil, refuse.NotPossiblef("LuxAlgo's tools are switched off (admin.luxalgo_enabled)")
	}
	found, err := p.figures(in.Run)
	if err != nil {
		return nil, err
	}
	arguments, err := found.Request(in.Body.Risk, in.Body.Product, in.Body.Least, in.Body.Most)
	if err != nil {
		return nil, err
	}
	answer, err := p.Challenged(r.Context(), arguments)
	if err != nil {
		return nil, err
	}
	kept := found.Kept(p.Runs.Now(), arguments, answer)
	return kept, p.Runs.Keep(in.Run, propfirm.File, kept)
}
