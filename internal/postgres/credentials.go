package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The credentials: a sealed envelope for each, and what each service last saw when it used one. No query gives a value,
// which only a reader's key opens (package vault).

// SealedCredentials are the envelopes of the names asked that have a row, by name: none while the table is not made. A row
// that holds something else gives an empty envelope, which opens for nobody and holds back none of the others. An error
// says its Kind alone.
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
		value, _ := pyjson.UnmarshalString(one.envelope)
		envelope, is := value.(*pyjson.Object)
		if !is {
			envelope = &pyjson.Object{}
		}
		found[one.name] = envelope
	}
	return found, nil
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

// orNull is a text for a column where none is NULL.
func orNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
