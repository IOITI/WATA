package paper

import (
	"context"
	"errors"
	"net/http"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/livecheck"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/turbo"
)

// Pages are those of the days on paper. They come before a run's own, whose addresses they would be taken for.
type Pages struct {
	*Trading

	On bool // admin.backtests_enabled
}

func (p *Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(backtests.Switched(p.On))
	open.Get("/api/backtests/paper", p.all)
	open.Post("/api/backtests/paper/{owner}/report", p.report, http.StatusAccepted)
	open.Get("/api/backtests/paper/live", p.live)
}

type nothing struct{}

func (p *Pages) all(*http.Request, *nothing) (any, error) { return p.Runs.Paper(true), nil }

func (p *Pages) report(r *http.Request, in *struct {
	Owner string `path:"owner" pattern:"^([0-9a-f]{12}|live)$"`
},
) (any, error) {
	if err := p.AskReport(r.Context(), in.Owner); err != nil {
		return nil, err
	}
	return p.Runs.Paper(true), nil
}

// live gives each day of the signals WATA received beside its real one, with the run that Edge Watch judges them against
// and their report.
func (p *Pages) live(r *http.Request, _ *nothing) (any, error) {
	days, err := p.LiveDays(r.Context())
	if err != nil {
		return nil, err
	}
	live := p.Runs.Paper(true).In("live")
	return pyjson.Obj("days", days, "reference", live.Get("reference"), "report", live.Get("report"),
		"next_report", live.Get("next_report")), nil
}

// LiveDays are the days on paper of the signals WATA received, the newest first, each beside what WATA really made that
// day: without it while the database is down.
func (t *Trading) LiveDays(ctx context.Context) ([]*pyjson.Object, error) {
	today, _, err := t.today()
	if err != nil {
		return nil, err
	}
	paper := t.Runs.Paper(false).In("live").Objects("days")
	made, err := t.Book.Performance(ctx, book.Days{From: new(today.Add(-keptDays))})
	if err != nil && !postgres.Failed(err) {
		return nil, err
	}
	real, onAccount := map[string]float64{}, map[string]float64{}
	if err == nil {
		sized := map[string]bool{}
		for _, one := range paper {
			sized[one.Text("day")] = one.Get(backtests.OnTheAccount) == true
		}
		for _, day := range made.Days {
			if day.Figures.Trades == 0 {
				continue
			}
			name := day.Day.String()
			real[name] = day.Percent
			if !sized[name] {
				continue
			}
			// What the day's trades made, over what the account held that morning.
			if before, known, err := t.Book.BalanceBefore(ctx, day.Day); err == nil && known && before > 0 {
				onAccount[name] = pynum.Round(day.Figures.Euros.Float()/before*100, 2)
			}
		}
	}
	return livecheck.LiveDays(paper, real, onAccount), nil
}

// IndexAsset is the index that an indice's days are drawn on: as the Capital.com feed records it, the one the signal rules
// run on, and Dukascopy's history while the feed is off.
func IndexAsset(config *pyjson.Object, indice string) *pyjson.Object {
	feed := config.In("trade").In("config").In("capital_feed")
	if epic := turbo.IndexEpic(feed, indice); epic != "" {
		return pyjson.Obj("provider", "capital", "key", epic)
	}
	return pyjson.Obj("provider", "dukascopy", "key", indice)
}

// refusedRule makes what is wrong with a rule the request's: that there is none of that name, or that it cannot be read.
func refusedRule(err error) error {
	switch {
	case errors.Is(err, pine.ErrNotFound):
		return &refuse.Error{Kind: refuse.NotFound, Said: err.Error(), Cause: err}
	case errors.Is(err, pine.ErrInvalid):
		return &refuse.Error{Kind: refuse.Invalid, Said: err.Error(), Cause: err}
	}
	return err
}
