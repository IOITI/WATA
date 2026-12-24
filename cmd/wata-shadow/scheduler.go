package main

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/scheduler"
	"github.com/IOITI/wata/internal/shadow"
)

// runScheduler does the scheduler's jobs at their hours into nothing, and compares the lines it then writes with the
// live one's.
func runScheduler(ctx context.Context, b *shadow.Beside) error {
	of := func(logs string) string { return filepath.Join(logs, b.Role.Log, b.Role.Log+".log") }
	sends := &shadow.Sends{Live: of(b.LiveLogs), Shadow: of(b.Config.Text("logging.persistant.log_path", ".")), Compared: b.Compared}
	following, done := context.WithCancel(context.WithoutCancel(ctx))
	var comparing sync.WaitGroup
	comparing.Go(func() { sends.Run(following) })
	defer comparing.Wait()
	defer done()
	return scheduler.Serve(ctx, b.Config, scheduler.Given{
		Token: func() (string, error) { return "kept", nil },
		Post:  func(context.Context, *pyjson.Object, string) error { return nil },
		Put:   func(context.Context, rabbit.Queue, []byte) error { return nil },
	}, b.Log)
}
