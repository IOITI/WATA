//go:build conformance

package release

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// A program built for the tests knows no server but the one they made up, and no Docker but the one WATA_DOCKER names.
const (
	// StandIn is the variable that names the folder of that server: app/wata and tmp are in it.
	StandIn = "WATA_TEST_SERVER"
	// StandInMoment is the variable that says what time it is there, in seconds since 1970. Waiting takes none: that clock
	// goes on by itself.
	StandInMoment = "WATA_TEST_MOMENT"

	dockerProgram = "/nonexistent/docker"
)

func here() (layout, clock) {
	server, named := os.LookupEnv(StandIn)
	if !named {
		server = "/nonexistent"
	}
	seconds, _ := strconv.ParseInt(os.Getenv(StandInMoment), 10, 64)
	now := time.Unix(seconds, 0)
	return layout{base: filepath.Join(server, "app", "wata"), packages: filepath.Join(server, "tmp"), lease: filepath.Join(server, "run", "wata")}, clock{
		now: func() time.Time { return now },
		wait: func(ctx context.Context, long time.Duration) error {
			now = now.Add(long)
			return ctx.Err()
		},
	}
}
