package login

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

// databaseWithin is how long the database has for each thing asked of it.
const databaseWithin = 15 * time.Second

// database does something in the database. Its failure is one of kind TokenStoreUnavailable, whose words are the database's
// in a word; but the end of ctx is ctx's own.
func (l *Login) database(ctx context.Context, do func(ctx context.Context) error) error {
	asking, cancel := context.WithTimeout(ctx, databaseWithin)
	defer cancel()
	err := do(asking)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return &failure{"TokenStoreUnavailable", postgres.Kind(err), err}
}

func isUnavailable(err error) bool {
	found := (*failure)(nil)
	return errors.As(err, &found) && found.kind == "TokenStoreUnavailable"
}

// What the tokens and the code of an environment are sealed as.
func (l *Login) tokensName() string { return "saxo." + l.environment + ".tokens" }

func codeName(environment string) string { return "saxo." + environment + ".code" }

// seal seals something for the services that log in to Saxo.
func seal(name string, value *pyjson.Object, keys vault.Keys) (*pyjson.Object, error) {
	readers, missing, err := keys.For(vault.SaxoReaders)
	if err != nil {
		return nil, &failure{"KeyProblem", err.Error(), err}
	}
	if len(missing) > 0 {
		return nil, &failure{kind: "KeyProblem", words: "No public key for " + strings.Join(missing, ", ")}
	}
	return vault.Seal(name, value, readers)
}

// SealCode seals the code of a login to an environment as the services take it, for HandOverSaxoCode of a postgres.DB. It is
// refused while one of the services has no public key.
func SealCode(environment, code string, keys vault.Keys) (*pyjson.Object, error) {
	return seal(codeName(environment), pyjson.Obj("code", code), keys)
}

func (l *Login) open(name string, envelope *pyjson.Object) (*pyjson.Object, error) {
	private, err := l.keys.Private()
	if err != nil {
		return nil, &failure{"KeyProblem", err.Error(), err}
	}
	value, err := vault.Open(name, envelope, l.role, private)
	switch {
	case errors.Is(err, vault.ErrNotAReader):
		return nil, &failure{"NotAReader", err.Error(), err}
	case err != nil:
		return nil, &failure{"Unreadable", err.Error(), err}
	}
	opened, is := value.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("%s opened to a %s", name, pyjson.TypeName(value))
	}
	return opened, nil
}

// load gives the newest tokens of the row and of the spool, nil when there are none. The spool's are enough while the
// database does not answer.
func (l *Login) load(ctx context.Context) (*tokens, error) {
	spooled := l.waiting()
	row, err := l.row(ctx)
	if err != nil {
		if spooled != nil && isUnavailable(err) {
			return spooled, nil
		}
		return nil, err
	}
	found := (*tokens)(nil)
	if row.Sealed != nil {
		said, err := l.open(l.tokensName(), row.Sealed)
		if err != nil {
			return nil, err
		}
		found = &tokens{said, row.Generation}
	}
	if spooled != nil && (found == nil || spooled.generation > found.generation) {
		return spooled, nil
	}
	return found, nil
}

func (l *Login) row(ctx context.Context) (row postgres.SaxoTokens, err error) {
	err = l.database(ctx, func(ctx context.Context) (err error) {
		row, err = l.rows.SaxoTokens(ctx, l.environment)
		return err
	})
	return row, err
}

// keep stamps the tokens Saxo just gave, writes them over those of a generation, and gives that of the requests. Those that
// can be written nowhere are used all the same, and written as soon as they can be: the ones before are of no use any more.
func (l *Login) keep(ctx context.Context, given *pyjson.Object, over int64) (string, error) {
	given.Set(savedAt, pytime.ISONaive(pytime.Now()))
	renewed := &tokens{given, over + 1}
	l.hold(renewed)
	if err := l.save(ctx, renewed, l.role); err != nil {
		l.storeLog.Error(fmt.Sprintf("The renewed Saxo tokens could be written nowhere (%v): this service alone has them, and tries again", err))
		if first := l.setUnwritten(renewed); first {
			go l.writeLater()
		}
	}
	if !given.Has("access_token") {
		return "", &failure{kind: "KeyError", words: "'access_token'"}
	}
	return pytext.Str(given.Get("access_token")), nil
}

// save writes tokens in the row, over those of the generation before. While the database cannot, they go in the spool, and
// when the row is of another generation too: the lock was held, so something is wrong, which is said.
func (l *Login) save(ctx context.Context, t *tokens, by string) error {
	sealed, err := seal(l.tokensName(), t.said, l.keys)
	if err != nil {
		return err
	}
	written := false
	err = l.database(ctx, func(ctx context.Context) (err error) {
		written, err = l.rows.RenewSaxoTokens(ctx, l.environment, t.generation-1, postgres.RenewedTokens{
			Sealed: sealed, AccessEndsAt: t.ends(accessTokenLasts), RefreshEndsAt: t.ends(refreshTokenLasts), By: by,
		})
		return err
	})
	if err == nil && written {
		l.setUnwritten(nil)
		return l.dropSpool()
	}
	if unspooled := l.spool(sealed, t.generation); unspooled != nil {
		return errors.Join(err, unspooled)
	}
	l.setUnwritten(nil)
	if err != nil {
		l.storeLog.Error(fmt.Sprintf("PostgreSQL could not take the renewed Saxo tokens (%v): kept in the spool file", err))
	} else {
		l.storeLog.Error("The Saxo tokens' row changed since it was read: the renewed ones are kept in the spool file")
	}
	return nil
}

func (l *Login) isUnwritten() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.unwritten != nil
}

// setUnwritten keeps the tokens that nothing took, nil once something did, and says whether there were none before.
func (l *Login) setUnwritten(t *tokens) (first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	first, l.unwritten = l.unwritten == nil, t
	return first
}

// writeLater writes the tokens that nothing took once something does.
func (l *Login) writeLater() {
	for l.isUnwritten() {
		time.Sleep(writtenEvery)
		if err := l.alone(context.Background(), l.flushSpool); errors.Is(err, errClosed) {
			return
		}
	}
	l.storeLog.Info("The renewed Saxo tokens are written, for the other services too")
}

// waiting gives the newest of the tokens that the row may not have: those of the spool, and those that were written nowhere.
func (l *Login) waiting() *tokens {
	spooled := l.spooled()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.unwritten != nil && (spooled == nil || l.unwritten.generation >= spooled.generation) {
		return l.unwritten
	}
	return spooled
}

func (l *Login) spoolPath() string { return filepath.Join(l.folder, "token_spool.json") }

// spool writes sealed tokens in the spool, whole or not at all.
func (l *Login) spool(sealed *pyjson.Object, generation int64) error {
	text, err := pyjson.Marshal(pyjson.Obj("environment", l.environment, "generation", generation, "sealed", sealed), pyjson.Style{})
	if err != nil {
		return err
	}
	aside := l.spoolPath() + ".tmp"
	if err := os.WriteFile(aside, text, 0o600); err != nil {
		return err
	}
	return os.Rename(aside, l.spoolPath())
}

// spooled gives the tokens of the spool, nil when it holds none this service can use.
func (l *Login) spooled() *tokens {
	text, _ := os.ReadFile(l.spoolPath()) // there is none, most of the time
	read, _ := pyjson.Unmarshal(text)
	written, _ := read.(*pyjson.Object)
	if written.Get("environment") != l.environment {
		return nil
	}
	sealed, _ := written.Get("sealed").(*pyjson.Object)
	generation, _ := pyjson.Whole(written.Get("generation"))
	said, err := l.open(l.tokensName(), sealed)
	if err != nil {
		l.storeLog.Error(fmt.Sprintf("The spooled Saxo tokens cannot be read: %v", err))
		return nil
	}
	return &tokens{said, generation}
}

func (l *Login) dropSpool() error {
	if err := os.Remove(l.spoolPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// flushSpool writes the tokens left in the spool, or here, in the row, when they are the newer. The lock is held.
func (l *Login) flushSpool(ctx context.Context) error {
	spooled := l.waiting()
	if spooled == nil {
		return nil
	}
	row, err := l.row(ctx)
	if err != nil && !l.isUnwritten() { // those of this service alone may go in the spool at least
		return err
	}
	if err == nil && row.Generation >= spooled.generation {
		l.setUnwritten(nil)
		return l.dropSpool()
	}
	return l.save(ctx, spooled, l.role+" (spool)")
}

// claimCode takes the code handed over for the environment, nil when there is none: no other service will find it.
func (l *Login) claimCode(ctx context.Context) (*pyjson.Object, error) {
	sealed := (*pyjson.Object)(nil)
	err := l.database(ctx, func(ctx context.Context) (err error) {
		sealed, err = l.rows.ClaimSaxoCode(ctx, l.environment, l.role)
		return err
	})
	if sealed == nil || err != nil {
		return nil, err
	}
	return l.open(codeName(l.environment), sealed)
}

func (l *Login) giveCodeBack(ctx context.Context) error {
	return l.database(ctx, func(ctx context.Context) error { return l.rows.GiveSaxoCodeBack(ctx, l.environment, l.role) })
}

// noteRefusal writes what Saxo refused beside the tokens, for the admin to show. A database that does not answer is no
// reason to stop.
func (l *Login) noteRefusal(ctx context.Context, refusal string) {
	_ = l.database(ctx, func(ctx context.Context) error {
		return l.rows.NoteSaxoRefusal(ctx, l.environment, refusal)
	})
}
