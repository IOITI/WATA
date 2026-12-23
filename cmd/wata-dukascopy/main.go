// Command wata-dukascopy fetches an index's history from Dukascopy as ten-second bars, for the console's Data pages and
// the backtests:
//
//	wata-dukascopy --from 2026-09-14 --to 2026-10-12
//
// These are another broker's prices than the ones WATA trades on, reached through an address Dukascopy does not document:
// for research, not for live decisions.
package main

import (
	"context"
	"os"

	"github.com/IOITI/wata/internal/history/fetch"
)

func main() {
	os.Exit(fetch.Command(context.Background(), os.Args[1:], os.Stdout, os.Stderr, fetch.Asking{Fetch: fetch.HTTP(fetch.Client())}))
}
