// Command wata-watchlist-manager keeps the turbos to buy ready for the trader.
package main

import (
	"flag"
	"os"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/watchlist"
)

func main() {
	listen := flag.String("listen", "", "where it answers, the configuration's address without one")
	flag.Parse()
	os.Exit(program.Run("wata-watchlist-manager", watchlist.Service(*listen)))
}
