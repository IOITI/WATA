package main

import (
	"context"
	"errors"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/recorder"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/shadow"
)

// runRecorder records what the live recorder does, on a stream of its own, into tables of its own.
func runRecorder(ctx context.Context, b *shadow.Beside) error {
	settings, err := history.RecorderFrom(b.Config)
	if err != nil {
		return err
	}
	if !settings.On {
		return errors.New("the price recorder is switched off: there is nothing to compare with")
	}
	settings.MonthsKept = 0 // nothing is dropped: a partition's name is looked for in every schema
	e, account, environment, _, _, err := exchange(ctx, b)
	if err != nil {
		return err
	}
	defer e.Close()
	return recorder.Serve(ctx, b.Config, settings, recorder.Given{
		Saxo: e, Account: account, Turbos: finder.New(b.Config, e, account, b.Log.Logger), Rows: b.Own, Say: b.Say,
		Stream: stream.Configured(b.Config, e, environment, account, b.Log.Logger),
	}, b.Log)
}
