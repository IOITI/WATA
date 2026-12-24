package vault

import (
	"context"
	"crypto/ecdh"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
)

// Source is where a credential was read.
type Source string

// The sources. A row that cannot be opened is never read elsewhere: a value changed in PostgreSQL must not be bypassed
// by an older one. The service does without the credential, and says so where it would use it.
const (
	FromDatabase    Source = "database"
	FromFormerPlace Source = "old place"
	Missing         Source = "missing"
	Unreadable      Source = "unreadable"
)

// Credentials are those a service read, and where. A service reads them once, at its start: one changed applies at its
// next start.
type Credentials struct {
	values  map[string]*pyjson.Object
	sources map[string]Source
}

// Value is a credential's value; nil when the service has none.
func (c *Credentials) Value(name string) *pyjson.Object {
	if c == nil {
		return nil
	}
	return c.values[name]
}

// Source is where a credential was read, "" for one the service does not read.
func (c *Credentials) Source(name string) Source {
	if c == nil {
		return ""
	}
	return c.sources[name]
}

// ErrUnavailable is a database that could not be read: to be tried again.
var ErrUnavailable = errors.New("PostgreSQL could not be read for the credentials")

// Reader reads the credentials of one service.
type Reader struct {
	Role string // its WATA_APP_ROLE
	// Rows gives the sealed envelopes of the names asked that have a row, by name.
	Rows    func(ctx context.Context, names []string) (map[string]*pyjson.Object, error)
	Keys    Keys
	Config  *config.Config   // what is read at the places of before, and what the values are laid over
	Secrets *logging.Secrets // which learns each value
	Log     *slog.Logger
	// Environment reads a variable; os.Getenv when nil.
	Environment func(name string) string
}

func named(log *slog.Logger, name string) *slog.Logger { return logging.Named(log, name) }

// Read reads the credentials of the service, or those of names among them: each opened with its own key, laid over the
// configuration in memory where some code reads it there, and kept out of the logs. It fails with ErrUnavailable alone.
func (r *Reader) Read(ctx context.Context, names ...string) (*Credentials, error) {
	found, err := r.read(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return found, nil
}

// read is Read, the error the database's own.
func (r *Reader) read(ctx context.Context, names []string) (*Credentials, error) {
	found := &Credentials{values: map[string]*pyjson.Object{}, sources: map[string]Source{}}
	wanted := OfRole(r.Role)
	if len(names) > 0 {
		wanted = slices.DeleteFunc(wanted, func(c Credential) bool { return !slices.Contains(names, c.Name) })
	}
	if len(wanted) == 0 {
		return found, nil
	}
	asked := make([]string, len(wanted))
	for i, one := range wanted {
		asked[i] = one.Name
	}
	rows, err := r.Rows(ctx, asked)
	if err != nil {
		return nil, err
	}

	log := named(r.Log, "src.vault.loader")
	own := sync.OnceValues(r.Keys.Private)
	said := make([]string, len(wanted))
	for i, one := range wanted {
		value, from := r.readOne(log, one, rows[one.Name], own)
		found.sources[one.Name] = from
		if said[i] = fmt.Sprintf("%s from the %s", one.Name, from); from == Missing || from == Unreadable {
			said[i] = fmt.Sprintf("%s %s", one.Name, from)
		}
		if value.Len() == 0 {
			continue
		}
		found.values[one.Name] = value
		r.hide(one, value)
		for key, path := range one.Overlay {
			if value.Has(key) {
				r.Config.Lay(path, value.Get(key))
			}
		}
	}
	log.Info(fmt.Sprintf("Credentials of the %s service: %s", r.Role, strings.Join(said, ", ")))
	return found, nil
}

func (r *Reader) readOne(log *slog.Logger, one Credential, envelope *pyjson.Object, own func() (*ecdh.PrivateKey, error)) (*pyjson.Object, Source) {
	if envelope == nil {
		value := r.Former(one.Name)
		if value == nil {
			return nil, Missing
		}
		log.Warn(fmt.Sprintf("%s is not in PostgreSQL yet: read from %s", one.Label, one.OldPlace))
		return value, FromFormerPlace
	}
	value, err := openWith(one.Name, envelope, r.Role, own)
	if err != nil {
		log.Error(fmt.Sprintf("%s cannot be opened by the %s service: %s. It does without it until it can.", one.Label, r.Role, err))
		return nil, Unreadable
	}
	return value, FromDatabase
}

// Closed is why a credential cannot be opened: a key that is not there, or an envelope made for another.
type Closed struct{ error }

func (c *Closed) Unwrap() error { return c.error }

// Open gives one credential as it is now, for what reads it only when it uses it: at its place of before while it has no row,
// nil when it is nowhere. It is laid over nothing. The error is a Closed, or the database's own.
func (r *Reader) Open(ctx context.Context, name string) (*pyjson.Object, error) {
	rows, err := r.Rows(ctx, []string{name})
	if err != nil {
		return nil, err
	}
	envelope, there := rows[name]
	if !there {
		return r.Former(name), nil
	}
	value, err := openWith(name, envelope, r.Role, r.Keys.Private)
	if err != nil {
		return nil, &Closed{err}
	}
	if one, known := Named(name); known {
		r.hide(one, value)
	}
	return value, nil
}

func openWith(name string, envelope *pyjson.Object, role string, own func() (*ecdh.PrivateKey, error)) (*pyjson.Object, error) {
	private, err := own()
	if err != nil {
		return nil, err
	}
	opened, err := Open(name, envelope, role, private)
	if err != nil {
		return nil, err
	}
	value, is := opened.(*pyjson.Object)
	if !is {
		return nil, unreadable("%s opened to something that is no credential", name)
	}
	return value, nil
}

// hide keeps a credential's secret parts out of the logs; a token rotated too, the one before being still accepted for
// a while.
func (r *Reader) hide(one Credential, value *pyjson.Object) {
	text := func(key string) string {
		secret, _ := value.Get(key).(string)
		return secret
	}
	for _, p := range one.Parts {
		if p.Secret {
			r.Secrets.Register(one.Name+"."+p.Key, text(p.Key))
		}
	}
	r.Secrets.Register(one.Name+".previous", text("previous"))
}

// waits are those between two tries while the database cannot be read at a start, the last one again after them.
var waits = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second}

// ReadWaiting reads the service's credentials, trying again while the database cannot be read. After giveUpAfter of
// waits (0 for never), or once ctx is done, it goes on without any, for a service whose other work must not wait.
func (r *Reader) ReadWaiting(ctx context.Context, giveUpAfter time.Duration, names ...string) *Credentials {
	log := named(r.Log, "src.vault.loader")
	waited := time.Duration(0)
	for attempt := 0; ; attempt++ {
		found, err := r.read(ctx, names)
		if err == nil {
			return found
		}
		wait := waits[min(attempt, len(waits)-1)]
		if giveUpAfter > 0 && waited+wait > giveUpAfter {
			log.Error(fmt.Sprintf("PostgreSQL could not be read for the credentials (%v): going on without them", err))
			return &Credentials{}
		}
		log.Warn(fmt.Sprintf("PostgreSQL cannot be read for the credentials (%v): trying again in %d s", err, int(wait.Seconds())))
		waited += wait
		select {
		case <-ctx.Done():
			return &Credentials{}
		case <-time.After(wait):
		}
	}
}

// Checks keeps what a service saw when it used a credential (a login, a message sent), written when it changes and at
// most every so often otherwise: in the background, and never in the way of what was being done.
type Checks struct {
	// Write writes one down.
	Write func(ctx context.Context, name string, ok bool, detail string) error
	Log   *slog.Logger

	mutex sync.Mutex
	last  map[string]check
}

type check struct {
	ok     bool
	detail string
	at     time.Time
}

const (
	checkEvery   = 10 * time.Minute
	checkTimeout = 10 * time.Second
)

// Report says what was just seen of a credential, never its value.
func (c *Checks) Report(name string, ok bool, detail string) {
	if !c.due(name, check{ok, detail, time.Now()}) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
		defer cancel()
		if err := fault.Try(func() error { return c.Write(ctx, name, ok, detail) }); err != nil {
			named(c.Log, "src.vault.loader").Debug(fmt.Sprintf("Could not write the check of %s: %v", name, err))
		}
	}()
}

func (c *Checks) due(name string, now check) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	last, seen := c.last[name]
	if seen && last.ok == now.ok && last.detail == now.detail && now.at.Sub(last.at) < checkEvery {
		return false
	}
	if c.last == nil {
		c.last = map[string]check{}
	}
	c.last[name] = now
	return true
}
