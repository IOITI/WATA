// Package admin is WATA's console: the operator's pages, what they read and ask, and what goes on behind them whether or
// not a page is open. The packages under it are its parts; here they are given what they share, and put behind the doors.
package admin

import (
	"context"
	"fmt"
	agenttools "github.com/IOITI/wata/internal/admin/agent/tools"
	"github.com/IOITI/wata/internal/admin/edgeguard"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/admin/forward"
	"github.com/IOITI/wata/internal/admin/livechecks"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/mcptokens"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/barsizes"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/credentials"
	"github.com/IOITI/wata/internal/admin/datapages"
	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/enginemonitor"
	"github.com/IOITI/wata/internal/admin/events"
	"github.com/IOITI/wata/internal/admin/export"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/luxalgo"
	"github.com/IOITI/wata/internal/admin/nightly"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/paper"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/releases"
	"github.com/IOITI/wata/internal/admin/restarts"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/admin/storage"
	"github.com/IOITI/wata/internal/admin/studies"
	"github.com/IOITI/wata/internal/admin/trading"
	"github.com/IOITI/wata/internal/admin/twins"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

const (
	role = "admin"
	// grace is how long a stop waits for the requests in hand: a page left open holds a stream that would never end.
	grace = 5 * time.Second
	// leaving is how long what goes on behind the pages has to end, after them.
	leaving = 3 * time.Second
	// ownLog is the folder of the console's own files in that of the logs.
	ownLog = "wata-admin"
	// connections are those the database is read through.
	connections = 3
	// forTheirValues has PostgreSQL plan each of the pages' questions for the values it is asked with: the same words ask for
	// a day and for three months. It would otherwise plan one asked six times on a connection for any value at all, and keep
	// to that: what WATA's orders cost was then not answered within the 30 seconds of a command, for as long as the connection
	// lived. Python's driver forgets a question after five minutes, so that its pages seldom came to that.
	forTheirValues = "force_custom_plan"
)

// console is the admin, as its configuration makes it: what its parts share, and the parts.
type console struct {
	*Settings
	files

	config  *config.Config
	log     *logging.Log
	version string

	// The database is read through a few connections that may not write, so that the console neither takes the trading
	// services' nor changes their tables; what it does write goes through one of its own.
	reader, writer *postgres.DB
	book           *book.Book // what the reader says of WATA's trades
	credentials    *vault.Reader
	vault          *credentials.Vault
	editor         *editor.Editor
	services       *services.Services
	telegram       *telegram.Sender
	hub            *events.Hub
	desk           *operator.Desk
	proposed       *proposed.Actions
	watcher        *events.Watcher
	health         *health.Health
	operator       *session
	research       *export.Export
	studies        *studies.Service // the Pine studies, one at a time for the whole console
	cleanups       *storage.Cleanups
	prices         *providers.History // Dukascopy's days
	assets         *datapages.Pages
	runs           *backtests.Runs
	requests       *backtests.Requests // what is read of the database for a run
	paper          *paper.Trading
	nightly        *nightly.Backtests
	rulePages      *signalrules.Pages
	shelf          *indicators.Pages // the Indicators, which LuxAlgo's Library fills
	guards         *restarts.Guards  // what holds a restart back, and a deploy
	releases       *releases.Releases
	releasePages   *releases.Pages
	plans          *restarts.Plans
	agent          *conversations.Agent // nil while it is off
	library        *luxalgo.Pages
	dashboard      *trading.Pages
	monitor        *enginemonitor.Pages
	claude         *claude.Provider // the Claude API, made at its first use
	forward        *forward.Checks

	memory     *memory.Store       // the AI agent's, which Claude reads and writes too
	market     *marketdays.Service // the Market days
	sizes      *barsizes.Sizes     // a run on bars of other sizes
	twins      *twins.Service      // a run with and without a rule of its own
	portfolios *portfolios.Service // several configurations on one account
	checks     *rulechecks.Checks  // the rule checks
	watch      *edgeguard.Watch    // Edge Watch
	live       *livechecks.Checks  // the live check
	tokens     *mcptokens.Store    // what opens /mcp
	pause      *endpoint.Pause     // the operator's switch of /mcp
	calls      *endpoint.Calls     // what was asked of /mcp
	// What Claude's tools reach, and the same tools as the AI agent calls them in this process.
	claudesResearch *tools.Research
	agentResearch   agenttools.Research

	parts []routed
	work  []func(context.Context)
	ends  []func() // what is closed at the end, the last first
}

// Service gives the console as a program.Service, answering at an address of its own when there is one: a test's.
func Service(listen string) program.Service {
	return func(ctx context.Context, c *config.Config, log *logging.Log) error {
		settings, err := SettingsFrom(c)
		if err != nil {
			return err
		}
		if listen != "" {
			settings.Listen = listen
		}
		console, err := open(c, settings, log)
		if err != nil {
			return err
		}
		return console.run(ctx, filepath.Join(program.Root(), "src", "admin", "static"))
	}
}

// open makes the console, every part of it. The database may be down: the parts say so to whoever asks.
func open(c *config.Config, settings *Settings, log *logging.Log) (_ *console, err error) {
	one := &console{Settings: settings, config: c, log: log, version: program.Version(), hub: events.NewHub()}
	one.files = one.stores()
	defer func() {
		if err != nil {
			one.close()
		}
	}()
	reading := maps.Clone(postgres.ReadOnly)
	reading["plan_cache_mode"] = forTheirValues
	if one.reader, err = postgres.Open(postgres.Address(c), postgres.Options{Min: 1, Max: connections, Settings: reading}, log.Logger); err != nil {
		return nil, err
	}
	one.atEnd(one.reader.Close)
	if one.writer, err = postgres.Occasional(c, log.Logger); err != nil {
		return nil, err
	}
	one.atEnd(one.writer.Close)
	one.credentials = program.Credentials(role, one.reader, c, log)
	one.vault = &credentials.Vault{Rows: one.reader, Writer: one.writer, Reader: one.credentials, Feed: one.feedsState}
	one.services = services.New(c, one.internalToken, one.as("services"))
	one.atEnd(one.services.Close)
	one.telegram = telegram.NewSender(c, log.Logger)
	one.atEnd(one.telegram.Close)
	one.desk = &operator.Desk{
		Credentials: operator.NewCredentials(settings.Password, one.as("auth")),
		Sessions:    &operator.Sessions{Idle: settings.Idle, Most: settings.Session},
		Proxies:     operator.NewProxies(settings.Proxies, one.as("auth")),
		Trail: &operator.Trail{
			Path: filepath.Join(settings.Logs, ownLog, "audit.jsonl"), Log: one.as("context"), Tell: one.telegram.Send,
		},
		Log: one.as("routers.session"), Secure: settings.Secure, ActionsOn: settings.ActionsOn, EditingOn: settings.EditingOn,
	}
	one.atEnd(one.desk.Trail.Wait)
	one.proposed = &proposed.Actions{Log: one.as("proposed_actions")}
	one.watcher = &events.Watcher{Hub: one.hub, Log: one.as("events")}

	// In the order of their routes: the first that matches a request answers it.
	one.session()
	one.trading()
	one.system()
	one.storage()
	one.restarting()
	one.releasing()
	one.clustered()
	one.researchFiles()
	one.acting()
	one.configuration()
	one.data()
	one.technicalAnalysis()
	one.luxalgo()
	one.backtests()
	one.evenings()
	one.marketDays()
	one.add(docs.Pages{Guide: docs.Read()})
	one.claudes()
	if err = one.agentPages(); err != nil {
		return nil, err
	}

	one.behind(one.watcher.Run)
	one.behind(one.desk.Proxies.Follow)
	one.behind(one.ownBot)
	return one, nil
}

// as is the log under the name of a module of the Python's admin, which its lines have always had.
func (c *console) as(module string) *slog.Logger {
	return logging.Named(c.log.Logger, "src.admin."+module)
}

// add takes a part's routes.
func (c *console) add(part routed) { c.parts = append(c.parts, part) }

// behind has something go on behind the pages, until the console stops.
func (c *console) behind(work func(context.Context)) { c.work = append(c.work, work) }

// atEnd has something closed at the end, before what it was made of.
func (c *console) atEnd(end func()) { c.ends = append(c.ends, end) }

func (c *console) close() {
	for i := len(c.ends) - 1; i >= 0; i-- {
		c.ends[i]()
	}
}

// run answers the operator's browser until ctx ends.
func (c *console) run(ctx context.Context, interfaceIn string) error {
	defer c.close()
	log := logging.Named(c.log.Logger, "__main__")
	log.Info(fmt.Sprintf("--- Starting WATA Admin v%s ---", c.version))
	if !c.desk.Credentials.Configured() {
		log.Warn("No admin password is set: logins are refused until wataadminpasswd has been run")
	}
	working, stop := context.WithCancel(ctx)
	defer stop()
	var under sync.WaitGroup
	for _, work := range c.work {
		under.Go(func() { fault.Keep(working, log, "What goes on behind the pages failed", work) })
	}
	handler := newServer(c.desk, c.parts, interfaceIn, c.as("app"))
	how := web.Serving{Address: c.Listen, Grace: grace, Seen: os.Stdout, Clean: c.log.Secrets.Redact, Log: log}
	under.Go(func() {
		if err := forTheOthers(ctx, handler, how); err != nil {
			log.Error("The other servers' consoles cannot be led here: " + err.Error())
		}
	})
	err := web.Serve(ctx, handler, how)
	stop()
	ended := make(chan struct{})
	go func() { under.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(leaving):
		log.Warn("What goes on behind the pages had not ended as the console stopped")
	}
	return err
}

// ownBot reads the bot that the console sends to by itself when the queue takes nothing, once the database can be read.
func (c *console) ownBot(ctx context.Context) { c.credentials.ReadWaiting(ctx, 0, vault.TelegramBot) }

// internalToken is the one that opens the inside of the web server, read again when it is asked for: it may have been
// rotated since.
func (c *console) internalToken(ctx context.Context) (string, error) {
	value, err := c.vault.Open(ctx, vault.InternalToken)
	if err != nil {
		return "", err
	}
	token, _ := value.Get("token").(string)
	if token == "" {
		return "", refuse.Unavailablef("web_server: no internal token is set (Credentials)")
	}
	return token, nil
}
