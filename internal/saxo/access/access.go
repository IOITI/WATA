// Package access is a service's way into Saxo: the login it shares with the others, the client that asks with it, and the
// account WATA trades on.
package access

import (
	"context"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

// Options are what a service brings.
type Options struct {
	Reader      *vault.Reader      // of its credentials
	Credentials *vault.Credentials // those it read, which hold the app it logs in as
	Rows        login.Rows         // where the login's tokens are
	Log         *logging.Log
	// Allowed refuses a request before it leaves, for a program that must never order (saxo.Options).
	Allowed func(method, path string) error
}

// Access is Saxo, logged in to.
type Access struct {
	*saxo.Client

	Login   *login.Login
	Account saxo.Account
}

// Open logs in, and reads the account. Its two keys are out of every line of the log from then on. A login that has lapsed is
// waited for as Token of a login.Login waits for it.
func Open(ctx context.Context, o Options) (*Access, error) {
	environment, err := saxo.EnvironmentOf(o.Reader.Config)
	if err != nil {
		return nil, err
	}
	return open(ctx, environment, o)
}

func open(ctx context.Context, environment saxo.Environment, o Options) (*Access, error) {
	queue := rabbit.FromConfig(o.Reader.Config, o.Log.Logger)
	in, err := login.New(o.Reader.Config, login.Options{
		Role: o.Reader.Role, Credentials: o.Credentials, Keys: o.Reader.Keys, Rows: o.Rows, Log: o.Log,
		Say: func(ctx context.Context, text string) error {
			publisher := queue.Publisher(rabbit.Telegram)
			defer publisher.Close()
			return publisher.Publish(ctx, telegram.Message(text))
		},
	})
	if err != nil {
		return nil, err
	}
	a := &Access{Client: saxo.NewClient(saxo.Options{Environment: environment, Tokens: in, Log: o.Log.Logger, Allowed: o.Allowed}), Login: in}
	if a.Account, err = a.account(ctx, o.Log.Secrets); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

func (a *Access) account(ctx context.Context, secrets *logging.Secrets) (saxo.Account, error) {
	if err := a.Ready(ctx); err != nil {
		return saxo.Account{}, err
	}
	account, err := a.Client.Account(ctx)
	if err != nil {
		return saxo.Account{}, err
	}
	secrets.Register("saxo.account_key", account.Key)
	secrets.Register("saxo.client_key", account.ClientKey)
	return account, nil
}

// Streamed is how a service follows Saxo's stream as the configuration has it: it adds what it wants to be told, and how often
// Saxo is to tell it.
func (a *Access) Streamed(c *config.Config, log *slog.Logger) stream.Options {
	seconds := func(name string, otherwise float64) time.Duration {
		return time.Duration(c.Number("trade.config.general.streaming."+name, otherwise) * float64(time.Second))
	}
	return stream.Options{
		Client: a.Client, Environment: a.Environment(), Account: a.Account, Log: log,
		AuthoriseEvery: seconds("reauth_interval_seconds", 900),
		RetryAfter:     seconds("reconnect_delay_seconds", 1),
		RetryAtMost:    seconds("max_reconnect_delay_seconds", 30),
	}
}

// Close ends the connections to Saxo, once a renewal of the login under way is written.
func (a *Access) Close() {
	a.Client.Close()
	a.Login.Close()
}
