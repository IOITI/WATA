// Command wata-admin is WATA's console: the operator's pages and what they ask.
//
//	wata-admin              the console
//	wata-admin --both       the Python console, the Go one behind it comparing its answers (WATA_RUNTIME=both)
//	wata-admin --compared   what that comparison found
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/admin/front"
	"github.com/IOITI/wata/internal/program"
)

func main() {
	listen := flag.String("listen", "", "where it answers, admin.api_host and admin.api_port without one")
	both := flag.Bool("both", false, "stand in front of the Python console and compare its answers to the reads")
	compared := flag.Bool("compared", false, "say what that comparison found, and end")
	flag.Parse()
	switch {
	case *compared:
		if err := front.Report(os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case *both:
		os.Exit(front.Run(*listen))
	default:
		os.Exit(program.Run("wata-admin", admin.Service(*listen)))
	}
}
