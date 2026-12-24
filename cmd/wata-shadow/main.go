// Command wata-shadow runs a Go service beside its live Python one, on the same server, touching nothing: no order, no
// write in a live table, queue or folder, no word to the operator. It then says where the two differ.
//
//	wata-shadow run <trader|position_monitor|ta_engine|web_server|watchlist_manager|price_recorder|scheduler|service_control>
//	wata-shadow replay capital_feed [--day 2027-01-14]
//	wata-shadow report [--day 2027-01-14] [--role trader]
//	wata-shadow setup --print-sql
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/IOITI/wata/internal/shadow"
)

// What runs beside its live service.
var roles = map[string]struct {
	role  shadow.Role
	run   func(context.Context, *shadow.Beside) error
	reads []string // the folders of the live services it reads beside the configuration's
}{
	"trader":            {role: shadow.Trader, run: runTrader},
	"position_monitor":  {role: shadow.Monitor, run: runMonitor},
	"ta_engine":         {role: shadow.Engine, run: runEngine, reads: []string{rulesFolder()}},
	"web_server":        {role: shadow.Web, run: runWeb},
	"watchlist_manager": {role: shadow.Watchlist, run: runWatchlist},
	"price_recorder":    {role: shadow.Recorder, run: runRecorder},
	"scheduler":         {role: shadow.Scheduler, run: runScheduler},
	"service_control":   {role: shadow.Control, run: runControl},
}

const usage = "usage: wata-shadow run <trader|position_monitor|ta_engine|web_server|watchlist_manager|price_recorder|scheduler|service_control> | run ta_engine --after-close [--day YYYY-MM-DD] | replay capital_feed [--day YYYY-MM-DD] | report [--day YYYY-MM-DD] [--role <role>] | setup --print-sql"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := command(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "wata-shadow: "+err.Error())
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string) error {
	switch {
	case len(args) == 2 && args[0] == "run":
		one, known := roles[args[1]]
		if !known {
			return fmt.Errorf("no role %q runs as a shadow. %s", args[1], usage)
		}
		return run(ctx, one.role, one.run, one.reads)
	case len(args) >= 3 && args[0] == "run" && args[1] == "ta_engine" && args[2] == "--after-close":
		return afterClose(ctx, args[3:], os.Stdout)
	case len(args) >= 2 && args[0] == "replay" && args[1] == "capital_feed":
		return replay(ctx, args[2:], os.Stdout)
	case len(args) >= 1 && args[0] == "report":
		return report(ctx, args[1:], os.Stdout)
	case len(args) == 2 && args[0] == "setup" && args[1] == "--print-sql":
		shadow.Setup(os.Stdout)
		return nil
	}
	return fmt.Errorf("%s", usage)
}

func run(ctx context.Context, role shadow.Role, serve func(context.Context, *shadow.Beside) error, reads []string) error {
	b, err := shadow.Open(ctx, role, os.Getenv, reads...)
	if err != nil {
		return err
	}
	defer b.Close()
	keeping, done := context.WithCancel(context.WithoutCancel(ctx))
	kept := make(chan struct{})
	go func() {
		defer close(kept)
		b.Keep(keeping)
	}()
	defer func() {
		done()
		<-kept
	}()
	b.Log.Info(fmt.Sprintf("--- wata-shadow v%s: %s beside the live one; no order leaves, nothing is said ---", b.Version, role.Name))
	err = serve(ctx, b)
	if err != nil && ctx.Err() == nil {
		b.Log.Error("wata-shadow ended: " + b.Log.Secrets.Redact(err.Error()))
		return err
	}
	return nil
}
