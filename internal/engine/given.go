package engine

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
)

// Given is what the engine reaches, for a caller that gives its own: wata-shadow, whose signals go nowhere.
type Given struct {
	DB     *postgres.DB // the feed's tables, and the engine's own, which are not made here
	Tell   func(ctx context.Context, text string) error
	Ask    func(ctx context.Context, request ask.Request) (*ask.Answer, error) // what the web server is asked
	Token  func(ctx context.Context) (string, error)
	Folder string // of the scripts and the rules, only read
}

// Serve runs the engine on what it is given until ctx ends. It refuses to when the configuration leaves it idle.
func Serve(ctx context.Context, c *config.Config, version string, g Given, log *logging.Log) error {
	settings, err := pine.ReadEngineSettings(c)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return errors.New("the TA engine is switched off (trade.config.ta_engine.enabled): there is nothing to compare")
	}
	node, there := runner.FindNode(pine.Node)
	script := filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs")
	if !there || !isFile(script) {
		return errors.New("no Node or no Pine runner in this image: nothing can run")
	}
	return serveOn(ctx, c, version, settings, node, script, reached{
		db: g.DB, tell: g.Tell, ask: g.Ask, token: g.Token, folder: g.Folder, ended: func() {},
	}, log)
}
