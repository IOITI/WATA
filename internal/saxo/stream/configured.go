package stream

import (
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/saxo"
)

// Configured is how a service follows Saxo's stream as the configuration has it, over a client it is given: it adds what
// it wants to be told, and how often Saxo is to tell it.
func Configured(c *config.Config, client Client, environment saxo.Environment, account saxo.Account, log *slog.Logger) Options {
	seconds := func(name string, otherwise float64) time.Duration {
		return time.Duration(c.Number("trade.config.general.streaming."+name, otherwise) * float64(time.Second))
	}
	return Options{
		Client: client, Environment: environment, Account: account, Log: log,
		AuthoriseEvery: seconds("reauth_interval_seconds", 900),
		RetryAfter:     seconds("reconnect_delay_seconds", 1),
		RetryAtMost:    seconds("max_reconnect_delay_seconds", 30),
	}
}
