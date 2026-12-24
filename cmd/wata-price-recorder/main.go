// Command wata-price-recorder records the prices Saxo streams of the turbos the trader could buy, for the backtests.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/recorder"
)

func main() { os.Exit(program.Run("wata-price-recorder", recorder.Run)) }
