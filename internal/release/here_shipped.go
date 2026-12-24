//go:build !conformance

package release

import (
	"context"
	"time"
)

// dockerProgram is Docker's command, unless WATA_DOCKER names another.
const dockerProgram = "docker"

// here is the server this runs on.
func here() (layout, clock) {
	return layout{base: "/app/wata", packages: "/tmp"}, clock{time.Now, wait}
}

func wait(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}
