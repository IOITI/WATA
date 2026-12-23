// Command watadisk samples the server's disk (now) and says the newest sample (show). It runs on the host, as root: the
// hourly timer watadisk.timer runs it.
package main

import (
	"context"
	"os"

	"github.com/IOITI/wata/internal/disk/sampling"
)

func main() {
	os.Exit(sampling.Command(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
