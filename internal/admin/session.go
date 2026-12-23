package admin

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
)

// session is the operator's, and what every page asks first: what they may do, and what waits for them.
type session struct {
	*Settings

	desk    *operator.Desk
	version string
	started time.Time
	// restarts are the services that run without a change saved since they started, by their ids and names; known is false
	// while the control service cannot say when each did.
	restarts func(ctx context.Context) (services []*pyjson.Object, known bool)
	// release is the newest one installed, with the containers that wait for it; nil without it.
	release func() *pyjson.Object
}

// session puts it together.
func (c *console) session() {
	c.operator = &session{Settings: c.Settings, desk: c.desk, version: c.version, started: time.Now()}
	c.add(c.operator)
}

func (s *session) Routes(doors operator.Doors) {
	doors.Open.Post("/api/session", s.desk.SignIn)
	doors.SignedIn.Get("/api/session", s.info)
	doors.SignedIn.Delete("/api/session", s.desk.SignOut)
}

func (s *session) info(r *http.Request, _ *struct{}) (any, error) {
	var restarts, release any
	needed, known := []*pyjson.Object(nil), false
	if s.restarts != nil {
		needed, known = s.restarts(r.Context())
	}
	required := len(needed) > 0
	if known {
		restarts = append([]*pyjson.Object{}, needed...)
	} else {
		required = s.changedSince()
	}
	if s.release != nil {
		if newest := s.release(); newest != nil {
			release = newest
		}
	}
	return pyjson.Obj(
		"authenticated", true,
		"version", s.version,
		"timezone", s.Zone.String(),
		"actions_enabled", s.ActionsOn,
		"config_edit_enabled", s.EditingOn,
		"backtests_enabled", s.BacktestsOn, // the downloads of prices are switched with them
		"totp_enabled", s.desk.Credentials.SecondFactor(),
		"restart_required", required,
		"restart_services", restarts,
		"release", release,
	), nil
}

// changedSince says whether the configuration was saved since the console started, whose own start stands for the other
// services': they all start together.
func (s *session) changedSince() bool {
	about, err := os.Stat(s.ConfigPath)
	return err == nil && about.ModTime().After(s.started)
}
