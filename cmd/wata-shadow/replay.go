package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	pinereplay "github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/shadow"
)

// replay proves the Capital.com feed: a day's quote files made into bars again, beside the database's. It only reads,
// and opens nothing of Capital.com's.
func replay(ctx context.Context, args []string, out io.Writer) error {
	on, err := dayOf("replay", args)
	if err != nil {
		return err
	}
	c, db, err := looking()
	if err != nil {
		return err
	}
	defer db.Close()
	settings, err := capital.ReadSettings(c)
	if err != nil {
		return err
	}
	return shadow.Replay(ctx, out, db, settings.Folder, on)
}

// dayOf is the day asked, yesterday unless one is.
func dayOf(command string, args []string) (time.Time, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	day := flags.String("day", time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), "the day, of UTC")
	if err := flags.Parse(args); err != nil {
		return time.Time{}, err
	}
	on, err := time.Parse(time.DateOnly, *day)
	if err != nil {
		return time.Time{}, errors.New("--day is a day, as 2027-01-14")
	}
	return on, nil
}

// looking is the live configuration and its database, through a connection that cannot write.
func looking() (*config.Config, *postgres.DB, error) {
	path, dsn := os.Getenv("WATA_CONFIG_PATH"), os.Getenv(shadow.DSNVariable)
	if path == "" || dsn == "" {
		return nil, nil, errors.New("WATA_CONFIG_PATH and " + shadow.DSNVariable + " must be set")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	c, err := config.Parse(content)
	if err != nil {
		return nil, nil, err
	}
	db, err := postgres.Open(dsn, postgres.Options{
		Max: 1, Settings: map[string]string{"search_path": "public", "default_transaction_read_only": "on"},
	}, slog.New(slog.DiscardHandler))
	return c, db, err
}

// afterClose works a finished day through the engine's rules. It reads, and writes nothing anywhere.
func afterClose(ctx context.Context, args []string, out io.Writer) error {
	on, err := dayOf("run ta_engine --after-close", args)
	if err != nil {
		return err
	}
	if pytime.Now().Before(on.AddDate(0, 0, 1)) {
		return errors.New("the day is not over (it is a day of UTC)")
	}
	c, db, err := looking()
	if err != nil {
		return err
	}
	defer db.Close()
	engine, err := pine.ReadEngineSettings(c)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return shadow.AfterClose(ctx, out, db, &pinereplay.Place{
		Scripts: pine.NewScripts(rulesFolder()), Engine: engine, Node: pine.Node, Log: log,
		Runner: filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs"),
		Prices: func(string) (*history.Assets, error) { return history.NewAssets(nil, db, nil), nil },
	}, on)
}
