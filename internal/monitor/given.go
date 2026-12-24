package monitor

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// Beat writes one heartbeat of the monitor down (postgres.DB's Beat).
type Beat = func(ctx context.Context, service string, started time.Time, version string, figures *pyjson.Object) error

// Rows are the tables the monitor reads and writes (postgres.DB).
type Rows = rows

// Given is all that the monitor reaches, for a program that runs it beside the live one and gives it others: a Saxo whose
// orders go nowhere, an operator that hears nothing, and no queue of operations, whose messages are the live one's.
type Given struct {
	Saxo        broker.Saxo
	Account     saxo.Account
	Stream      stream.Client // Saxo's, for the stream of prices and positions
	Environment saxo.Environment
	Rows        Rows
	// Say sends a message to the operator.
	Say   func(ctx context.Context, text string) error
	Index rabbit.Server // where the index's quotes are followed, in a queue of its own
	Beat  Beat
}

// Serve is Run over what it is given. It logs in nowhere, makes no table, takes no message of a queue and pings nobody.
func Serve(ctx context.Context, c *config.Config, version string, g Given, log *logging.Log) error {
	settings, err := settingsOf(c)
	if err != nil {
		return err
	}
	return serve(ctx, c, version, reached{
		outside: outside{saxo: g.Saxo, account: g.Account, rows: g.Rows, say: g.Say},
		client:  g.Stream, environment: g.Environment, index: g.Index, beat: g.Beat,
	}, settings, log)
}
