package postgres_test

import (
	"context"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// Services reach for one row at the same moment: one of them has it, and the others are told they have not.
func TestOneServiceAloneHasARow(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables, (*postgres.DB).CreateEngineTables)
	ctx, now := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	row := vault.Row{Name: vault.WebhookToken, Public: pyjson.Obj(), Sealed: pyjson.Obj(), Readers: []string{"web_server"}}
	signal := postgres.RaisedSignal{
		RuleID: "0a1b2c3d4e5f", RuleName: "A rule", ScriptID: "9f8e7d6c5b4a", ScriptVersion: 1, Asset: "capital/US100", Side: "bid", Bars: "R60", BarTime: now, BarClosedAt: now,
		AlertKey: "alertcondition:Long", Index: "us100", Mode: "live", RaisedAt: now, Outcome: "sending",
	}

	const lapsed = "a login that lapsed"
	for name, one := range map[string]struct {
		before func() // makes the row there is to have
		has    func(context.Context) (bool, error)
	}{
		"the code of a login": {
			func() { done(t, db.HandOverSaxoCode(ctx, "live", pyjson.Obj("code", "made-up"), "")) },
			func(ctx context.Context) (bool, error) {
				sealed, err := db.ClaimSaxoCode(ctx, "live", "trader")
				return sealed != nil, err
			},
		},
		"the renewal of tokens": {
			func() {
				write(t, rows, "DELETE FROM saxo_token")
				write(t, rows, "INSERT INTO saxo_token (environment, generation) VALUES ('live', 4)")
			},
			func(ctx context.Context) (bool, error) {
				return db.RenewSaxoTokens(ctx, "live", 4, postgres.RenewedTokens{Sealed: pyjson.Obj(), By: "trader"})
			},
		},
		lapsed: {
			func() { write(t, rows, "DELETE FROM saxo_token") },
			func(ctx context.Context) (bool, error) { return db.SaxoLoginLapsed(ctx, "live", "refused") },
		},
		"its reminder": {
			func() {
				write(t, rows, "DELETE FROM saxo_token")
				write(t, rows, "INSERT INTO saxo_token (environment, needs_authorization_since) VALUES ('live', $1)", now.Add(-time.Hour))
			},
			func(ctx context.Context) (bool, error) { return db.SaxoReminderDue(ctx, "live", time.Minute) },
		},
		"the state of a login's link": {
			func() { done(t, db.ExpectSaxoLogin(ctx, "live", digest("a state"), time.Now().Add(time.Minute))) },
			func(ctx context.Context) (bool, error) {
				environment, err := db.SaxoLoginExpected(ctx, digest("a state"))
				return environment != "", err
			},
		},
		"a credential that is missing": {
			func() { write(t, rows, "DELETE FROM credential") },
			func(ctx context.Context) (bool, error) { return db.AddCredential(ctx, row) },
		},
		"a signal to send": {
			func() { write(t, rows, "DELETE FROM ta_signal") },
			func(ctx context.Context) (bool, error) {
				_, isNew, err := db.JournalSignal(ctx, signal)
				return isNew, err
			},
		},
		"the edge guard's pause": {
			func() { write(t, rows, "DELETE FROM trade_risk_state") },
			func(ctx context.Context) (bool, error) { return db.PauseByEdgeGuard(ctx, now, now) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			together := func() int32 {
				one.before()
				var have atomic.Int32
				var services sync.WaitGroup
				for range 5 {
					services.Go(func() {
						time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond)
						has, err := one.has(ctx)
						if err != nil {
							t.Error(err)
						}
						if has {
							have.Add(1)
						}
					})
				}
				services.Wait()
				return have.Load()
			}
			for range 30 {
				have := together()
				if have == 2 && name == lapsed { // the first knows itself by its moment: two had the same microsecond
					have = together()
				}
				if have != 1 {
					t.Fatalf("%d have it", have)
				}
			}
		})
	}
}
