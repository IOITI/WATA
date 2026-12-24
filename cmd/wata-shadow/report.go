package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/shadow"
)

// report prints where the shadows and the live services differed on a day. It only reads.
func report(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	day := flags.String("day", time.Now().UTC().Format(time.DateOnly), "the day, of UTC")
	role := flags.String("role", "", "one role alone")
	if err := flags.Parse(args); err != nil {
		return err
	}
	on, err := time.Parse(time.DateOnly, *day)
	if err != nil {
		return errors.New("--day is a day, as 2027-01-14")
	}
	dsn := os.Getenv(shadow.DSNVariable)
	if dsn == "" {
		return errors.New(shadow.DSNVariable + " must be set")
	}
	db, err := postgres.Open(dsn, postgres.Options{
		Max: 1, Settings: map[string]string{"search_path": "shadow,public", "default_transaction_read_only": "on"},
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer db.Close()
	return shadow.Report(ctx, out, db, on, *role)
}
