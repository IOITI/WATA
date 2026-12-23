package trader

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo/access"
	"github.com/IOITI/wata/internal/telegram"
)

const role = "trader"

// How long what is written beside the trades may take once the trader is asked to stop.
const (
	closuresWithin = 10 * time.Second
	ordersWithin   = 5 * time.Second
)

// Run is the trader: it handles the signals until ctx ends, then finishes the one in hand and writes down what it did.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	version := program.Version()
	log.Info(fmt.Sprintf("--- Starting WATA Async Trader v%s ---", version))
	sender := telegram.NewSender(c, log.Logger)
	if err := sender.Connect(ctx); err != nil {
		return err
	}
	defer sender.Close()
	defer log.Info("--- Shutting down WATA Async Trader ---")
	err := run(ctx, c, version, sender.Send, log)
	if err == nil || ctx.Err() != nil {
		return nil // stopped while it started: nothing was in hand
	}
	log.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+err.Error())
	_ = sender.Send(ctx, "CRITICAL STARTUP FAILURE: "+err.Error())
	return err
}

func run(ctx context.Context, c *config.Config, version string, say func(ctx context.Context, text string) error, log *logging.Log) error {
	log.Info("Connecting to PostgreSQL...")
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
	lines, wrong := rules.Lines(settings.entry.Trading.String(), c.Rule("risk_management"))
	for _, line := range lines {
		log.Info(line)
	}
	if wrong != nil {
		return wrong
	}

	log.Info("Initialising Saxo API client...")
	exchange, err := access.Open(ctx, access.Options{Reader: reader, Credentials: credentials, Rows: db, Log: log})
	if err != nil {
		return err
	}
	defer exchange.Close()
	log.Info("Saxo account read (its keys are kept out of the logs)")

	t, err := newTrader(c, settings, exchange, db, say, log)
	if err != nil {
		return err
	}
	defer t.close(log)
	queue := rabbit.FromConfig(c, log.Logger).Publisher(rabbit.Ops)
	defer queue.Close()
	t.hand = toMonitor(queue.Publish, log.Logger)

	var beside sync.WaitGroup
	defer beside.Wait()
	between, end := context.WithCancel(ctx)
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
	log.Info(fmt.Sprintf("Trader startup complete. Waiting for signals (%s)...", mode))
	t.run(ctx, signals, newInbox(c, t.journal, log.Logger))
	return nil
}

func newTrader(
	c *config.Config, settings *settings, exchange *access.Access, db *postgres.DB,
	say func(ctx context.Context, text string) error, log *logging.Log,
) (*trader, error) {
	records := broker.NewRecords(db, role, log.Logger)
	orders, err := broker.New(c, exchange.Account, exchange, records, log.Logger)
	if err != nil {
		return nil, err
	}
	turbos, err := finder.New(c, exchange, exchange.Account, log.Logger)
	if err != nil {
		return nil, err
	}
	report := &broker.DailyReport{Broker: orders, Days: db, Milestones: milestonesOf(c), Say: say, Log: log.Logger}
	enough := settings.entry.Limits.NoEntryAbove.Float()
	t := &trader{
		base: log.Logger, log: logging.Named(log.Logger, "__main__"), settings: settings, broker: orders, say: say, report: report.Send,
		sales: &broker.Sales{
			Broker: orders, Tables: db, Say: say, Cooldown: settings.entry.Limits.CooldownMinutes, Enough: &enough, Report: report.Send,
			Zone: settings.entry.Trading, Log: log.Logger,
		},
		balance: &balance{read: orders.SpendingPower, lasts: c.Number("trade.config.buying_power.balance_cache_max_age_seconds", 0)},
		journal: newJournal(db.RecordDecision, log.Logger),
	}
	hours := &settings.entry.Hours
	t.watch = newWatch(c, settings.entry.Trading, func(now time.Time) bool { return inHours(hours, now) }, logging.Named(log.Logger, "src.trade.trader_watch"))
	t.watch.say, t.watch.login, t.watch.session = say, exchange.Login, exchange
	t.checks = &checks{
		rules: &settings.entry, indices: settings.indices, rows: db, worth: t.worth, login: t.watch.refusesEntries,
		guard: &guard{rule: settings.entry.Guard, rows: db, say: say, log: log.Logger, since: time.Now()},
	}
	t.buyer = &buyer{
		log: logging.Named(log.Logger, servicesLog), settings: settings, stop: stopFrom(c), broker: orders, records: records, turbos: turbos,
		watchlist: newWatchlist(c), balance: t.balance, rows: db, timings: c.Text("logging.persistant.log_path", "."),
	}
	return t, nil
}

func milestonesOf(c *config.Config) []pynum.Number {
	list, _ := c.Value("reporting.milestones_eur").([]any)
	var all []pynum.Number
	for _, one := range list {
		if value, is := pyjson.Kept(one); is {
			all = append(all, value)
		}
	}
	return all
}

// close waits for what is written beside the trades.
func (t *trader) finish(log *logging.Log) {
	t.sales.Wait(closuresWithin)
	t.journal.wait()
	t.buyer.records.Wait()
	t.buyer.watchlist.client.Close()
	log.Debug("What was written beside the trades is written.")
}
