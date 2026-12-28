package trader

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/telegram"
)

const role = "trader"

// closuresWithin is how long the sales under way may take to be written down once the trader is asked to stop.
const closuresWithin = 10 * time.Second

// worthLasts is how old the account's value may be for its guard.
const worthLasts = 2 * time.Minute

const shuttingDown = "--- Shutting down WATA Async Trader ---"

// outside is all that the trader reaches: Saxo, the watchlist manager, WATA's rows, the operator and the position monitor.
type outside struct {
	saxo      exchange
	account   saxo.Account
	login     renewals
	turbos    turbos
	watchlist shortlist
	rows      rows
	// say sends a message to the operator.
	say func(ctx context.Context, text string) error
	// hand gives the position monitor a sale to make, and says whether it was given.
	hand func(ctx context.Context, positionID, reason string) bool
	// between keeps the position monitor from selling what the trader sells, nil for a test's.
	between broker.Claims
	// confirm writes a purchase where the server that would take over has it too, nil where WATA has one server.
	confirm func(ctx context.Context, r postgres.OrderRequest) error
}

// exchange is what is asked of Saxo (saxo.Client).
type exchange interface {
	broker.Saxo
	session
}

// rows are WATA's tables (postgres.DB).
type rows interface {
	day
	started
	guarded
	bought
	broker.Rows
	broker.Tables
	broker.Days
	RecordDecision(ctx context.Context, d postgres.Decision) error
}

// Run is the trader: it handles the signals until ctx ends, then finishes the one in hand and writes down what it did.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	version, main := program.Version(), logging.Named(log.Logger, mainLog)
	main.Info(fmt.Sprintf("--- Starting WATA Async Trader v%s ---", version))
	sender := telegram.NewSender(c, log.Logger)
	if err := sender.Connect(ctx); err != nil {
		return err
	}
	defer sender.Close()
	err := run(ctx, c, version, sender.Send, log)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil { // stopped while it started: nothing was in hand
		main.Info(shuttingDown)
		return nil //nolint:nilerr // asked to stop, whatever that cut short
	}
	main.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+err.Error())
	_ = sender.Send(ctx, "CRITICAL STARTUP FAILURE: "+err.Error())
	main.Info(shuttingDown)
	return err
}

func run(ctx context.Context, c *config.Config, version string, say func(ctx context.Context, text string) error, log *logging.Log) error {
	main := logging.Named(log.Logger, mainLog)
	main.Info("Connecting to PostgreSQL...")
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
	settings, err := settingsOf(c)
	if err != nil {
		return err
	}
	lines, wrong := rules.Lines(c.Text("trade.config.general.timezone", "Europe/Paris"), c.Rule("risk_management"))
	for _, line := range lines {
		log.Info(line)
	}
	if wrong != nil {
		return wrong
	}

	main.Info("Initialising Saxo API client...")
	exchange, err := access.Open(ctx, access.Options{Reader: reader, Credentials: credentials, Rows: db, Log: log})
	if err != nil {
		return err
	}
	defer exchange.Close()
	main.Info("Saxo account read (its keys are kept out of the logs)")

	queue := rabbit.FromConfig(c, log.Logger).Publisher(rabbit.Ops)
	defer queue.Close()
	claims := db.Claims()
	defer claims.Close()
	list := newWatchlist(c)
	defer list.client.Close()
	all := outside{
		saxo: exchange, account: exchange.Account, login: exchange.Login, turbos: finder.New(c, exchange, exchange.Account, log.Logger),
		watchlist: list, rows: db, say: say, hand: toMonitor(queue.Publish, log.Logger), between: claims,
	}
	if lead, err := lease.Of(ctx); err != nil {
		return err
	} else if lead != nil {
		all.confirm = db.ConfirmRequest
	}
	t, err := newTrader(c, settings, all, log.Logger)
	if err != nil {
		return err
	}
	defer t.finish()

	var beside sync.WaitGroup
	defer beside.Wait()
	between, end := context.WithCancel(context.WithoutCancel(ctx)) // a signal in hand at the stop is finished first
	defer end()
	beside.Go(func() {
		program.Heartbeat{Service: role, Version: version, Figures: t.watch.figures, Write: db.Beat, Log: log.Logger}.Run(between)
	})
	if every := c.Number("trade.config.general.keep_warm_interval_seconds", 30); every > 0 {
		beside.Go(func() { t.keepReady(between, seconds(every)) })
	}

	signals := newPoller(c, reader.WebTokens(credentials).Internal, log.Logger)
	defer signals.client.Close()
	mode := fmt.Sprintf("polling every %sms", signals.every)
	if signals.holds.Float() > 0 {
		mode = fmt.Sprintf("long-polling, %sms wait", signals.holds)
	}
	if err := say(ctx, fmt.Sprintf("WATA Async Trader v%s is running (%s on %s/latest-signals).", version, mode, signals.address)); err != nil {
		return err
	}
	main.Info(fmt.Sprintf("Trader startup complete. Waiting for signals (%s)...", mode))
	in := newInbox(c, t.journal, t.log)
	in.bought = func(signal *pyjson.Object) string { return t.boughtBefore(context.WithoutCancel(ctx), signal) }
	t.run(ctx, signals, in)
	main.Info(shuttingDown)
	return nil
}

func newTrader(c *config.Config, settings *settings, o outside, log *slog.Logger) (*trader, error) {
	records := broker.NewRecords(o.rows, role, log)
	records.Confirm = o.confirm
	orders, err := broker.New(c, o.account, o.saxo, records, log)
	if err != nil {
		return nil, err
	}
	report := &broker.DailyReport{Broker: orders, Days: o.rows, Milestones: broker.MilestonesOf(c), Say: o.say, Log: logging.Named(log, mainLog)}
	enough := settings.entry.Limits.NoEntryAbove.Float()
	t := &trader{
		base: log, log: logging.Named(log, mainLog), settings: settings, broker: orders, say: o.say, hand: o.hand, report: report.Send,
		sales: &broker.Sales{
			Broker: orders, Tables: o.rows, Say: o.say, Cooldown: settings.entry.Limits.CooldownMinutes, Enough: &enough, Report: report.Send,
			Zone: settings.entry.Trading, Log: log, Between: o.between,
		},
		balance: &balance{read: orders.SpendingPower, lasts: c.Number("trade.config.buying_power.balance_cache_max_age_seconds", 0)},
		journal: newJournal(o.rows.RecordDecision, log), reported: map[string]bool{},
	}
	t.watch = newWatch(c, settings.entry.Trading, settings.entry.Hours.Open, logging.Named(log, "src.trade.trader_watch"))
	t.watch.say, t.watch.login, t.watch.session = o.say, o.login, o.saxo
	t.checks = &checks{
		rules: &settings.entry, indices: settings.indices, rows: o.rows, worth: t.worth, login: t.watch.refusesEntries,
		guard: &guard{rule: settings.entry.Guard, rows: o.rows, say: o.say, log: log, since: time.Now()},
	}
	loss := &dayLoss{
		rule: settings.dayLimit, all: settings.size.ReservePercent.Float() > 0, rows: o.rows, last: orders.LastWorth,
		log: logging.Named(log, servicesLog),
	}
	if loss.rule.On {
		t.watch.loss = loss.figures
	}
	t.buyer = &buyer{
		log: logging.Named(log, servicesLog), settings: settings, stop: stopFrom(c), broker: orders, records: records,
		turbos: o.turbos, watchlist: o.watchlist, balance: t.balance, loss: loss, rows: o.rows, timings: c.Text("logging.persistant.log_path", "."),
	}
	return t, nil
}

// worth is what the account is worth for the account guard: as it was last read with the balance, every 30 s, or read again
// once that is old. It is nil when Saxo does not say it.
func (t *trader) worth(ctx context.Context) *float64 {
	if seen := t.broker.LastWorth(); seen.At.IsZero() || time.Since(seen.At) > worthLasts {
		if _, err := t.balance.refresh(ctx); err != nil {
			t.buyer.log.Warn("The account's value could not be read for the account guard: " + err.Error())
		}
	}
	return t.lastWorth()
}

// finish waits for what is written beside the trades.
func (t *trader) finish() {
	t.sales.Wait(closuresWithin)
	t.journal.wait()
	t.buyer.records.Wait()
}
