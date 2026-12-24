package recorder

import (
	"context"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// What the recorder asks of each of those it reaches.
type (
	Saxo   = details
	Turbos = search
	Rows   = tables
)

// Given is all that the recorder reaches, for a program that runs it beside the live one and gives it others: a Saxo
// within its share of requests, tables of its own, an operator that hears nothing.
type Given struct {
	Saxo    Saxo
	Account saxo.Account
	Turbos  Turbos
	Rows    Rows
	Say     func(ctx context.Context, text string) error
	// Stream is how prices are followed, without how often and what is done with them.
	Stream stream.Options
}

// Serve records over what it is given until ctx ends. It logs in nowhere and makes no table.
func Serve(ctx context.Context, c *config.Config, settings *history.Recorder, g Given, log *logging.Log) error {
	return serve(ctx, c, settings, g, log, logging.Named(log.Logger, "__main__"), func() {})
}
