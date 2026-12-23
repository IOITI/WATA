// Command wata-scheduler is the scheduler: the close of the day, the daily report, and what is said each morning of what
// runs out.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/scheduler"
)

func main() { os.Exit(program.Run("wata-scheduler", scheduler.Run)) }
