package barsizes

import (
	"net/http"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
)

// Pages are those of a run's other bar sizes. They act on nothing that trades, as the backtests'.
type Pages struct {
	Sizes *Sizes
	On    bool // admin.backtests_enabled
}

// Routes are its addresses.
func (p Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(backtests.Switched(p.On))
	open.Get("/api/backtests/{run_id}/sizes", p.family)
	open.Post("/api/backtests/{run_id}/sizes", p.ask, http.StatusAccepted)
	open.Get("/api/backtests/{run_id}/sizes/offer", p.offer)
}

type aRun struct {
	Run string `path:"run_id"`
}

func (p Pages) family(r *http.Request, in *aRun) (any, error) {
	return p.Sizes.Family(r.Context(), in.Run)
}

func (p Pages) ask(r *http.Request, in *struct {
	aRun

	Body struct {
		Sizes      []string `json:"sizes" max_length:"5"`
		Experiment *string  `json:"experiment" max_length:"80"`
	} `body:"json"`
},
) (any, error) {
	experiment := ""
	if in.Body.Experiment != nil {
		experiment = *in.Body.Experiment
	}
	made, err := p.Sizes.AskAsOperator(r.Context(), in.Run, in.Body.Sizes, experiment)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("runs", made), nil
}

func (p Pages) offer(r *http.Request, in *struct {
	aRun

	Sizes *string `query:"sizes" max_length:"80"`
},
) (any, error) {
	var names []string
	if in.Sizes != nil && *in.Sizes != "" {
		names = strings.Split(*in.Sizes, ",")
	}
	return p.Sizes.Offer(r.Context(), in.Run, names)
}
