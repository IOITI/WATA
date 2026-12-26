// Command wata-admin is WATA's console: the operator's pages and what they ask.
package main

import (
	"flag"
	"os"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/program"
)

func main() {
	listen := flag.String("listen", "", "where it answers, admin.api_host and admin.api_port without one")
	flag.Parse()
	os.Exit(program.RunMeanwhile("wata-admin", admin.Waiting(*listen), admin.Service(*listen)))
}
