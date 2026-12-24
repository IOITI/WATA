package login

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

func options(keys vault.Keys, rows Rows) (Options, func() []string) {
	log, said := newLines()
	return Options{
		Role: "trader", Credentials: &vault.Credentials{}, Keys: keys, Rows: rows, Log: &logging.Log{Logger: log, Secrets: &logging.Secrets{}},
		Say: func(context.Context, string) error { return nil }, Variable: func(string) string { return "" },
	}, said
}

// A service that could not log in does not start: it is better said then than at the first order.
func TestALoginThatCouldNotServeIsNotMade(t *testing.T) {
	keys, app := aView(t, "trader"), pyjson.Obj("AppKey", made.key, "AppSecret", made.secret)
	fails := func(environment, folder string, keys vault.Keys, why string) {
		t.Helper()
		o, _ := options(keys, &table{})
		if _, err := New(settled(t, environment, folder, app), o); err == nil || !strings.HasPrefix(err.Error(), why) {
			t.Errorf("it is refused by %v, not by %q", err, why)
		}
	}
	fails("demo", t.TempDir(), keys, "saxo_auth.env must be one of live, simulation")
	fails("live", t.TempDir(), vault.Keys{Folder: t.TempDir()}, "The trader service has no key to open Saxo's tokens with")

	former := t.TempDir()
	if err := os.WriteFile(filepath.Join(former, "persist_token.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fails("live", former, keys, "Saxo's tokens are still in the file "+former)

	folder := filepath.Join(t.TempDir(), "not", "there")
	o, _ := options(keys, &table{})
	if _, err := New(settled(t, "live", folder, app), o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("the folder of the lock: %v", err)
	}
}

func TestTheCodeOfALoginIsForEachServiceThatLogsIn(t *testing.T) {
	root := t.TempDir()
	if _, err := vault.MakeKeys(root, vault.SaxoReaders); err != nil {
		t.Fatal(err)
	}
	keys := viewOf(t, root, "trader")
	sealed, err := SealCode("simulation", "a code", keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range vault.SaxoReaders {
		private, err := viewOf(t, root, role).Private()
		if err != nil {
			t.Fatal(err)
		}
		opened, err := vault.Open("saxo.simulation.code", sealed, role, private)
		if code, _ := opened.(*pyjson.Object); err != nil || code.Get("code") != "a code" {
			t.Errorf("the %s reads %v, %v", role, opened, err)
		}
	}
	missing, err := filepath.Glob(filepath.Join(root, "public", "price_recorder*"))
	if err != nil || len(missing) != 1 || os.Remove(missing[0]) != nil {
		t.Fatal(missing, err)
	}
	if _, err := SealCode("simulation", "a code", keys); named(err) != "KeyProblem: No public key for price_recorder" {
		t.Errorf("one that a service could not read: %v", err)
	}
}

// slowly is a login whose token is at its end, and whose server takes some time to give another.
func slowly(t *testing.T, takes time.Duration) (*Login, *table) {
	t.Helper()
	keys := aView(t, "trader")
	sealed := func(_, access string) *pyjson.Object {
		tokens := pyjson.Obj("access_token", access, "expires_in", int64(1200), "refresh_token", "spent", "refresh_token_expires_in", int64(3600))
		tokens.Set(savedAt, pytime.ISONaive(pytime.Now()))
		sealed, err := seal("saxo.live.tokens", tokens, keys)
		if err != nil {
			t.Fatal(err)
		}
		return sealed
	}
	rows := &table{begun: time.Now(), row: &row{generation: 4, sealed: sealed("tokens", "old")}, seal: sealed}
	time.Sleep(19 * time.Minute)
	o, _ := options(keys, rows)
	l, err := New(settled(t, "live", t.TempDir(), pyjson.Obj("AppKey", made.key, "AppSecret", made.secret)), o)
	if err != nil {
		t.Fatal(err)
	}
	e := &endpoint{t: t, begun: time.Now(), after: takes, given: []answer{{Status: 201, Type: "application/json",
		Body: `{"access_token": "new", "expires_in": 1200, "refresh_token": "next", "refresh_token_expires_in": 3600}`}}}
	l.server.address, l.server.dial = "http://saxo.test/token", e.dial
	return l, rows
}

// Once Saxo is asked, the tokens before are of no use: those it gives are written, whoever asked for them gone or not.
func TestAStopWaitsForTheTokensOnTheirWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, rows := slowly(t, 3*time.Second)
		ctx, leave := context.WithCancel(t.Context())
		given := make(chan string, 1)
		go func() {
			token, err := l.Token(ctx)
			given <- token + named(err)
		}()
		time.Sleep(time.Second)
		leave()
		l.Close()
		if rows.row.generation != 5 {
			t.Errorf("the service stopped, and the row is of the generation %d", rows.row.generation)
		}
		if got := <-given; got != "new" {
			t.Errorf("it is given %q", got)
		}
		if token, err := l.Token(t.Context()); token != "new" || err != nil {
			t.Errorf("the token in hand is %q, %v", token, err)
		}
		time.Sleep(20 * time.Minute)
		if _, err := l.Token(t.Context()); err == nil || err.Error() != "The login to Saxo is closed: the service is stopping" {
			t.Errorf("a renewal begins after the stop: %v", err)
		}
	})
}

// While another service has the login, whoever asks for a token waits, and is given the one the other renewed: Saxo is not
// asked twice with one refresh token.
func TestTheLockOfAnotherServiceIsWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, rows := slowly(t, time.Second)
		other, err := os.Create(filepath.Join(l.folder, ".token_refresh.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		held := int(other.Fd())
		if err := syscall.Flock(held, syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		ctx, leave := context.WithTimeout(t.Context(), 5*time.Second)
		defer leave()
		if token, err := l.Token(ctx); token != "" || !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != 5*time.Second {
			t.Errorf("one that waits no longer is given %q, %v after %v", token, err, time.Since(began))
		}
		rows.renewed = []written{{At: int64(rows.now()) + 5, Tokens: "the other's"}}
		time.AfterFunc(7*time.Second, func() { _ = syscall.Flock(held, syscall.LOCK_UN) })
		token, err := l.Token(t.Context())
		if waited := time.Since(began); token != "the other's" || err != nil || waited < 12*time.Second || waited > 12*time.Second+lockLookedFor {
			t.Errorf("it is given %q, %v after %v", token, err, waited)
		}
		if asked := fmt.Sprint(rows.done); asked != "[[read] [read] [read]]" {
			t.Errorf("the database was asked %s", asked) // a login that is being renewed has not lapsed
		}
	})
}

// lapsing is a database asked for nothing but when a login ends.
type lapsing struct {
	Rows
	ends time.Time
}

func (l lapsing) SaxoLogin(context.Context, string) (postgres.SaxoLogin, bool, error) {
	return postgres.SaxoLogin{RefreshEndsAt: l.ends}, !l.ends.IsZero(), nil
}

func TestALapseFoundAsTheServiceStopsIsSaid(t *testing.T) {
	o, _ := options(aView(t, "trader"), &table{})
	var said []string
	o.Say = func(ctx context.Context, text string) error {
		said = append(said, text)
		return ctx.Err()
	}
	l, err := New(settled(t, "live", t.TempDir(), nil), o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	if err := l.sayLapsed(ctx, true); err != nil || len(said) != 1 || !l.tell(ctx, "again") {
		t.Errorf("it says %q: %v", said, err)
	}
}

func TestWhenALoginLapses(t *testing.T) {
	keys, folder := aView(t, "trader"), t.TempDir()
	for _, ends := range []time.Time{{}, time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)} {
		o, _ := options(keys, lapsing{ends: ends})
		l, err := New(settled(t, "live", folder, nil), o)
		if err != nil {
			t.Fatal(err)
		}
		if at, err := l.Lapses(t.Context()); !at.Equal(ends) || err != nil {
			t.Errorf("it lapses at %v, not at %v: %v", at, ends, err)
		}
	}
	o, _ := options(keys, &table{})
	l, err := New(settled(t, "live", folder, nil), o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Lapses(t.Context()); named(err) != "TokenStoreUnavailable: nobody asked" {
		t.Errorf("the database lost, it is said to lapse by %q", named(err))
	}
}
