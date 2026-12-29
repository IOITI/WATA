package twins

import (
	"net/http"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
)

// Pages are those of a run with and without a rule of its own. They act on nothing that trades, as the backtests'.
type Pages struct {
	Twins *Service
	On    bool // admin.backtests_enabled
}

// Routes are its addresses.
func (p Pages) Routes(doors operator.Doors) {
	open := doors.SignedIn.Behind(backtests.Switched(p.On))
	open.Get("/api/backtests/{run_id}/twins", p.around)
	open.Post("/api/backtests/{run_id}/twins", p.ask, http.StatusAccepted)
	open.Get("/api/backtests/{run_id}/twins/{twin_id}", p.beside)
}

type aRun struct {
	Run string `path:"run_id"`
}

func (p Pages) around(_ *http.Request, in *aRun) (any, error) { return p.Twins.Around(in.Run) }

func (p Pages) ask(_ *http.Request, in *struct {
	aRun

	Body struct {
		Rule       string         `json:"rule" max_length:"20"`
		Changes    *pyjson.Object `json:"changes"`
		Experiment *string        `json:"experiment" max_length:"80"`
	} `body:"json"`
},
) (any, error) {
	experiment := ""
	if in.Body.Experiment != nil {
		experiment = *in.Body.Experiment
	}
	return p.Twins.Ask(in.Run, backtests.OwnRule(in.Body.Rule), in.Body.Changes, experiment)
}

func (p Pages) beside(_ *http.Request, in *struct {
	aRun

	Twin string `path:"twin_id"`
},
) (any, error) {
	return p.Twins.Beside(in.Run, in.Twin)
}
