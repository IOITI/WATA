package watchlist

import (
	"context"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// Turbos is what finds the turbos and chooses among them: a finder.Finder.
type Turbos = turbos

// Given is all that the watchlist manager reaches, for a program that runs it beside the live one and gives it others:
// a Saxo within its share of requests.
type Given struct {
	Turbos Turbos
	// Stream is how prices are followed, without how often and what is done with them.
	Stream stream.Options
}

// Serve is Service over what it is given, answering at listen until ctx ends. It logs in nowhere.
func Serve(ctx context.Context, c *config.Config, listen string, g Given, log *logging.Log) error {
	return serve(ctx, c, listen, g, log)
}
