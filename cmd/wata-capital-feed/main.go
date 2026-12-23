// Command wata-capital-feed records Capital.com's prices: the service, and a probe run by hand, which says what
// Capital.com gives a login before the service is switched on:
//
//	wata-capital-feed probe --search "US Tech 100"
//	wata-capital-feed probe --epic US100 --minutes 5
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/IOITI/wata/internal/feed"
	"github.com/IOITI/wata/internal/program"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		context.AfterFunc(ctx, stop) // a second Ctrl-C ends it at once
		os.Exit(feed.Probe(ctx, os.Args[2:], os.Stdout, os.Stderr))
	}
	os.Exit(program.Run("wata-capital-feed", feed.Run))
}
