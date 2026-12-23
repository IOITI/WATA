// Command wata-service-control restarts WATA's containers when the console asks it to.
package main

import (
	"flag"
	"os"

	"github.com/IOITI/wata/internal/control"
)

func main() {
	listen := flag.String("listen", "", "where it answers, port 8090 of its container without one")
	flag.Parse()
	os.Exit(control.Run(*listen))
}
