package program

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	beatEvery  = 15 * time.Second
	beatWithin = 5 * time.Second
	// SilentAfter is how long after its last beat a service is taken for stopped: by the admin's health, a restart, a
	// deploy, the bot's answers.
	SilentAfter = 90 * time.Second
)

// Heartbeat is what a service says of itself on a timer, for the admin's health and for a deploy: that it is alive, and
// what it sees.
type Heartbeat struct {
	Service, Version string
	// Figures gives what it sees, from memory: nothing is waited for, and nothing stands in a trade's way.
	Figures func() *pyjson.Object
	// Write writes one beat down: Beat of a postgres.DB.
	Write func(ctx context.Context, service string, started time.Time, version string, figures *pyjson.Object) error
	Log   *slog.Logger
}

// Run beats at once, then every 15 s, until ctx ends. A beat that cannot be written is said, and the next one is tried: a
// slow or failing database only makes the figures old.
func (h Heartbeat) Run(ctx context.Context) {
	started, log := pytime.Now(), logging.Named(h.Log, "src.heartbeat")
	for {
		writing, cancel := context.WithTimeout(ctx, beatWithin)
		err := fault.Try(func() error { return h.Write(writing, h.Service, started, h.Version, h.Figures()) })
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Warn(fmt.Sprintf("Could not write the heartbeat of %s: %s", h.Service, postgres.Kind(err)))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(beatEvery):
		}
	}
}
