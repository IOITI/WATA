package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Saxo's login, for each environment (live, simulation): its tokens, sealed for the services that log in to Saxo, which
// share them; since when it lapsed, said once; and the code of a login handed over, sealed for the same services, which
// one of them takes.
//
// Before the tables are made there is no login: what reads them finds none.

// longestRefusal is how much is kept of what Saxo refused.
const longestRefusal = 500

// SaxoTokens are an environment's tokens as their row holds them.
type SaxoTokens struct {
	Sealed     *pyjson.Object // nil when there are none
	Generation int64          // one more at each renewal; 0 when there is no row
}

// SaxoTokens gives them. A row that holds something else than an envelope gives an empty one, which opens for nobody.
func (db *DB) SaxoTokens(ctx context.Context, environment string) (SaxoTokens, error) {
	tokens, _, err := one(ctx, db, func(row pgx.CollectableRow) (t SaxoTokens, err error) {
		var sealed *string
		if err = row.Scan(&sealed, &t.Generation); sealed != nil {
			t.Sealed = objectOf(*sealed)
		}
		return t, err
	}, "SELECT sealed, generation FROM saxo_token WHERE environment = $1", environment)
	if noSuchTable(err) {
		return SaxoTokens{}, nil
	}
	return tokens, err
}

// RenewedTokens are the tokens Saxo just gave, sealed, and when each of them ends.
type RenewedTokens struct {
	Sealed        *pyjson.Object
	AccessEndsAt  time.Time
	RefreshEndsAt time.Time
	By            string // the service
}

// RenewSaxoTokens writes them as the generation after the one given, and only over that one: a refresh token is used
// once, and a row of another generation was renewed by another meanwhile. It says whether they were written. A login that
// had lapsed no longer has.
func (db *DB) RenewSaxoTokens(ctx context.Context, environment string, over int64, t RenewedTokens) (bool, error) {
	sealed, err := pyjson.Marshal(t.Sealed, pyjson.Style{})
	if err != nil {
		return false, err
	}
	written, err := db.exec(ctx, `
                INSERT INTO saxo_token (environment, sealed, generation, saved_at, access_expires_at, refresh_expires_at,
                                        saved_by, needs_authorization_since, reminded_at, last_refusal)
                VALUES ($1, $2::jsonb, $3, $4, $5, $6, $7, NULL, NULL, NULL)
                ON CONFLICT (environment) DO UPDATE SET sealed = EXCLUDED.sealed, generation = EXCLUDED.generation,
                    saved_at = EXCLUDED.saved_at, access_expires_at = EXCLUDED.access_expires_at,
                    refresh_expires_at = EXCLUDED.refresh_expires_at, saved_by = EXCLUDED.saved_by,
                    needs_authorization_since = NULL, reminded_at = NULL, last_refusal = NULL
                WHERE saxo_token.generation = $8
                `, environment, string(sealed), over+1, time.Now(), orNever(t.AccessEndsAt), orNever(t.RefreshEndsAt), orNull(t.By), over)
	return written == 1, err
}

// SaxoLogin is what is shown of an environment's login: never a token.
type SaxoLogin struct {
	HasToken      bool
	SavedAt       time.Time
	SavedBy       string
	AccessEndsAt  time.Time
	RefreshEndsAt time.Time
	LapsedSince   time.Time // the operator has to log in again since then
	Refusal       string    // what Saxo last refused
}

// SaxoLogin gives it, and whether it has a row.
func (db *DB) SaxoLogin(ctx context.Context, environment string) (login SaxoLogin, there bool, err error) {
	login, there, err = one(ctx, db, func(row pgx.CollectableRow) (l SaxoLogin, err error) {
		err = row.Scan(&l.HasToken, (*orNever)(&l.SavedAt), (*orNever)(&l.AccessEndsAt), (*orNever)(&l.RefreshEndsAt),
			(*orNever)(&l.LapsedSince), (*orNull)(&l.Refusal), (*orNull)(&l.SavedBy))
		return l, err
	}, `
                SELECT sealed IS NOT NULL AS has_token, saved_at, access_expires_at, refresh_expires_at,
                       needs_authorization_since, last_refusal, saved_by
                FROM saxo_token WHERE environment = $1
                `, environment)
	if noSuchTable(err) {
		return SaxoLogin{}, false, nil
	}
	return login, there, err
}

// SaxoLoginLapsed writes that the operator has to log in to Saxo again, and what Saxo refused. It says whether this call
// was the first to say it: the service that made it then tells the operator.
func (db *DB) SaxoLoginLapsed(ctx context.Context, environment, refusal string) (first bool, err error) {
	first, _, err = one(ctx, db, pgx.RowTo[bool], `
                INSERT INTO saxo_token (environment, generation, needs_authorization_since, last_refusal)
                VALUES ($1, 0, $2, $3)
                ON CONFLICT (environment) DO UPDATE SET
                    needs_authorization_since = COALESCE(saxo_token.needs_authorization_since, EXCLUDED.needs_authorization_since),
                    last_refusal = COALESCE(EXCLUDED.last_refusal, saxo_token.last_refusal)
                RETURNING needs_authorization_since = $2
                `, environment, time.Now(), orNull(refusal))
	return first, err
}

// SaxoReminderDue says whether the operator is to be reminded of a lapsed login now, so long after it was last said. The
// reminder is this call's then: no other service sends it.
func (db *DB) SaxoReminderDue(ctx context.Context, environment string, every time.Duration) (bool, error) {
	now := time.Now()
	_, due, err := one(ctx, db, pgx.RowTo[bool], `
                UPDATE saxo_token SET reminded_at = $2
                WHERE environment = $1 AND needs_authorization_since IS NOT NULL
                  AND COALESCE(reminded_at, needs_authorization_since) <= $3
                RETURNING true
                `, environment, now, now.Add(-every))
	return due, err
}

// NoteSaxoRefusal writes what Saxo refused, for the admin to show.
func (db *DB) NoteSaxoRefusal(ctx context.Context, environment, refusal string) error {
	_, err := db.exec(ctx, "UPDATE saxo_token SET last_refusal = $2 WHERE environment = $1", environment, pytext.Head(refusal, longestRefusal))
	return err
}

// ClaimSaxoCode takes the code of a login handed over for an environment, sealed, for the service of a role to exchange:
// once, and while it is fresh, since Saxo's own end within minutes. It is nil when there is none.
func (db *DB) ClaimSaxoCode(ctx context.Context, environment, role string) (*pyjson.Object, error) {
	const fresh = 10 * time.Minute
	now := time.Now()
	sealed, there, err := one(ctx, db, pgx.RowTo[string], `
                UPDATE saxo_auth_code SET consumed_at = $2, consumed_by = $3
                WHERE environment = $1 AND sealed IS NOT NULL AND consumed_at IS NULL AND submitted_at >= $4
                RETURNING sealed
                `, environment, now, role, now.Add(-fresh))
	if err != nil || !there {
		return nil, err
	}
	return objectOf(sealed), nil
}

// GiveSaxoCodeBack gives back the code that a role took, nothing of which was sent, to be taken again while it is fresh. One
// handed over since is left as it is.
func (db *DB) GiveSaxoCodeBack(ctx context.Context, environment, role string) error {
	_, err := db.exec(ctx, `
            UPDATE saxo_auth_code SET consumed_at = NULL, consumed_by = NULL WHERE environment = $1 AND consumed_by = $2
            `, environment, role)
	return err
}

// ExpectSaxoLogin keeps the state the link of a login was made with, as its SHA-256 in hexadecimal, until it ends: the
// one of a link made before is forgotten.
func (db *DB) ExpectSaxoLogin(ctx context.Context, environment, stateSHA256 string, until time.Time) error {
	if _, err := db.exec(ctx, vaultSchema); err != nil {
		return err
	}
	_, err := db.exec(ctx, `
            INSERT INTO saxo_auth_code (environment, state_sha256, state_expires_at) VALUES ($1, $2, $3)
            ON CONFLICT (environment) DO UPDATE SET state_sha256 = EXCLUDED.state_sha256,
                state_expires_at = EXCLUDED.state_expires_at
            `, environment, stateSHA256, until)
	return err
}

// SaxoLoginExpected is the environment whose link was made with a state, which is then used up; "" when it is unknown,
// used or too old.
func (db *DB) SaxoLoginExpected(ctx context.Context, stateSHA256 string) (environment string, err error) {
	environment, _, err = one(ctx, db, pgx.RowTo[string], `
            UPDATE saxo_auth_code SET state_sha256 = NULL, state_expires_at = NULL
            WHERE state_sha256 = $1 AND state_expires_at > $2
            RETURNING environment
            `, stateSHA256, time.Now())
	return environment, err
}

// HandOverSaxoCode writes the code of a login, sealed, for one of the services to take, in the place of any before it.
func (db *DB) HandOverSaxoCode(ctx context.Context, environment string, sealed *pyjson.Object, by string) error {
	text, err := pyjson.Marshal(sealed, pyjson.Style{})
	if err != nil {
		return err
	}
	if _, err := db.exec(ctx, vaultSchema); err != nil {
		return err
	}
	_, err = db.exec(ctx, `
            INSERT INTO saxo_auth_code (environment, sealed, submitted_at, submitted_by) VALUES ($1, $2::jsonb, $3, $4)
            ON CONFLICT (environment) DO UPDATE SET sealed = EXCLUDED.sealed, submitted_at = EXCLUDED.submitted_at,
                submitted_by = EXCLUDED.submitted_by, consumed_at = NULL, consumed_by = NULL
            `, environment, string(text), time.Now(), orNull(by))
	return err
}

// AddSaxoTokens writes the tokens of an environment that has no row yet, as their first generation: those of the file of
// before, moved in once. A row that is there is left as it is.
func (db *DB) AddSaxoTokens(ctx context.Context, environment string, t RenewedTokens) error {
	sealed, err := pyjson.Marshal(t.Sealed, pyjson.Style{})
	if err != nil {
		return err
	}
	if _, err := db.exec(ctx, vaultSchema); err != nil {
		return err
	}
	_, err = db.exec(ctx, `
                INSERT INTO saxo_token (environment, sealed, generation, saved_at, access_expires_at, refresh_expires_at,
                                        saved_by)
                VALUES ($1, $2::jsonb, 1, now(), $3, $4, $5) ON CONFLICT (environment) DO NOTHING
                `, environment, string(sealed), orNever(t.AccessEndsAt), orNever(t.RefreshEndsAt), orNull(t.By))
	return err
}

// SaxoTokensKept says whether an environment's row holds tokens. It fails while there is no table: PostgreSQL reads the
// whole statement before it looks at either side, as Python's purge found.
func (db *DB) SaxoTokensKept(ctx context.Context, environment string) (bool, error) {
	kept, _, err := one(ctx, db, pgx.RowTo[bool], "SELECT to_regclass('saxo_token') IS NOT NULL AND EXISTS "+
		"(SELECT 1 FROM saxo_token WHERE environment = $1 AND sealed IS NOT NULL)", environment)
	return kept, err
}
