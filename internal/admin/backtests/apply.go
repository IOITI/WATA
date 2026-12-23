package backtests

import (
	"fmt"
	"net/http"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/tolive"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// A run's settings applied to WATA: what differs from them now, then the page of the configuration's own preview and save.

// nameInJournal is how much of a run's name the journal of config.json's changes keeps.
const nameInJournal = 80

// applied is a run beside config.json as its page gives it, and what differs between the two.
type applied struct {
	run, config, live *pyjson.Object
	revision          string
	differ            tolive.Differences
}

func (p *Pages) beside(id string) (*applied, error) {
	run, err := p.Runs.ToLive(id)
	if err != nil {
		return nil, err
	}
	loaded, err := p.Editor.Load()
	if err != nil {
		return nil, err
	}
	is := &applied{run: run, config: loaded.In("config"), revision: loaded.Text("revision")}
	now := settings.Live(is.config, nil)
	is.live = now.Object()
	is.differ = tolive.Compare(run.In("settings"), is.config, is.live)
	return is, nil
}

// with is config.json with the settings chosen among those that differ.
func (a *applied) with(chosen []string) (*pyjson.Object, error) {
	return tolive.Apply(a.run.In("settings"), a.config, a.live, chosen)
}

// toLive says setting by setting what differs, which may be read while config.json may not be changed.
func (p *Pages) toLive(_ *http.Request, in *aRun) (any, error) {
	is, err := p.beside(in.Run)
	if err != nil {
		return nil, err
	}
	run := pyjson.Obj("id", is.run.Get("id"), "name", is.run.Get("name"))
	return merged(pyjson.Obj("run", run, "revision", is.revision), is.differ.Object()), nil
}

// chosen are the settings of a run to apply, by name, and the revision of config.json that was reviewed.
type chosen struct {
	Settings []string `json:"settings" min_length:"1" max_length:"80"`
	Revision *string  `json:"revision" max_length:"128"`
}

func (p *Pages) previewLive(_ *http.Request, in *struct {
	aRun

	Body chosen `body:"json"`
},
) (any, error) {
	is, err := p.beside(in.Run)
	if err != nil {
		return nil, err
	}
	changed, err := is.with(in.Body.Settings)
	if err != nil {
		return nil, err
	}
	preview, err := p.Editor.Preview(changed, p.Live())
	if err != nil {
		return nil, err
	}
	return merged(pyjson.Obj("revision", is.revision), preview), nil
}

func (p *Pages) applyLive(r *http.Request, in *struct {
	aRun

	Body chosen `body:"json"`
},
) (any, error) {
	revision := given(in.Body.Revision)
	if revision == "" {
		return nil, refuse.Invalidf("The revision of config.json that was reviewed is needed")
	}
	is, err := p.beside(in.Run)
	if err != nil {
		return nil, err
	}
	changed, err := is.with(in.Body.Settings)
	if err != nil {
		return nil, err
	}
	name := pytext.Repr(pytext.Head(is.run.Text("name"), nameInJournal))
	saved, err := p.Editor.Save(changed, revision, p.Desk.Address(r), "saved from the backtest "+name)
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "configuration saved", fmt.Sprintf("From the backtest %s (%s): %s. %s Previous version kept as %s.",
		name, in.Run, tolive.Said(is.differ.Rows, in.Body.Settings), saved.Said(), saved.Backup))
	return saved.Object().Set("restart_required", len(saved.Impact.Services) > 0), nil
}
