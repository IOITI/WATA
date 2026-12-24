package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/engine"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/monitor"
	"github.com/IOITI/wata/internal/pine"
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

func (w watched) UnansweredPurchases(ctx context.Context, since time.Time) ([]postgres.Unanswered, error) {
	return w.live.UnansweredPurchases(ctx, since)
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
	following, done := context.WithCancel(context.WithoutCancel(ctx))
	var kept sync.WaitGroup
	results := shadow.FollowResults(b.Config.Text("logging.persistant.log_path", "."))
	kept.Go(func() { b.KeepSeen(following, results) })
	defer kept.Wait()
	defer done()
	return monitor.Serve(ctx, b.Config, b.Version, monitor.Given{
		Saxo: e, Account: account, Stream: e, Environment: environment, Rows: watched{b.Own, b.Live}, Say: b.Say,
		Index: rabbit.FromConfig(b.Config, b.Log.Logger), Beat: b.Own.Beat,
	}, b.Log)
}

// rulesFolder is where the live engine reads its rules and their scripts.
func rulesFolder() string {
	return cmp.Or(os.Getenv("WATA_TA_DIR"), pine.EngineFolder) // the variable is a test's
}

// runEngine runs the live rules on the feed's live tables. What it would send is answered as the web server takes it,
// and goes nowhere: its journal, in the shadow's tables, is what is compared.
func runEngine(ctx context.Context, b *shadow.Beside) error {
	var taken atomic.Int64
	return engine.Serve(ctx, b.Config, b.Version, engine.Given{
		DB: b.Own, Tell: b.Say, Folder: rulesFolder(),
		Token: func(context.Context) (string, error) { return "kept", nil },
		Ask: func(_ context.Context, request ask.Request) (*ask.Answer, error) {
			if strings.HasSuffix(request.URL, "/internal/signal") {
				b.Note("signal", "a signal is kept, not sent")
			}
			body := fmt.Sprintf(`{"signal_uuid":"shadow-%d"}`, taken.Add(1))
			return &ask.Answer{Status: http.StatusOK, Body: []byte(body)}, nil
		},
	}, b.Log)
}
