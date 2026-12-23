// Command wata-capital-feed records Capital.com's prices: the service, and probe, which says what Capital.com gives a
// login before the service is switched on:
//
//	wata-capital-feed probe --search "US Tech 100"
//	wata-capital-feed probe --epic US100 --minutes 5
package main

import (
	"os"

	"github.com/IOITI/wata/internal/feed"
	"github.com/IOITI/wata/internal/program"
)

func main() {
	os.Exit(program.Run("wata-capital-feed", feed.Run))
}
