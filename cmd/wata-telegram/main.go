// Command wata-telegram is the telegram service: it sends to Telegram what the other services put in the queue, and
// answers the bot's commands.
package main

import (
	"os"

	"github.com/IOITI/wata/internal/notifier"
	"github.com/IOITI/wata/internal/program"
)

func main() { os.Exit(program.Run("wata-telegram", notifier.Run)) }
