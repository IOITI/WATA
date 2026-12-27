// Package login is WATA's login to Saxo, which the services that talk to Saxo share.
//
// Saxo gives two tokens: that of the requests, good for twenty minutes, and one to ask for both again with, good for an
// hour and for one use. They are a row of the database, sealed for those services, and one of them at a time renews them:
// under a file lock in the folder they all mount, over the generation of the row it read. Python and Go hold the same lock
// and write the same row. Tokens the database does not take are kept in a file beside the lock, the spool: those before
// them are of no use any more.
//
// A login that has lapsed is opened again by the operator alone, with a code of Saxo's, handed over from the admin's page
// or by watasaxoauth on the server: one of the services takes it and has it turned into tokens.
package login

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/vault"
)

const (
	// A lapsed login: how long whoever asks for a token waits for a code, how often one is looked for, and how often the
	// operator is told again.
	codeWaited    = 5 * time.Minute
	codeLookedFor = 5 * time.Second
	remindedEvery = 30 * time.Minute
	// lockLookedFor is how often the lock is tried while another service holds it.
	lockLookedFor = 20 * time.Millisecond
	// distrustedEvery is how long a token is used after another was asked for in the place of one Saxo refused: it may refuse
	// them all for a while.
	distrustedEvery = time.Minute
	// writtenEvery is how often tokens that were written nowhere are tried again, and writtenAtLast how long they are at the
	// service's end.
	writtenEvery  = 5 * time.Second
	writtenAtLast = 5 * time.Second
	// toldWithin is how long RabbitMQ has to take what is said to the operator.
	toldWithin = 15 * time.Second
)

// Rows are the login's rows in the database, those of a postgres.DB.
type Rows interface {
	SaxoTokens(ctx context.Context, environment string) (postgres.SaxoTokens, error)
	RenewSaxoTokens(ctx context.Context, environment string, over int64, renewed postgres.RenewedTokens) (written bool, err error)
	SaxoLogin(ctx context.Context, environment string) (login postgres.SaxoLogin, there bool, err error)
	SaxoLoginLapsed(ctx context.Context, environment, refusal string) (first bool, err error)
	SaxoReminderDue(ctx context.Context, environment string, every time.Duration) (bool, error)
	NoteSaxoRefusal(ctx context.Context, environment, refusal string) error
	ClaimSaxoCode(ctx context.Context, environment, role string) (*pyjson.Object, error)
	GiveSaxoCodeBack(ctx context.Context, environment, role string) error
}

// Options are what the service that logs in brings.
type Options struct {
	Role        string             // its WATA_APP_ROLE: the tokens are opened with its key
	Credentials *vault.Credentials // which hold the app it logs in as
	Keys        vault.Keys
	Rows        Rows
	// Say tells the operator something, on Telegram.
	Say func(ctx context.Context, text string) error
	// Sure says why Saxo may not be given now what it takes once, a token to renew the login with or the code of a new one,
	// where WATA has several servers: another one may have it too. It is asked before each. nil lets every one go.
	Sure func(ctx context.Context) error
	Log  *logging.Log
	// Variable reads a variable of the environment; os.Getenv when nil.
	Variable func(name string) string
}

// Login gives a service the token of WATA's login. It may be used by several goroutines.
type Login struct {
	environment string
	role        string
	keys        vault.Keys
	rows        Rows
	say         func(ctx context.Context, text string) error
	secrets     *logging.Secrets
	log         *slog.Logger
	storeLog    *slog.Logger
	folder      string // of the lock and the spool
	server      server

	turn   chan struct{} // held by the one that has the lock, or waits for it
	closed bool          // under the turn

	mu           sync.Mutex
	held         *tokens // those last read or written: asked for again near their end
	refused      string
	distrusted   string    // the token of the requests that Saxo refused before its hour, "" for none
	distrustedAt time.Time // when one last was
	unwritten    *tokens   // those that neither the database nor the disk took, nil for none
}

// New makes a service's login to the environment its configuration names. It asks nothing yet, of Saxo nor of the database.
//
// The tokens of a server that never moved them into the database are in a file, which this package does not read: it
// refuses to start beside one, as it does without the service's key.
func New(c *config.Config, o Options) (*Login, error) {
	environment, err := saxo.EnvironmentOf(c)
	if err != nil {
		return nil, err
	}
	file := c.Text("authentication.persistant.token_path", "")
	if _, err := os.Stat(file); err == nil {
		return nil, fmt.Errorf("Saxo's tokens are still in the file %s: watavault migrate moves them into the database", file)
	}
	if !o.Keys.HasPrivate() {
		return nil, fmt.Errorf("The %s service has no key to open Saxo's tokens with: the install script makes it", o.Role)
	}
	folder := filepath.Dir(file)
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return nil, err
	}
	l := &Login{
		environment: environment.Name, role: o.Role, keys: o.Keys, rows: o.Rows, say: o.Say, folder: folder, secrets: o.Log.Secrets,
		log: logging.Named(o.Log.Logger, "src.saxo_authen"), storeLog: logging.Named(o.Log.Logger, "src.saxo_authen.token_store"),
		turn: make(chan struct{}, 1),
	}
	l.server = server{address: environment.Token, app: appOf(c, environment.Name, o), sure: o.Sure, log: l.log}
	return l, nil
}

// app is the application of Saxo's developer portal that WATA logs in as.
type app struct{ key, secret, redirect string }

func appOf(c *config.Config, environment string, o Options) app {
	sealed, former := o.Credentials.Value("saxo."+environment+".app"), c.Section("authentication.saxo.app_config_object")
	of := func(part, formerly string) string {
		for _, value := range [...]any{sealed.Get(part), former.Get(formerly)} {
			if pyjson.Truthy(value) {
				return pytext.Str(value)
			}
		}
		return ""
	}
	return app{of("app_key", "AppKey"), of("app_secret", "AppSecret"), Redirect(c, o.Variable)}
}

// CallbackPath ends the address of the admin's own that Saxo may send the browser back to with a code.
const CallbackPath = "/api/saxo/callback"

// Redirect is the address Saxo sends the browser back to with the code of a login, "" when none is set: the server's
// (SAXO_REDIRECT_URL in .env), else the first of the app in config.json. The app must have registered it.
func Redirect(c *config.Config, variable func(name string) string) string {
	if variable == nil {
		variable = os.Getenv
	}
	if set := pytext.Strip(variable("SAXO_REDIRECT_URL")); set != "" {
		return set
	}
	redirects := c.Section("authentication.saxo.app_config_object").List("RedirectUrls")
	if len(redirects) == 0 || redirects[0] == nil {
		return ""
	}
	return pytext.Str(redirects[0])
}

// Close waits for a renewal under way to be written: from the moment Saxo is asked for new tokens, those before them are of
// no use to any service. None begins after it. The service calls it as it stops.
func (l *Login) Close() {
	l.turn <- struct{}{}
	defer func() { <-l.turn }()
	l.closed = true
	if l.isUnwritten() {
		ctx, cancel := context.WithTimeout(context.Background(), writtenAtLast)
		defer cancel()
		// Unlike a renewal's, which is written whatever its caller's end, this one has no longer than that.
		if err := l.locked(ctx, func(context.Context) error { return l.flushSpool(ctx) }); err != nil || l.isUnwritten() {
			l.storeLog.Error(fmt.Sprintf("Saxo's last tokens end with this service, written nowhere (%v): someone will have to log in again", err))
		}
	}
}

// Distrust says that Saxo refused a token before its hour, as it does once the login it is of was ended elsewhere. Token then
// gives another, that another service had or one asked for now, and the same again when there is none. Nothing is done of it
// within a minute of the last time.
func (l *Login) Distrust(token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if token != "" && (l.distrustedAt.IsZero() || time.Since(l.distrustedAt) >= distrustedEvery) {
		l.distrusted, l.distrustedAt = token, time.Now()
	}
}

// distrusts says whether tokens are those Saxo refused before their hour.
func (l *Login) distrusts(held *tokens) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.distrusted != "" && held != nil && pytext.Str(held.said.Get("access_token")) == l.distrusted
}

func (l *Login) trustAgain() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.distrusted = ""
}

// Refused is why Saxo did not renew the login the last time this service asked for it, "" once it did.
func (l *Login) Refused() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refused
}

func (l *Login) setRefused(why string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refused = why
}

// Lapses is when the login ends unless it is renewed before, the zero moment when its row does not say.
func (l *Login) Lapses(ctx context.Context) (at time.Time, err error) {
	err = l.database(ctx, func(ctx context.Context) error {
		row, _, err := l.rows.SaxoLogin(ctx, l.environment)
		at = row.RefreshEndsAt
		return err
	})
	return at, err
}

// Token gives the token of the requests: the one in hand until near its end, then the one another service renewed, or one
// renewed here.
//
// Once the login has lapsed, a code of the operator's is waited for, five minutes, the lock free meanwhile: they are told
// once, by one of the services, then every half hour.
//
// ctx ends what Token waits for. It does not end a renewal: once begun, it is written before Token returns.
func (l *Login) Token(ctx context.Context) (string, error) {
	l.mu.Lock()
	held := l.held
	l.mu.Unlock()
	if token, err := l.fresh(held); token != "" || err != nil {
		return token, err
	}
	if _, token, err := l.read(ctx); token != "" || err != nil {
		return token, err
	}
	token, first := "", false
	err := l.alone(ctx, func(ctx context.Context) (err error) {
		token, first, err = l.obtain(ctx)
		return err
	})
	if token != "" || err != nil {
		return token, err
	}
	if err := l.sayLapsed(ctx, first); err != nil {
		return "", err
	}
	for since := time.Now(); time.Since(since) < codeWaited; {
		if err := pause.For(ctx, codeLookedFor); err != nil {
			return "", err
		}
		err := l.alone(ctx, func(ctx context.Context) (err error) {
			held, found, err := l.read(ctx)
			if token = found; token == "" && err == nil {
				token, err = l.exchange(ctx, held)
			}
			return err
		})
		if token != "" || err != nil {
			return token, err
		}
	}
	return "", &failure{kind: "AuthorizationRequired", words: fmt.Sprintf(
		"No Saxo login for the %s account: authorise from the admin (System, Saxo) or watasaxoauth", l.environment)}
}

// read reads the tokens there are, and gives that of the requests while it may still be used.
func (l *Login) read(ctx context.Context) (held *tokens, token string, err error) {
	if held, err = l.load(ctx); err != nil {
		return nil, "", err
	}
	if token, err = l.fresh(held); token != "" {
		l.hold(held)
	}
	return held, token, err
}

func (l *Login) hold(held *tokens) {
	// Never in a log line. Those renewed replace the ones before.
	for _, name := range [...]string{"access_token", "refresh_token"} {
		secret, _ := held.said.Get(name).(string)
		l.secrets.Register("saxo."+name, secret)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = held
}

// alone does something while no other service, nor any other caller here, has the login: under the lock. ctx ends the wait
// for it, and nothing of what do has begun.
func (l *Login) alone(ctx context.Context, do func(ctx context.Context) error) error {
	select {
	case l.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-l.turn }()
	if l.closed {
		return errClosed
	}
	return l.locked(ctx, do)
}

var errClosed = errors.New("The login to Saxo is closed: the service is stopping")

// locked does something under the lock. The turn is held.
func (l *Login) locked(ctx context.Context, do func(ctx context.Context) error) error {
	lock, err := os.OpenFile(filepath.Join(l.folder, ".token_refresh.lock"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	defer lock.Close() // which gives it back, as the end of the process does
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil && !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return do(context.WithoutCancel(ctx))
		}
		if err := pause.For(ctx, lockLookedFor); err != nil {
			return err
		}
	}
}

// obtain gives a token, under the lock: that of the tokens another service wrote while this one waited for it, one renewed,
// or that of a code handed over. It gives none when the login has lapsed: first says that this call found it out before any
// other.
func (l *Login) obtain(ctx context.Context) (token string, first bool, err error) {
	// Tokens that nothing takes are good for requests all the same.
	if err := l.flushSpool(ctx); err != nil && !isUnavailable(err) && !l.isUnwritten() {
		return "", false, err
	}
	held, token, err := l.read(ctx)
	if token != "" || err != nil {
		return token, false, err
	}
	if l.distrusts(held) {
		return l.another(ctx, held), false, nil
	}
	if held != nil && pyjson.Truthy(held.said.Get("refresh_token")) {
		over, err := l.over(held, refreshTokenLasts, refreshMargin)
		if err != nil {
			return "", false, err
		}
		if !over {
			token, err := l.renew(ctx, held)
			if errors.Is(err, errRefused) {
				// Whoever logged in again since is not kept waiting for the end of a token that Saxo takes no more.
				if given, _ := l.exchange(ctx, held); given != "" {
					return given, false, nil
				}
			}
			return token, false, err
		}
	}
	if token, err = l.exchange(ctx, held); token != "" || err != nil {
		return token, false, err
	}
	err = l.database(ctx, func(ctx context.Context) (err error) {
		first, err = l.rows.SaxoLoginLapsed(ctx, l.environment, l.Refused())
		return err
	})
	return "", first, err
}

// another gives a token in the place of one that Saxo refused before its hour: that of a code handed over since, or one
// renewed; the same again when neither comes.
func (l *Login) another(ctx context.Context, held *tokens) string {
	l.log.Warn("Saxo refused the access token before its hour: another is asked for")
	defer l.trustAgain()
	token, err := l.exchange(ctx, held)
	if token == "" && pyjson.Truthy(held.said.Get("refresh_token")) {
		if over, _ := l.over(held, refreshTokenLasts, refreshMargin); !over {
			token, err = l.renew(ctx, held)
		}
	}
	if token == "" {
		l.log.Error(fmt.Sprintf("No other access token than the one Saxo refused (%v): it is tried again", cmp.Or(err, errors.New("no code was handed over"))))
		return pytext.Str(held.said.Get("access_token"))
	}
	return token
}

// renew has the tokens renewed by Saxo, and keeps them.
func (l *Login) renew(ctx context.Context, held *tokens) (string, error) {
	renewed, err := l.server.renew(ctx, pytext.Str(held.said.Get("refresh_token")), l.setRefused)
	if err != nil && !errors.Is(err, errRefused) {
		return "", err
	}
	if renewed.Len() == 0 {
		l.noteRefusal(ctx, cmp.Or(l.Refused(), "Saxo refused to renew the login"))
		l.log.Error("Failed to renew token")
		return "", &failure{"Exception", "Failed to renew token", err}
	}
	return l.keep(ctx, renewed, held.generation)
}

// errRefused is that of a token that Saxo takes no more, or gave others for that are lost: asking again is of no use.
var errRefused = errors.New("refused")

// exchange has the code handed over, if there is one, turned into tokens by Saxo, and keeps them. held are those before,
// nil for none.
func (l *Login) exchange(ctx context.Context, held *tokens) (string, error) {
	if err := l.server.mayAsk(ctx); err != nil {
		return "", err // the code is left where it is
	}
	code, err := l.claimCode(ctx)
	if code == nil || err != nil {
		return "", err
	}
	if l.server.app.redirect == "" {
		l.noteRefusal(ctx, "No redirect address to exchange the code with: SAXO_REDIRECT_URL in .env")
		l.log.Error("A code was handed over, but no redirect address is set (SAXO_REDIRECT_URL in .env)")
		return "", nil
	}
	given, err := l.server.exchange(ctx, pytext.Str(code.Get("code")))
	if err != nil { // Saxo has nothing of the code, which is good for its few minutes still
		if err := l.giveCodeBack(ctx); err != nil {
			l.log.Error(fmt.Sprintf("The code handed over could not be given back (%v): ask for another login", err))
		}
		if !errors.Is(err, errUnsent) {
			return "", err
		}
		l.noteRefusal(ctx, "Saxo could not be reached with the code handed over ("+saxo.Kind(err)+"): it is tried again")
		return "", nil
	}
	if given.Len() == 0 {
		l.noteRefusal(ctx, "Saxo refused the code handed over: ask for another login")
		return "", nil
	}
	l.log.Info("Saxo's login renewed with the code handed over")
	l.setRefused("")
	over := int64(0)
	if held != nil {
		over = held.generation
	}
	token, err := l.keep(ctx, given, over)
	if err != nil {
		return "", err
	}
	l.tell(ctx, fmt.Sprintf("✅ Saxo's login renewed (%s account): trading can go on.", l.environment))
	return token, nil
}

// sayLapsed tells the operator that the login has lapsed: the first call that found it, or once it is time for a reminder.
func (l *Login) sayLapsed(ctx context.Context, first bool) error {
	text := fmt.Sprintf("🔐 Saxo's login has lapsed (%s account): nothing can be bought or sold until "+
		"someone logs in again. Authorise from the admin (System, Saxo), or run watasaxoauth on the server.", l.environment)
	if !first {
		due := false
		err := l.database(ctx, func(ctx context.Context) (err error) {
			due, err = l.rows.SaxoReminderDue(ctx, l.environment, remindedEvery)
			return err
		})
		if err != nil || !due {
			return err
		}
		text = fmt.Sprintf("🔐 Still no Saxo login (%s account): nothing can be traded meanwhile.", l.environment)
	}
	if !l.tell(ctx, text) {
		l.log.Warn("Could not say on Telegram that Saxo's login lapsed")
	}
	return nil
}

// tell tells the operator something, and says whether it could. The table says already that it is said: whoever asked for
// a token may wait no more.
func (l *Login) tell(ctx context.Context, text string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), toldWithin)
	defer cancel()
	if err := l.say(ctx, text); err != nil {
		l.log.Error(fmt.Sprintf("Failed to send Telegram notification: %v", err))
		return false
	}
	return true
}

// failure is what the login could not do, by the name of the exception WATA's Python had for it, which saxo.Kind gives and
// the journal of the orders says.
type failure struct {
	kind, words string
	cause       error
}

func (f *failure) Kind() string  { return f.kind }
func (f *failure) Error() string { return f.words }
func (f *failure) Unwrap() error { return f.cause }
