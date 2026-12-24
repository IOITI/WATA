// Package notifier is the telegram service: it sends the bot's chat what the services put in the queue, one message at
// a time, and answers the bot's commands, which only read (package bot).
package notifier

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/notifier/bot"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

const (
	role = "telegram"
	// saidAgain is how often a service without a bot says so.
	saidAgain = 10 * time.Minute
)

// Run is the service, a program.Service.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	db, err := postgres.Occasional(c, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	// The bot's token and its chat, sealed for this service. Waited for while the database cannot be read: the messages
	// wait in the queue meanwhile.
	program.Credentials(role, db, c, log).ReadWaiting(ctx, 0)
	if ctx.Err() != nil {
		return nil //nolint:nilerr // asked to stop, whatever that cut short
	}
	log.Info("WATA telegram sender is running")

	chat, set := telegram.FromConfig(c)
	if !set {
		// Nothing is taken from the queue: the messages wait there until the bot is set and this service restarted.
		withoutABot(ctx, log.Logger)
		return nil
	}
	if c.On("reporting.telegram_commands", false) {
		commands, err := bot.New(c, log.Logger, log.Secrets.Redact)
		if err != nil {
			return err
		}
		poller := bot.Poller{
			Ask: chat.Ask, Answer: commands.Answer, Chat: pytext.Str(chat.Chat),
			Log: logging.Named(log.Logger, "src.mq_telegram.updates"),
		}
		var reading sync.WaitGroup
		defer reading.Wait()
		reading.Go(func() { poller.Run(ctx) })
	}
	checks := vault.Checks{Log: log.Logger, Write: func(ctx context.Context, name string, ok bool, detail string) error {
		return db.RecordCheck(ctx, name, role, ok, detail)
	}}
	sending := sender{
		write: chat.Write, log: log.Logger,
		note: func(ok bool, detail string) { checks.Report(vault.TelegramBot, ok, detail) },
	}
	rabbit.FromConfig(c, log.Logger).Consume(ctx, rabbit.Telegram, func(item []byte) error {
		err := fault.Try(func() error { return sending.handle(ctx, item) })
		if one, is := errors.AsType[*fault.Fault](err); is {
			log.Logger.Error("A message could not be sent: " + fault.Told(one))
			return sending.later(ctx, one.Kind())
		}
		return err
	})
	return nil
}

func withoutABot(ctx context.Context, log *slog.Logger) {
	for ctx.Err() == nil {
		log.Error("No Telegram bot: set it from the admin's Credentials. The messages wait in the queue.")
		select {
		case <-ctx.Done():
		case <-time.After(saidAgain):
		}
	}
}
