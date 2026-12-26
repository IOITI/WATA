//go:build !conformance

package release

import (
	"time"

	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// dockerProgram is Docker's command, unless WATA_DOCKER names another.
const dockerProgram = "docker"

// here is the server this runs on.
func here() (layout, clock) {
	return layout{base: "/app/wata", packages: "/tmp", lease: lease.Folder}, clock{time.Now, pause.For}
}
