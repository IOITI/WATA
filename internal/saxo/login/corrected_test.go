package login

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// living is a service's login over a table and an endpoint of its own.
type living struct {
	*Login
	rows   *table
	saxo   *endpoint
	said   func() []string
	folder string
}

// lives makes one whose row holds tokens given so long ago, by Saxo's answers in order.
func lives(t *testing.T, ago time.Duration, given ...answer) *living {
	t.Helper()
	keys, begun := aView(t, "trader"), time.Now()
	sealed := func(kind, value string) *pyjson.Object {
		read, err := pyjson.UnmarshalString(value)
		if err != nil {
			t.Fatal(err)
		}
		envelope, err := seal("saxo.live."+kind, read.(*pyjson.Object), keys)
		if err != nil {
			t.Fatal(err)
		}
		return envelope
	}
	log, said := newLines()
	l := &living{rows: &table{begun: begun, seal: sealed}, saxo: &endpoint{t: t, given: given, begun: begun}, said: said, folder: t.TempDir()}
	l.rows.row = &row{generation: 7, sealed: sealed("tokens", tokensOf("row", ago))}
	c := settled(t, "live", l.folder, pyjson.Obj("AppKey", made.key, "AppSecret", made.secret))
	var err error
	l.Login, err = New(c, Options{
		Role: "trader", Credentials: &vault.Credentials{}, Keys: keys, Rows: l.rows, Log: &logging.Log{Logger: log, Secrets: &logging.Secrets{}},
		Say: func(context.Context, string) error { return nil }, Variable: func(string) string { return made.redirect },
	})
	if err != nil {
		t.Fatal(err)
	}
	l.server.address, l.server.dial = "http://saxo.test/token", l.saxo.dial
	return l
}

func tokensOf(name string, ago time.Duration) string {
	return fmt.Sprintf(`{"access_token": "access-%s", "expires_in": 1200, "refresh_token": "refresh-%s", "refresh_token_expires_in": 3600, "date_saved": "%s"}`,
		name, name, pytime.ISONaive(time.Now().UTC().Add(-ago)))
}

func gives(name string) answer {
	return answer{Status: 201, Type: "application/json", Body: strings.Split(tokensOf(name, 0), `, "date_saved"`)[0] + "}"}
}

var refuses = answer{Status: 400, Type: "application/json", Body: `{"error": "invalid_grant"}`}

// is checks the token it gives now.
func (l *living) is(t *testing.T, when, want string) {
	t.Helper()
	if token, err := l.Token(t.Context()); token != want || err != nil {
		t.Errorf("%s: it gives %q (%v), and not %q", when, token, err, want)
	}
}

func TestATokenSaxoRefusedBeforeItsHourIsReplaced(t *testing.T) {
	const minute = time.Minute
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, minute, gives("1"), gives("2"))
		l.is(t, "at first", "access-row")
		l.Distrust("another")
		l.is(t, "once Saxo refused one it does not have", "access-row")
		time.Sleep(minute)
		l.Distrust("access-row")
		l.is(t, "once Saxo refused it", "access-1")
		l.is(t, "then", "access-1")
		l.Distrust("access-1") // Saxo refuses them all for now: a renewal for each request would not help
		l.is(t, "refused again at once", "access-1")
		time.Sleep(minute)
		l.Distrust("access-1")
		l.is(t, "a minute later", "access-2")
		if len(l.saxo.asked) != 2 || l.rows.row.generation != 9 {
			t.Errorf("Saxo was asked %v, and the row is of generation %d", l.saxo.asked, l.rows.row.generation)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, minute)
		l.is(t, "at first", "access-row")
		l.rows.row = &row{generation: 8, sealed: l.rows.seal("tokens", tokensOf("theirs", 0))}
		l.Distrust("access-row")
		l.is(t, "once another service renewed it", "access-theirs")
	})
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, minute, gives("code"))
		l.is(t, "at first", "access-row")
		l.rows.code = &written{Code: "code-0"}
		l.Distrust("access-row")
		l.is(t, "once someone logged in again", "access-code")
		if len(l.saxo.asked) != 1 || !strings.Contains(l.saxo.asked[0].form, "code=code-0") {
			t.Errorf("Saxo was asked %v", l.saxo.asked)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, minute, refuses, gives("code"))
		l.is(t, "at first", "access-row")
		l.Distrust("access-row")
		l.is(t, "when Saxo gives no other", "access-row") // it may take it again
		if !strings.Contains(l.Refused(), "invalid_grant") {
			t.Errorf("the login is said to be well: %q", l.Refused()) // and no new position is taken
		}
		l.rows.code = &written{Code: "code-0"}
		l.is(t, "before a minute", "access-row")
		time.Sleep(minute)
		l.Distrust("access-row")
		l.is(t, "once someone logged in again", "access-code")
		if l.Refused() != "" {
			t.Errorf("it is still said to be refused: %s", l.Refused())
		}
	})
}

func TestACodeIsTakenOnceARenewalIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 20*time.Minute, refuses, refuses, gives("code")) // its hour is over, that of the other token is not
		if token, err := l.Token(t.Context()); err == nil || err.Error() != "Failed to renew token" {
			t.Errorf("it gives %q, %v", token, err)
		}
		l.rows.code = &written{Code: "code-0"}
		l.is(t, "once someone logged in again", "access-code")
	})
	synctest.Test(t, func(t *testing.T) { // a code is good for one use: it is kept for when Saxo answers
		l := lives(t, 20*time.Minute, answer{Status: 503}, answer{}, answer{Status: 502}, gives("1"))
		l.rows.code = &written{Code: "code-0"}
		if token, err := l.Token(t.Context()); err == nil || l.rows.code == nil {
			t.Errorf("while Saxo does not answer, it gives %q, and the code is there: %t", token, l.rows.code != nil)
		}
		l.is(t, "once it does", "access-1")
	})
}

func TestARenewalWhoseAnswerCannotBeReadIsSaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 20*time.Minute, answer{Status: 201, Type: "text/html", Body: "<html>"})
		if _, err := l.Token(t.Context()); err == nil || !strings.Contains(l.Refused(), "no tokens that can be read") || l.rows.row.refusal != l.Refused() || len(l.saxo.asked) != 1 {
			t.Errorf("%v: %q is said, %v is written, Saxo was asked %d times", err, l.Refused(), l.rows.row.refusal, len(l.saxo.asked))
		}
	})
}

// The database lost and the disk full: Saxo took the token before for these, which are lost with the service that has them.
func TestTokensThatCanBeWrittenNowhereAreUsedAndWrittenLater(t *testing.T) {
	aside := func(l *living) string { return filepath.Join(l.folder, "token_spool.json.tmp") }
	full := func(t *testing.T, l *living) {
		for n := range 1000 {
			l.rows.lost = append(l.rows.lost, n+2) // once Saxo is asked, the row having been read
		}
		if err := os.Mkdir(aside(l), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, back := range map[string]func(l *living) error{
		"the database is back": func(l *living) error { l.rows.alone(func() { l.rows.lost = nil }); return nil },
		"the disk is":          func(l *living) error { return os.Remove(aside(l)) },
		"the service ends":     func(l *living) error { l.rows.alone(func() { l.rows.lost = nil }); l.Close(); return nil },
	} {
		synctest.Test(t, func(t *testing.T) {
			l := lives(t, 20*time.Minute, gives("1"), gives("2"))
			full(t, l)
			l.is(t, name, "access-1")
			l.is(t, name, "access-1")
			if name == "the disk is" { // and longer than their hour
				time.Sleep(20 * time.Minute)
				l.is(t, name, "access-2")
				if !strings.Contains(l.saxo.asked[1].form, "refresh_token=refresh-1") {
					t.Errorf("Saxo was asked %v", l.saxo.asked)
				}
			}
			if err := back(l); err != nil {
				t.Fatal(err)
			}
			if name != "the service ends" {
				time.Sleep(2 * writtenEvery)
			}
			kept := l.spooled()
			var written row
			l.rows.alone(func() { written = *l.rows.row })
			if name != "the disk is" {
				value, err := l.open(l.tokensName(), written.sealed)
				if err != nil || written.generation != 8 {
					t.Fatalf("%s: %v, generation %d", name, err, written.generation)
				}
				kept = &tokens{said: value}
			}
			if kept == nil || kept.said.Get("access_token") != map[bool]string{true: "access-2", false: "access-1"}[name == "the disk is"] || l.isUnwritten() {
				t.Errorf("%s: %v is kept", name, kept)
			}
			l.Close()
			if _, err := os.Stat(aside(l)); name != "the disk is" && errors.Is(err, os.ErrNotExist) {
				t.Error("the disk was not full")
			}
			time.Sleep(writtenEvery)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 20*time.Minute, gives("1"))
		full(t, l)
		l.is(t, "nothing comes back", "access-1")
		l.Close()
		if lines := strings.Join(l.said(), "\n"); !strings.Contains(lines, "someone will have to log in again") {
			t.Error(lines)
		}
		time.Sleep(writtenEvery)
	})
}

// The row put back from a dump, of a generation long past, and the disk full: nothing takes the tokens, which are renewed
// all the same once their hour is over.
func TestTokensThatNothingTakesAreRenewedAllTheSame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 20*time.Minute, gives("1"), gives("2"))
		for n := range 4 {
			l.rows.lost = append(l.rows.lost, n+2)
		}
		if err := os.Mkdir(filepath.Join(l.folder, "token_spool.json.tmp"), 0o700); err != nil {
			t.Fatal(err)
		}
		l.is(t, "first", "access-1")
		l.rows.alone(func() { l.rows.lost, l.rows.row.generation = nil, 3 })
		time.Sleep(20 * time.Minute)
		l.is(t, "over a row of long before", "access-2")
		if !l.isUnwritten() || len(l.saxo.asked) != 2 || !strings.Contains(l.saxo.asked[1].form, "refresh_token=refresh-1") {
			t.Errorf("something took them, or Saxo was asked %v", l.saxo.asked)
		}
		l.Close()
		time.Sleep(writtenEvery)
	})
}

// stuck is a database that takes a question and never answers it.
type stuck struct{ Rows }

func (stuck) SaxoTokens(ctx context.Context, _ string) (postgres.SaxoTokens, error) {
	<-ctx.Done()
	return postgres.SaxoTokens{}, ctx.Err()
}

func (stuck) RenewSaxoTokens(ctx context.Context, _ string, _ int64, _ postgres.RenewedTokens) (bool, error) {
	<-ctx.Done()
	return false, ctx.Err()
}

func TestAStopWaitsForADatabaseThatDoesNotAnswerNoLongerThanItSays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 20*time.Minute, gives("1"))
		l.rows.lost = []int{2, 3, 4}
		aside := filepath.Join(l.folder, "token_spool.json.tmp")
		if err := os.Mkdir(aside, 0o700); err != nil {
			t.Fatal(err)
		}
		l.is(t, "first", "access-1")
		l.rows.alone(func() { l.Login.rows = stuck{l.rows} })
		if err := os.Remove(aside); err != nil {
			t.Fatal(err)
		}
		begun := time.Now()
		l.Close()
		if took := time.Since(begun); took != writtenAtLast || l.isUnwritten() || l.spooled() == nil {
			t.Errorf("the stop took %s, and the tokens are kept nowhere: %v", took, l.isUnwritten())
		}
		time.Sleep(writtenEvery)
	})
}
