// Command wata-position-monitor is the position monitor: it watches the positions held at Saxo, and sells them.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/monitor"
	"github.com/IOITI/wata/internal/program"
)

func main() { os.Exit(program.Run("wata-position-monitor", monitor.Run)) }
