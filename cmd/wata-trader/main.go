// Command wata-trader is the trader: it buys and sells turbos at Saxo on the signals the web server receives.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/trader"
)

func main() { os.Exit(program.Run("wata-trader-async", trader.Run)) }
