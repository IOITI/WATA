// Package access is a service's way into Saxo: the login it shares with the others, the client that asks with it, and the
// account WATA trades on.
package access

import (
	"context"
	"errors"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

// ErrNoAccount is a login Saxo gives no account for, in the words the services always had for it.
var ErrNoAccount = errors.New("list index out of range")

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
	accounts, err := a.Accounts(ctx)
	if err != nil {
		return saxo.Account{}, err
	}
	if len(accounts) == 0 {
		return saxo.Account{}, ErrNoAccount
	}
	secrets.Register("saxo.account_key", accounts[0].Key)
	secrets.Register("saxo.client_key", accounts[0].ClientKey)
	return accounts[0], nil
}

// Close ends the connections to Saxo, once a renewal of the login under way is written.
func (a *Access) Close() {
	a.Client.Close()
	a.Login.Close()
}
