package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

const role = "position_monitor"

// Asked to stop, the monitor has 45 seconds in all (stop_grace_period in the compose file): so long for the sales under way
// to have Saxo's answer, for the stream to be closed, and for the ends of the positions sold to be written down.
const (
	salesWithin    = 15 * time.Second
	streamWithin   = 10 * time.Second
	closuresWithin = 10 * time.Second
	// askedAtStop is how long the queue has to take what is left to the next start, beside the last rows.
	askedAtStop = 4 * time.Second
)

const (
	// indexKept is how many quotes of the index may wait to be read, the oldest going first.
	indexKept = 50
	// indexAgain is how long after its quotes could not be read they are asked for again.
	indexAgain = 5 * time.Second
)

const shuttingDown = "--- Shutting down WATA Position Monitor ---"

// outside is all that the monitor reaches: Saxo, WATA's rows and the operator.
type outside struct {
	saxo    broker.Saxo
	account saxo.Account
	rows    rows
	// say sends a message to the operator.
	say func(ctx context.Context, text string) error
	// between keeps the trader from selling what the monitor sells, nil for a monitor that sells nothing for real.
	between broker.Claims
}

// Run is the position monitor: it watches the positions held and sells them until ctx ends, then lets the sales under way
// through and writes down how they ended. It also ends when Saxo asks for another login: Docker starts it again.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	version, main := program.Version(), logging.Named(log.Logger, mainLog)
	main.Info(fmt.Sprintf("--- Starting WATA Position Monitor v%s ---", version))
	sender := telegram.NewSender(c, log.Logger)
	if err := sender.Connect(ctx); err != nil {
		return err
	}
	defer sender.Close()
	err := run(ctx, c, version, sender.Send, log)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil { // stopped while it started
		main.Info(shuttingDown)
		return nil
	}
	main.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+err.Error())
	_ = sender.Send(ctx, "Position Monitor CRITICAL FAILURE: "+err.Error())
	main.Info(shuttingDown)
	return err
}

func run(ctx context.Context, c *config.Config, version string, say func(ctx context.Context, text string) error, log *logging.Log) error {
	db, err := postgres.FromConfig(c, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.CreateTables(ctx); err != nil {
		return err
	}
	reader := program.Credentials(role, db, c, log)
	credentials, err := reader.Read(ctx)
	if err != nil {
		return err
	}
	environment, err := saxo.EnvironmentOf(c)
	if err != nil {
		return err
	}
	exchange, err := access.Open(ctx, access.Options{Reader: reader, Credentials: credentials, Rows: db, Log: log})
	if err != nil {
		return err
	}
	defer exchange.Close()
	lines, wrong := rules.Lines(c.Text("trade.config.general.timezone", "Europe/Paris"), c.Rule("risk_management"))
	for _, line := range lines {
		log.Info(line)
	}
	if wrong != nil {
		return wrong
	}
	settings, err := settingsOf(c)
	if err != nil {
		return err
	}
	queue := rabbit.FromConfig(c, log.Logger)
	var ping func(context.Context, *monitor)
	if address := credentials.Value(vault.HeartbeatURL).Text("url"); address != "" {
		checks := vault.Checks{Log: log.Logger, Write: func(ctx context.Context, name string, ok bool, detail string) error {
			return db.RecordCheck(ctx, name, role, ok, detail)
		}}
		ping = func(ctx context.Context, m *monitor) {
			m.ping(ctx, address, func(ok bool, detail string) { checks.Report(vault.HeartbeatURL, ok, detail) })
		}
	}
	asks := queue.Publisher(rabbit.Ops) // it connects when it has something to leave
	defer asks.Close()
	claims := db.Claims()
	defer claims.Close()
	return serve(ctx, c, version, reached{
		outside: outside{saxo: exchange, account: exchange.Account, rows: db, say: say, between: claims},
		client:  exchange, environment: environment,
		operations: func(ctx context.Context, take func(body []byte) error) { queue.Consume(ctx, rabbit.Ops, take) },
		ask:        asks.Publish,
		index:      queue, beat: db.Beat, ping: ping,
	}, settings, log)
}

// reached is what a monitor that runs reaches, beside what it watches and sells through (outside).
type reached struct {
	outside
	client      stream.Client // Saxo's, for its stream
	environment saxo.Environment
	// operations gives what is asked of the monitor until ctx ends, and ask puts there what is left to the next start; nil for
	// one that nobody asks anything.
	operations func(ctx context.Context, take func(body []byte) error)
	ask        func(ctx context.Context, message []byte) error
	index      rabbit.Server // where the index's quotes are followed
	beat       Beat
	ping       func(ctx context.Context, m *monitor) // the heartbeat of outside, nil for none
}

// serve runs the monitor over what it reaches, until ctx ends or Saxo asks for another login.
func serve(ctx context.Context, c *config.Config, version string, r reached, settings *settings, log *logging.Log) error {
	main := logging.Named(log.Logger, mainLog)
	say := r.say
	m, err := newMonitor(c, settings, r.outside, log.Logger)
	if err != nil {
		return err
	}
	// The loops go on after a stop, for as long as a sale under way waits for Saxo's answer: only then are they ended. What is
	// asked of the monitor from the stop on is left in the queue, for its next start.
	working, end := context.WithCancel(context.WithoutCancel(ctx))
	listening, leave := context.WithCancel(ctx)
	var loops sync.WaitGroup
	defer func() {
		leave()
		m.stop(salesWithin)
		end()
		loops.Wait()
		m.finish(r.ask)
	}()

	prices := stream.New(stream.Options{
		Client: r.client, Environment: r.environment, Account: r.account, Log: log.Logger,
		RefreshEvery: settings.pace.prices, AuthoriseEvery: settings.pace.login,
		RetryAfter: settings.pace.again, RetryAtMost: settings.pace.againAtMost,
		// The context it gives ends with the stream, which may stop in the middle of a sale.
		Positions: func(_ context.Context, held []saxo.Position) error {
			m.positionsTold(working, held)
			return nil
		},
	})
	m.stream = prices

	if r.operations != nil {
		loops.Go(func() {
			r.operations(listening, func(body []byte) error {
				m.operation(working, body)
				return nil
			})
		})
	}
	switch {
	case m.index != nil:
		tried := make(chan struct{})
		loops.Go(func() { m.followIndex(working, r.index, sync.OnceFunc(func() { close(tried) })) })
		select {
		case <-tried:
		case <-ctx.Done():
		}
	case settings.between:
		main.Warn("index_between_quotes is on, but the Capital.com feed records no index for the one indice the trader " +
			"takes: exits are judged on Saxo's quotes alone.")
	}
	if err := say(ctx, fmt.Sprintf("WATA Position Monitor v%s is running (WebSocket streaming + trading-ops queue).", version)); err != nil {
		return err
	}
	main.Info(fmt.Sprintf("Position Monitor startup complete. Streaming to %s, also consuming trading-ops queue.", r.environment.Name))

	m.watch(working, &loops)
	loops.Go(func() {
		program.Heartbeat{Service: role, Version: version, Figures: m.figures, Write: r.beat, Log: log.Logger}.Run(working)
	})
	if r.ping != nil {
		loops.Go(func() { r.ping(working, m) })
	}

	over := make(chan struct{})
	loops.Go(func() {
		prices.Run(context.WithoutCancel(ctx))
		close(over)
	})
	select {
	case <-over: // Saxo asked for another login
	case <-ctx.Done():
		main.Info("Stopping: no new sale from now on")
	}
	leave()
	if !m.stop(salesWithin) {
		main.Warn(fmt.Sprintf("Stopping with a sale still awaiting Saxo's answer after %.0fs", salesWithin.Seconds()))
	}
	end()
	closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), streamWithin)
	defer cancel()
	prices.Stop(closing)
	main.Info(shuttingDown)
	return nil
}

func newMonitor(c *config.Config, settings *settings, o outside, log *slog.Logger) (*monitor, error) {
	records := broker.NewRecords(o.rows, role, log)
	orders, err := broker.New(c, o.account, o.saxo, records, log)
	if err != nil {
		return nil, err
	}
	main := logging.Named(log, mainLog)
	report := &broker.DailyReport{Broker: orders, Days: o.rows, Milestones: broker.MilestonesOf(c), Say: o.say, Log: main}
	enough := settings.enough.Float()
	m := &monitor{
		settings: settings, broker: orders, records: records, rows: o.rows, say: o.say, report: report.Send,
		sales: &broker.Sales{
			Broker: orders, Tables: o.rows, Say: o.say, Cooldown: settings.cooldown, Enough: &enough, Report: report.Send,
			Zone: settings.trading, Log: log, Between: o.between,
		},
		results: c.Text("logging.persistant.log_path", "."), main: main, log: logging.Named(log, salesLog),
		left: make(chan struct{}, 1), watched: map[string]*watched{}, lost: map[string]float64{}, foreign: map[string]bool{},
		matched: map[string]bool{}, saidSold: map[string]bool{},
	}
	if settings.between && settings.epic != "" {
		m.index = &index{epic: settings.epic, now: now}
	}
	return m, nil
}

// watch starts what goes on at once beside the stream, each at its own pace, until ctx ends.
func (m *monitor) watch(ctx context.Context, loops *sync.WaitGroup) {
	loops.Go(func() { m.keepReconciled(ctx, m.settings.pace.reconcile) })
	loops.Go(func() { m.reconcileOnceSettled(ctx) })
	loops.Go(func() { m.every(ctx, flatEvery, "Keeping positions flat failed", m.flatten) })
	loops.Go(func() { m.every(ctx, watchEvery, "Watching the position stream failed", m.watchStream) })
	if long := m.settings.pace.values; long > 0 {
		loops.Go(func() { m.publishValues(ctx, long) })
	}
}

// followIndex reads the index's quotes as the Capital.com feed sends them, until ctx ends. tried is called once they are
// read, or could not be: until they are, the exits rest on Saxo's quotes alone, and the admin's health says that none came.
func (m *monitor) followIndex(ctx context.Context, queue rabbit.Server, tried func()) {
	follows := sync.OnceFunc(func() { m.main.Info(fmt.Sprintf("Exits judged on %s between Saxo's quotes.", m.index.epic)) })
	refused := false
	queue.Follow(ctx, m.index.key(), indexKept, indexAgain, m.index.take,
		func() {
			follows()
			refused = true // what is lost later comes back by itself: it is not said
			tried()
		},
		func(err error) {
			if !refused {
				refused = true
				m.main.Error(fmt.Sprintf("Could not follow %s's quotes: %s", m.index.epic, err))
			}
			tried()
		})
}

// finish waits for what is written beside the sales, once nothing is sold any more, and leaves in the queue what is still to
// be sold.
func (m *monitor) finish(ask func(ctx context.Context, message []byte) error) {
	m.sales.Wait(closuresWithin)
	var asking sync.WaitGroup
	if ask != nil {
		asking.Go(func() { m.leaveToTheNext(ask) })
	}
	m.records.Wait()
	asking.Wait()
}

// leaveToTheNext asks the monitor that starts next to go on with the sales that are still to be made, as the trader hands
// over its own. It does what was asked for a minute: past it the operator is told that it was not done.
func (m *monitor) leaveToTheNext(ask func(ctx context.Context, message []byte) error) {
	ctx, cancel := context.WithTimeout(context.Background(), askedAtStop)
	defer cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, one := range m.intents {
		if m.sales.Ended(one.id) {
			continue
		}
		message := pyjson.Obj("action", "close_position", "position_id", one.id, "requested_at", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
		if one.reason != askedFor(one.id) { // which the next one gives it itself
			message.Set("reason", one.reason)
		}
		if err := ask(ctx, pyjson.MustMarshal(message, pyjson.Style{})); err != nil {
			m.main.Error(fmt.Sprintf("Position %s is still to be sold (%s), and could not be left to the next start: %s", one.id, one.reason, err))
			continue
		}
		m.main.Warn(fmt.Sprintf("Position %s is still to be sold (%s): left to the next start.", one.id, one.reason))
	}
}
