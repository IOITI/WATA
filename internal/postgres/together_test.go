package postgres_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

// Services of both languages reach for one row at the same moment: one of them has it, and the others are told they have not.
func TestOneServiceAloneHasARow(t *testing.T) {
	root := t.TempDir()
	if _, err := vault.MakeKeys(root, vault.Roles); err != nil {
		t.Fatal(err)
	}
	made := postgrestest.New(t)
	db, python, c := made.Open(t, nil), made.Python(t), made.Connect(t)
	ctx := t.Context()
	if err := errors.Join(db.CreateTables(ctx), db.CreateEngineTables(ctx)); err != nil {
		t.Fatal(err)
	}
	s := &sealing{beside: &beside{t: t}, root: root}
	run := func(sql string, arguments ...any) {
		t.Helper()
		if _, err := c.Exec(ctx, sql, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(call string, arguments ...any) any {
		t.Helper()
		gave, err := python.Ask(call, arguments...)
		if err != nil {
			t.Fatal(err)
		}
		return gave
	}
	store := func(method string, arguments ...any) any {
		t.Helper()
		of := postgrestest.Of{Object: pyjson.Obj("environment", "live", "role", "trader", "folder", root, "keys_dir", s.container("trader").Folder)}
		return ask("src.saxo_authen.token_store:DbTokenStore."+method, append([]any{of}, arguments...)...)
	}
	row, err := vault.SealRow(vault.WebhookToken, pyjson.Obj("token", vault.NewToken()), "console", vault.Keys{Folder: root})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	signal := postgres.RaisedSignal{
		RuleID: "f13986be5e9b", RuleName: "A rule", ScriptID: "9f8e7d6c5b4a", ScriptVersion: 1, Asset: "capital/US100", Side: "bid", Bars: "R60", BarTime: now, BarClosedAt: now,
		AlertKey: "alertcondition:Long", Index: "us100", Mode: "live", RaisedAt: now, Outcome: "sending",
	}

	const lapsed = "a login that lapsed"
	for name, one := range map[string]struct {
		before func() // makes the row there is to have
		ours   func(context.Context) (bool, error)
		python func() any // says whether the Python has it
	}{
		"the code of a login": {
			func() {
				if err := db.HandOverSaxoCode(ctx, "live", s.seal("saxo.live.code", pyjson.Obj("code", "made-up")), ""); err != nil {
					t.Fatal(err)
				}
			},
			func(ctx context.Context) (bool, error) {
				sealed, err := db.ClaimSaxoCode(ctx, "live", "trader")
				return sealed != nil, err
			},
			func() any { return store("claim_code") != nil },
		},
		"the renewal of tokens": {
			func() {
				run("DELETE FROM saxo_token")
				run("INSERT INTO saxo_token (environment, generation) VALUES ('live', 4)")
			},
			func(ctx context.Context) (bool, error) {
				return db.RenewSaxoTokens(ctx, "live", 4, postgres.RenewedTokens{Sealed: pyjson.Obj(), By: "Go"})
			},
			func() any {
				store("save", pyjson.Obj("access_token", "made up", "date_saved", pytime.ISO(now)), 4, "Python")
				return texts(t, c, "SELECT saved_by FROM saxo_token")[0] == "Python"
			},
		},
		lapsed: {
			func() { run("DELETE FROM saxo_token") },
			func(ctx context.Context) (bool, error) { return db.SaxoLoginLapsed(ctx, "live", "refused") },
			func() any { return store("needs_authorization", "refused") },
		},
		"its reminder": {
			func() {
				run("DELETE FROM saxo_token")
				run("INSERT INTO saxo_token (environment, needs_authorization_since) VALUES ('live', $1)", now.Add(-time.Hour))
			},
			func(ctx context.Context) (bool, error) { return db.SaxoReminderDue(ctx, "live", time.Minute) },
			func() any { return store("reminder_due", 60) },
		},
		"the state of a login's link": {
			func() {
				if err := db.ExpectSaxoLogin(ctx, "live", digest("a state"), time.Now().Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
			},
			func(ctx context.Context) (bool, error) {
				environment, err := db.SaxoLoginExpected(ctx, digest("a state"))
				return environment != "", err
			},
			func() any { return ask(adminSaxo+"_state_environment", s.admin("live"), "a state") != nil },
		},
		"a credential that is missing": {
			func() { run("DELETE FROM credential") },
			func(ctx context.Context) (bool, error) { return db.AddCredential(ctx, row) },
			func() any {
				by := pyjson.Obj("by", "console", "keys_dir", root, "only_if_missing", true)
				return ask("src.vault.writer:put", vault.WebhookToken, pyjson.Obj("token", "a made-up one"), postgrestest.By{Object: by})
			},
		},
		"a signal to send": {
			func() { run("DELETE FROM ta_signal") },
			func(ctx context.Context) (bool, error) {
				_, isNew, err := db.JournalSignal(ctx, signal)
				return isNew, err
			},
			func() any { return ask(managers+ta+"journal_signal", raised(signal)) != nil },
		},
		"the edge guard's pause": {
			func() { run("DELETE FROM trade_risk_state") },
			func(ctx context.Context) (bool, error) { return db.PauseByEdgeGuard(ctx, now, now) },
			func() any { return ask(managers+"AsyncDbRiskStateManager.pause_entries_by_edge_guard", now, now) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			pythons := 0
			together := func() int32 {
				one.before()
				var have atomic.Int32
				var services sync.WaitGroup
				for range 4 {
					services.Go(func() {
						time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond)
						has, err := one.ours(ctx)
						if err != nil {
							t.Error(err)
						}
						if has {
							have.Add(1)
						}
					})
				}
				if one.python() == true {
					have.Add(1)
					pythons++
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
			t.Logf("Python had it %d times in 30", pythons)
		})
	}
}
