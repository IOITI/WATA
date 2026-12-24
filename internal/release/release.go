// Package release is watadeploy: what runs on WATA's server, what the newest release changes of it, and the containers that
// changed made again, one at a time, each seen at work before the next.
//
// It is run on the server itself, as root: by the install, by the operator, and by the units that watch the console's
// requests and the configuration. It trusts nothing that a container could have written.
//
// /app/wata/release/ is the deploy's own folder, out of every container's reach but the status, which the console mounts
// read-only:
//
//	images.env          the image each container runs, and its language (compose reads it after .env)
//	history.jsonl       each apply, rollback, full restart and change of language
//	manifests/          what each image runs (src/release/manifest.py), by the image's id
//	requests/           the console's requests, once taken out of its folder
//	status/status.json  what the System page shows
//	.lock               one apply at a time
package release

import (
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/deploy"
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
	say    func(line string) // to whoever runs the command
}

// project are the containers that a deploy knows of, in the order it looks at them.
var project = []struct {
	name, role string
	kind       deploy.Kind
}{
	{"web_server1", "web_server", deploy.Service},
	{"telegram1", "telegram", deploy.Service},
	{"scheduler1", "scheduler", deploy.Service},
	{"trader1", "trader", deploy.Service},
	{"position_monitor1", "position_monitor", deploy.Service},
	{"watchlist_manager1", "watchlist_manager", deploy.Service},
	{"admin1", "admin", deploy.Service},
	{"service_control1", "service_control", deploy.Service},
	{"price_recorder1", "price_recorder", deploy.Service},
	{"capital_feed1", "capital_feed", deploy.Service},
	{"ta_engine1", "ta_engine", deploy.Service},
	{backups, backupsRole, deploy.Backups},
	{"traefik", "traefik", deploy.Infrastructure},
	{"postgres1", "postgres1", deploy.Infrastructure},
	{"rabbitmq1", "rabbitmq1", deploy.Infrastructure},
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
	for _, one := range project {
		if one.kind == deploy.Service {
			names = append(names, one.name)
		}
	}
	return names
}
