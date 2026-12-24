package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/shadow"
)

// replay proves the Capital.com feed: a day's quote files made into bars again, beside the database's. It only reads,
// and opens nothing of Capital.com's.
func replay(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("replay", flag.ContinueOnError)
	day := flags.String("day", time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), "the day, of UTC")
	if err := flags.Parse(args); err != nil {
		return err
	}
	on, err := time.Parse(time.DateOnly, *day)
	if err != nil {
		return errors.New("--day is a day, as 2027-01-14")
	}
	path, dsn := os.Getenv("WATA_CONFIG_PATH"), os.Getenv(shadow.DSNVariable)
	if path == "" || dsn == "" {
		return errors.New("WATA_CONFIG_PATH and " + shadow.DSNVariable + " must be set")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c, err := config.Parse(content)
	if err != nil {
		return err
	}
	settings, err := capital.ReadSettings(c)
	if err != nil {
		return err
	}
	db, err := postgres.Open(dsn, postgres.Options{
		Max: 1, Settings: map[string]string{"search_path": "public", "default_transaction_read_only": "on"},
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer db.Close()
	return shadow.Replay(ctx, out, db, settings.Folder, on)
}
