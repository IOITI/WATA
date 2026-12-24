package trader

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// Beat writes one heartbeat of the trader down (postgres.DB's Beat).
type Beat = func(ctx context.Context, service string, started time.Time, version string, figures *pyjson.Object) error

// Given is all that the trader reaches, for a program that runs it beside the live one and gives it others: a Saxo whose
// orders go nowhere, an operator that hears nothing.
type Given struct {
	Saxo    Saxo
	Account saxo.Account
	Login   Renewals
	Turbos  Turbos
	Rows    Rows
	// Say sends a message to the operator, Hand gives the position monitor a sale to make and says whether it was given.
	Say  func(ctx context.Context, text string) error
	Hand func(ctx context.Context, positionID, reason string) bool
	// Token is the web server's, for the polls; Beat writes the heartbeat.
	Token func() (string, error)
	Beat  Beat
}

// What the trader asks of each of those it reaches.
type (
	Saxo     = exchange
	Renewals = renewals
	Turbos   = turbos
	Rows     = rows
)

// Serve is Run over what it is given: it handles the signals until ctx ends. It logs in nowhere and makes no table.
func Serve(ctx context.Context, c *config.Config, version string, g Given, log *logging.Log) error {
	o := outside{saxo: g.Saxo, account: g.Account, login: g.Login, turbos: g.Turbos, rows: g.Rows, say: g.Say, hand: g.Hand}
	return serve(ctx, c, version, o, g.Token, g.Beat, log)
}
