// Command wata-ta-engine is the TA engine: the Pine scripts of the signal rules, run on the bars the Capital.com feed
// records, and what the live ones raise handed to the web server.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/engine"
	"github.com/IOITI/wata/internal/program"
)

func main() { os.Exit(program.Run("wata-ta-engine", engine.Run)) }
