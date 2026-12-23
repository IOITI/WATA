// Command wata-web-server takes the signals in, TradingView's and those of the other services, and hands them to the trader.
package main

import (
	"flag"
	"os"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/webserver"
)

func main() {
	listen := flag.String("listen", "", "where it answers, port 80 of its container without one")
	flag.Parse()
	os.Exit(program.Run("wata-api", webserver.Service(*listen)))
}
