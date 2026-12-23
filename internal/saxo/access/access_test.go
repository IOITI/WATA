package access

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

// Nothing of these tests leaves the machine: what would be asked of Saxo itself, over HTTPS, goes to a proxy that is not there.
func TestMain(m *testing.M) {
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	_ = os.Unsetenv("NO_PROXY")
	_ = os.Unsetenv("no_proxy")
	os.Exit(m.Run())
}

func TestNothingLeavesTheMachine(t *testing.T) {
	_, o, _, _ := service(t, http.StatusOK, "")
	_, err := open(t.Context(), saxo.Environment{Name: saxo.Live, API: "https://saxo.invalid/"}, o)
	if stopped := (*net.OpError)(nil); !errors.As(err, &stopped) || stopped.Op != "proxyconnect" {
		t.Fatalf("a request to another machine gave %v", err)
	}
}

// row holds the login's tokens, and is asked for nothing else.
type row struct {
	login.Rows
	tokens postgres.SaxoTokens
}

func (r row) SaxoTokens(context.Context, string) (postgres.SaxoTokens, error) { return r.tokens, nil }

// service is one with a login that is good for a while, and Saxo as it finds it: one answer to every request.
func service(t *testing.T, status int, body string) (at saxo.Environment, o Options, asked, connected *atomic.Int64) {
	t.Helper()
	c, err := config.Load("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	c.Lay("authentication.persistant.token_path", filepath.Join(folder, "saxo_auth", "persist_token.json"))
	if _, err := vault.MakeKeys(folder, vault.SaxoReaders); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, "trader"), filepath.Join(folder, "own")); err != nil {
		t.Fatal(err)
	}
	keys := vault.Keys{Folder: folder}
	readers, _, err := keys.For(vault.SaxoReaders)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := vault.Seal("saxo.live.tokens", pyjson.Obj(
		"access_token", "the.token", "expires_in", 1200, "refresh_token", "another", "refresh_token_expires_in", 3600,
		"date_saved", pytime.ISONaive(pytime.Now())), readers)
	if err != nil {
		t.Fatal(err)
	}

	asked, connected = &atomic.Int64{}, &atomic.Int64{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/openapi/port/v1/accounts/me" || r.Header.Get("Authorization") != "Bearer the.token" {
			t.Errorf("%s was asked with %q", r.URL, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			connected.Add(1)
		case http.StateClosed:
			connected.Add(-1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return saxo.Environment{Name: saxo.Live, API: server.URL + "/"}, Options{
		Reader: &vault.Reader{Role: "trader", Keys: keys, Config: c}, Credentials: &vault.Credentials{},
		Rows: row{tokens: postgres.SaxoTokens{Sealed: sealed, Generation: 4}},
		Log:  &logging.Log{Logger: slog.New(slog.DiscardHandler), Secrets: &logging.Secrets{}},
	}, asked, connected
}

// left waits for the connections to be closed, which the server hears of a moment later.
func left(t *testing.T, connected *atomic.Int64) {
	t.Helper()
	for since := time.Now(); connected.Load() > 0; time.Sleep(time.Millisecond) {
		if time.Since(since) > 5*time.Second {
			t.Fatalf("%d connections are still open", connected.Load())
		}
	}
}

func TestAServiceComesIn(t *testing.T) {
	at, o, asked, connected := service(t, http.StatusOK, `{"Data": [
		{"AccountId": "1/2EUR", "AccountKey": "AbCdEf-1234==", "ClientId": "12", "ClientKey": "GhIjKl-5678=="},
		{"AccountId": "2/2EUR", "AccountKey": "another", "ClientId": "12", "ClientKey": "GhIjKl-5678=="}]}`)
	a, err := open(t.Context(), at, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := (saxo.Account{ID: "1/2EUR", Key: "AbCdEf-1234==", ClientID: "12", ClientKey: "GhIjKl-5678=="}); a.Account != want || asked.Load() != 1 {
		t.Errorf("the account is %+v, after %d requests", a.Account, asked.Load())
	}
	if said := o.Log.Secrets.Redact("opened AbCdEf-1234== of GhIjKl-5678== with the.token"); strings.ContainsAny(said, "=") || strings.Contains(said, "the.token") {
		t.Errorf("a line of the log says %q", said)
	}
	if token, _, err := a.Token(t.Context()); token != "the.token" || err != nil {
		t.Errorf("the token is %q, %v", token, err)
	}
	a.Close()
	left(t, connected)
}

func TestAServiceThatCannotComeInLeavesNothingOpen(t *testing.T) {
	refused := errors.New("this program may ask nothing")
	for name, one := range map[string]struct {
		status  int
		body    string
		allowed func(method, path string) error
		is      func(err error) bool
		asked   int64
	}{
		"no account":  {200, `{"Data": []}`, nil, func(err error) bool { return errors.Is(err, saxo.ErrNoAccount) }, 1},
		"no answer":   {200, ``, nil, func(err error) bool { return err.Error() == "'NoneType' object is not subscriptable" }, 1},
		"refused":     {403, `{"Message": "no"}`, nil, func(err error) bool { return saxo.Kind(err) == saxo.KindRefused }, 1},
		"not allowed": {200, `{}`, func(string, string) error { return refused }, func(err error) bool { return errors.Is(err, refused) }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			at, o, asked, connected := service(t, one.status, one.body)
			o.Allowed = one.allowed
			if a, err := open(t.Context(), at, o); a != nil || err == nil || !one.is(err) || asked.Load() != one.asked {
				t.Errorf("it gave %v, %v after %d requests", a, err, asked.Load())
			}
			left(t, connected)
		})
	}
	_, o, _, _ := service(t, http.StatusOK, "")
	o.Reader.Config.Lay("saxo_auth.env", "demo")
	if a, err := Open(t.Context(), o); a != nil || err == nil || err.Error() != "saxo_auth.env must be one of live, simulation" {
		t.Errorf("accounts nobody knows gave %v, %v", a, err)
	}
	o.Reader.Config.Lay("saxo_auth.env", "live")
	o.Reader.Keys = vault.Keys{Folder: t.TempDir()}
	if a, err := Open(t.Context(), o); a != nil || err == nil || !strings.HasPrefix(err.Error(), "The trader service has no key") {
		t.Errorf("a service without its key gave %v, %v", a, err)
	}
}

func TestALoginIsClosedWithTheRest(t *testing.T) {
	_, o, _, _ := service(t, http.StatusOK, "")
	in, err := login.New(o.Reader.Config, login.Options{Role: "trader", Keys: o.Reader.Keys, Rows: row{}, Credentials: o.Credentials, Log: o.Log})
	if err != nil {
		t.Fatal(err)
	}
	(&Access{Client: saxo.NewClient(saxo.Options{Tokens: in, Log: o.Log.Logger}), Login: in}).Close()
	if _, err := in.Token(t.Context()); err == nil || err.Error() != "The login to Saxo is closed: the service is stopping" {
		t.Errorf("a login closed gave %v", err)
	}
}
