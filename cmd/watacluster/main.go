// Command watacluster is a server's part in a cluster of several: its agent (serve), which systemd runs, and what the
// operator asks of it. It runs on the host, as root.
package main

import (
	"context"
	"os"

	"github.com/IOITI/wata/internal/cluster/agent"
)

func main() {
	os.Exit(agent.Command(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
