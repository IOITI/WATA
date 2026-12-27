package admin

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/cluster"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/standby"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// sockets is the folder that the console has in common with the agent of its server. The variable is a test's.
func sockets() string { return cmp.Or(os.Getenv("WATA_CLUSTER_SOCKETS"), "/run/wata-console") }

// clustered puts together the Cluster page, and what is said of the servers.
func (c *console) clustered() {
	agent := cluster.Agent{Folder: sockets()}
	watch := &cluster.Watch{Agent: agent, Folder: c.Folder() + "/cluster", Notify: c.telegram.Send, Publish: c.hub.Publish, Log: c.as("cluster")}
	c.health.Cluster = watch.Health
	c.behind(watch.Keep)
	c.add(&cluster.Pages{Agent: agent, Desk: c.desk, ActionsOn: c.ActionsOn, Situation: c.guards.Situation})
}

// forTheOthers answers, beside the operator's browser, what the other servers' consoles lead here.
func forTheOthers(ctx context.Context, handler http.Handler, how web.Serving) error {
	at := filepath.Join(sockets(), cluster.OwnSocket)
	if _, err := os.Stat(filepath.Dir(at)); err != nil {
		return nil //nolint:nilerr // a server that no agent runs on
	}
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", at)
	if err != nil {
		return err
	}
	if err := os.Chmod(at, 0o600); err != nil {
		return err
	}
	how.Seen = nil // the server that they asked says them
	return web.ServeOn(ctx, socket, standby.Led(handler), how)
}

// Waiting is the console of a server that does not lead, until it does: another program.Service.
func Waiting(listen string) program.Service {
	return func(ctx context.Context, c *config.Config, log *logging.Log) error {
		settings, err := SettingsFrom(c)
		if err != nil {
			return err
		}
		return settings.waits(ctx, cmp.Or(listen, settings.Listen), filepath.Join(program.Root(), "src", "admin", "static"), log)
	}
}

func (s *Settings) waits(ctx context.Context, listen, interfaceIn string, log *logging.Log) error {
	as := func(module string) *slog.Logger { return logging.Named(log.Logger, "src.admin."+module) }
	desk := &operator.Desk{
		Credentials: operator.NewCredentials(s.Password, as("auth")),
		Sessions:    &operator.Sessions{Idle: s.Idle, Most: s.Session},
		Proxies:     operator.NewProxies(s.Proxies, as("auth")),
		// What is done here goes with the lead, if this server is made to take it: the console says it then.
		Trail: &operator.Trail{Path: filepath.Join(s.Logs, ownLog, "audit.jsonl"), Log: as("context")},
		Log:   as("routers.session"), Secure: s.Secure, ActionsOn: s.ActionsOn,
	}
	own := newServer(desk, []routed{
		&waitingSession{Settings: s, desk: desk},
		&cluster.Pages{Agent: cluster.Agent{Folder: sockets()}, Desk: desk, ActionsOn: s.ActionsOn},
	}, interfaceIn, as("app"))
	console := standby.New(filepath.Join(sockets(), cluster.LeaderSocket), own, desk.Address, as("standby"))
	for _, work := range []func(context.Context){desk.Proxies.Follow, console.Keep} {
		go fault.Keep(ctx, as("app"), "What goes on behind the pages failed", work)
	}
	works, err := s.forTheLeader(ctx, as("elsewhere"))
	if err != nil {
		return err
	}
	defer works() // before this server may lead: its processor is the trading services'
	return web.Serve(ctx, console, web.Serving{Address: listen, Grace: time.Second, Seen: os.Stdout, Clean: log.Secrets.Redact, Log: as("app")})
}

// waitingSession is the operator's on a server that waits, where the pages show the cluster alone.
type waitingSession struct {
	*Settings

	desk *operator.Desk
}

func (s *waitingSession) Routes(doors operator.Doors) {
	doors.Open.Post("/api/session", s.desk.SignIn)
	doors.SignedIn.Get("/api/session", s.info)
	// Whoever signed in on the leader's pages, shown at this address a moment ago, is not known here: their browser forgets that
	// session all the same. It would be opened again by itself once the leader is back.
	doors.Open.Delete("/api/session", s.desk.SignOut)
}

func (s *waitingSession) info(*http.Request, *struct{}) (any, error) {
	return pyjson.Obj(
		"authenticated", true, "standby", true, "version", program.Version(), "timezone", s.Zone.String(), "actions_enabled", s.ActionsOn,
		"config_edit_enabled", false, "backtests_enabled", false, "totp_enabled", s.desk.Credentials.SecondFactor(),
		"restart_required", false, "restart_services", nil, "release", nil,
	), nil
}
