package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/vault"
)

// The credentials: a sealed envelope for each, and what each service last saw when it used one. No query gives a value,
// which only a reader's key opens (package vault).
//
// Before the tables are made there is none. Whoever writes one makes them: the admin may be the first to start.

// SealedCredentials are the envelopes of the names asked that have a row, by name. A row that holds something else gives an
// empty envelope, which opens for nobody and holds back none of the others. An error says its Kind alone.
func (db *DB) SealedCredentials(ctx context.Context, names []string) (map[string]*pyjson.Object, error) {
	type sealed struct{ name, envelope string }
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (one sealed, err error) {
		err = row.Scan(&one.name, &one.envelope)
		return one, err
	}, "SELECT name, sealed FROM credential WHERE name = ANY($1::text[])", names)
	if noSuchTable(err) {
		return nil, nil
	}
	if err != nil {
		return nil, &said{Kind(err), err}
	}
	found := make(map[string]*pyjson.Object, len(rows))
	for _, one := range rows {
		found[one.name] = envelope(one.envelope)
	}
	return found, nil
}

// envelope reads an object kept in a row. Something else gives an empty one: an envelope that opens for nobody.
func envelope(kept string) *pyjson.Object {
	value, _ := pyjson.UnmarshalString(kept)
	if sealed, is := value.(*pyjson.Object); is {
		return sealed
	}
	return &pyjson.Object{}
}

// Credentials are those that have a row, in the order of their names, without their envelopes: what is shown of them.
func (db *DB) Credentials(ctx context.Context) ([]vault.Row, error) {
	rows, err := all(ctx, db, func(row pgx.CollectableRow) (c vault.Row, err error) {
		var public string
		err = row.Scan(&c.Name, &public, &c.Readers, (*orNull)(&c.Fingerprint), &c.SetAt, (*orNull)(&c.SetBy))
		c.Public = envelope(public)
		return c, err
	}, "SELECT name, public, readers, fingerprint, set_at, set_by FROM credential ORDER BY name")
	if noSuchTable(err) {
		return nil, nil
	}
	return rows, err
}

// KeepCredential writes a credential, in the place of the one before.
func (db *DB) KeepCredential(ctx context.Context, c vault.Row) error {
	_, err := db.writeCredential(ctx, c, `
        ON CONFLICT (name) DO UPDATE SET public = EXCLUDED.public, sealed = EXCLUDED.sealed,
            readers = EXCLUDED.readers, fingerprint = EXCLUDED.fingerprint, set_at = EXCLUDED.set_at,
            set_by = EXCLUDED.set_by`)
	return err
}

// AddCredential writes a credential that has no row yet, and says whether it did.
func (db *DB) AddCredential(ctx context.Context, c vault.Row) (bool, error) {
	return db.writeCredential(ctx, c, `
        ON CONFLICT (name) DO NOTHING`)
}

func (db *DB) writeCredential(ctx context.Context, c vault.Row, whenThere string) (bool, error) {
	public, err := pyjson.Marshal(c.Public, pyjson.Style{})
	if err != nil {
		return false, err
	}
	sealed, err := pyjson.Marshal(c.Sealed, pyjson.Style{})
	if err != nil {
		return false, err
	}
	if _, err := db.exec(ctx, vaultSchema); err != nil {
		return false, err
	}
	written, err := db.exec(ctx, `
        INSERT INTO credential (name, public, sealed, readers, fingerprint, set_at, set_by)
        VALUES ($1, $2::jsonb, $3::jsonb, $4::text[], $5, $6, $7)`+whenThere,
		c.Name, string(public), string(sealed), c.Readers, orNull(c.Fingerprint), time.Now(), orNull(c.SetBy))
	return written == 1, err
}

// RemoveCredential takes a credential off, with what was seen of it, and says whether it had a row.
func (db *DB) RemoveCredential(ctx context.Context, name string) (bool, error) {
	removed, err := db.exec(ctx, "DELETE FROM credential WHERE name = $1", name)
	if err != nil {
		return false, err
	}
	_, err = db.exec(ctx, "DELETE FROM credential_check WHERE name = $1", name)
	return removed == 1, err
}

// CredentialCheck is what a service last saw when it used a credential.
type CredentialCheck struct {
	Name, Role string
	At         time.Time
	OK         bool
	Detail     string
}

// CredentialChecks are the last of each service for each credential, in the order of their names.
func (db *DB) CredentialChecks(ctx context.Context) ([]CredentialCheck, error) {
	checks, err := all(ctx, db, func(row pgx.CollectableRow) (c CredentialCheck, err error) {
		err = row.Scan(&c.Name, &c.Role, &c.At, &c.OK, (*orNull)(&c.Detail))
		return c, err
	}, "SELECT name, role, checked_at, ok, detail FROM credential_check ORDER BY name, role")
	if noSuchTable(err) {
		return nil, nil
	}
	return checks, err
}

// RecordCheck writes what a service saw when it used a credential: a login, a message sent, a ping; never a value.
func (db *DB) RecordCheck(ctx context.Context, name, role string, ok bool, detail string) error {
	const longestDetail = 500
	_, err := db.exec(ctx, `
        INSERT INTO credential_check (name, role, checked_at, ok, detail) VALUES ($1, $2, $3, $4, $5)
        ON CONFLICT (name, role) DO UPDATE SET checked_at = EXCLUDED.checked_at, ok = EXCLUDED.ok, detail = EXCLUDED.detail
        `, name, role, time.Now(), ok, orNull(pytext.Head(detail, longestDetail)))
	return err
}
