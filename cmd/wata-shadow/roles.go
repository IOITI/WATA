package main

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/monitor"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/shadow"
	"github.com/IOITI/wata/internal/trader"
	"github.com/IOITI/wata/internal/vault"
)

// exchange logs in as a shadow does: with the token the live services keep, which it never renews.
func exchange(ctx context.Context, b *shadow.Beside) (*shadow.Exchange, saxo.Account, saxo.Environment, *vault.Reader, *vault.Credentials, error) {
	fail := func(err error) (*shadow.Exchange, saxo.Account, saxo.Environment, *vault.Reader, *vault.Credentials, error) {
		return nil, saxo.Account{}, saxo.Environment{}, nil, nil, err
	}
	environment, err := saxo.EnvironmentOf(b.Config)
	if err != nil {
		return fail(err)
	}
	reader := program.Credentials(b.Role.Name, b.Live, b.Config, b.Log)
	reader.Keys = b.Keys
	credentials, err := reader.Read(ctx)
	if err != nil {
		return fail(err)
	}
	tokens := shadow.Tokens{Rows: b.Live, Environment: environment.Name, Role: b.Role.Name, Keys: b.Keys}
	e := shadow.NewExchange(environment, tokens, b.Budget, b.Note, b.Log.Logger)
	account, err := e.Account(ctx)
	if err != nil {
		e.Close()
		return fail(err)
	}
	b.Log.Secrets.Register("saxo.account_key", account.Key)
	b.Log.Secrets.Register("saxo.client_key", account.ClientKey)
	return e, account, environment, reader, credentials, nil
}

// lapses is what the trader's watch reads of the login: a shadow renews none, so it is never refused one.
type lapses struct {
	rows        *postgres.DB
	environment string
}

func (lapses) Refused() string { return "" }

func (l lapses) Lapses(ctx context.Context) (time.Time, error) {
	row, _, err := l.rows.SaxoLogin(ctx, l.environment)
	return row.RefreshEndsAt, err
}

func runTrader(ctx context.Context, b *shadow.Beside) error {
	e, account, environment, reader, credentials, err := exchange(ctx, b)
	if err != nil {
		return err
	}
	defer e.Close()
	return trader.Serve(ctx, b.Config, b.Version, trader.Given{
		Saxo: e, Account: account, Login: lapses{b.Live, environment.Name}, Turbos: finder.New(b.Config, e, account, b.Log.Logger),
		Rows: b.Own, Say: b.Say,
		Hand: func(_ context.Context, positionID, reason string) bool {
			b.Note("handover", positionID+" "+reason)
			return true
		},
		Token: reader.WebTokens(credentials).Internal, Beat: b.Own.Beat,
	}, b.Log)
}

// watched are the monitor's tables: its own requests are written in the shadow's, but what was bought and why a position
// was sold are read where the live services wrote them.
type watched struct {
	*postgres.DB
	live *postgres.DB
}

func (w watched) Purchases(ctx context.Context, orderIDs []string) (map[string]postgres.Purchase, error) {
	return w.live.Purchases(ctx, orderIDs)
}

func (w watched) SaleReasons(ctx context.Context, positionIDs []string) (map[string]string, error) {
	return w.live.SaleReasons(ctx, positionIDs)
}

func runMonitor(ctx context.Context, b *shadow.Beside) error {
	e, account, environment, _, _, err := exchange(ctx, b)
	if err != nil {
		return err
	}
	defer e.Close()
	return monitor.Serve(ctx, b.Config, b.Version, monitor.Given{
		Saxo: e, Account: account, Stream: e, Environment: environment, Rows: watched{b.Own, b.Live}, Say: b.Say,
		Index: rabbit.FromConfig(b.Config, b.Log.Logger), Beat: b.Own.Beat,
	}, b.Log)
}
