package scheduler

import (
	"context"
	"os"
	"path/filepath"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
)

// Given is all that the scheduler sends through, for a program that runs it beside the live one and gives it others: a
// web server and queues that take everything and pass nothing on.
type Given struct {
	Token func() (string, error)
	Post  func(ctx context.Context, signal *pyjson.Object, token string) error
	Put   func(ctx context.Context, queue rabbit.Queue, message []byte) error
}

// Serve is Run over what it is given, until ctx ends.
func Serve(ctx context.Context, c *config.Config, g Given, log *logging.Log) error {
	s, err := planned(c, log.Logger)
	if err != nil {
		return err
	}
	s.settings, s.sample = os.Getenv("WATA_CONFIG_PATH"), filepath.Join(program.Root(), diskSample)
	s.token, s.post, s.put = g.Token, g.Post, g.Put
	s.run(ctx, func() {})
	return nil
}
