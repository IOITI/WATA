// Package release is watadeploy: what runs on WATA's server, what the newest release changes of it, and the containers that
// changed made again, one at a time, each seen at work before the next.
//
// It is run on the server itself, as root: by the install, by the operator, and by the units that watch the console's
// requests and the configuration. It trusts nothing that a container could have written.
//
// /app/wata/release/ is the deploy's own folder, out of every container's reach but the status, which the console mounts
// read-only:
//
//	images.env          the image each container runs (compose reads it after .env)
//	history.jsonl       each apply, rollback and full restart
//	manifests/          what each image runs (internal/release/shipped), by the image's id
//	requests/           the console's requests, once taken out of its folder
//	status/status.json  what the System page shows
//	.lock               one apply at a time
package release

import (
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/release/shipped"
)

// refusal is something the deploy cannot do, said to whoever asked.
type refusal string

func (r refusal) Error() string { return string(r) }

func refusef(format string, a ...any) error { return refusal(fmt.Sprintf(format, a...)) }

// clock is what time it is, and waiting.
type clock struct {
	now  func() time.Time
	wait func(ctx context.Context, long time.Duration) error
}

// host is WATA's server, to a deploy.
type host struct {
	at     layout
	docker *docker
	clock  clock
	agent  func(ctx context.Context, c command) (answer, error) // watacluster, of the release that is the newest
	say    func(line string)                                    // to whoever runs the command
}

// project are the containers that a deploy knows of, in the order it looks at them.
var project = func() (all []known) {
	for _, s := range shipped.Services {
		all = append(all, known{s.Container, s.Role, deploy.Service})
	}
	return append(all, known{backups, backupsRole, deploy.Backups}, known{"traefik", "traefik", deploy.Infrastructure},
		known{"postgres1", "postgres1", deploy.Infrastructure}, known{"rabbitmq1", "rabbitmq1", deploy.Infrastructure})
}()

type known struct {
	name, role string
	kind       deploy.Kind
}

const (
	backups     = "pg_backup1"
	backupsRole = "pg_backup"
	console     = "admin1"

	// Those of the infrastructure that are asked something, by their container's name, which is not their service's.
	database = "postgres"
	queue    = "rabbitmq"
)

// watas are WATA's own, less the backups, whose image is another.
func watas() []string {
	var names []string
	for _, s := range shipped.Services {
		names = append(names, s.Container)
	}
	return names
}
