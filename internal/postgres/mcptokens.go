package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// The tokens of Claude's MCP endpoint: their digests, never a token.

// MCPToken is a token's row.
type MCPToken struct {
	ID, Name, Digest    string
	CreatedAt, EndsAt   time.Time
	RevokedAt, LastUsed time.Time // the zero moment for never
}

// EnsureCredentialTables makes the tables of what is kept sealed or secret, which the trading services make too: the
// console may start before them.
func (db *DB) EnsureCredentialTables(ctx context.Context) error {
	_, err := db.exec(ctx, vaultSchema)
	return err
}

// MCPTokens gives every token there ever was, the oldest first.
func (db *DB) MCPTokens(ctx context.Context) ([]MCPToken, error) {
	return all(ctx, db, readMCPToken,
		"SELECT id, name, sha256, created_at, expires_at, revoked_at, last_used_at FROM mcp_token ORDER BY created_at")
}

func readMCPToken(row pgx.CollectableRow) (t MCPToken, err error) {
	err = row.Scan(&t.ID, &t.Name, &t.Digest, (*orNever)(&t.CreatedAt), (*orNever)(&t.EndsAt), (*orNever)(&t.RevokedAt),
		(*orNever)(&t.LastUsed))
	return t, err
}

// CountMCPTokens says how many there are.
func (db *DB) CountMCPTokens(ctx context.Context) (int64, error) {
	count, _, err := one(ctx, db, pgx.RowTo[int64], "SELECT count(*) FROM mcp_token")
	return count, err
}

// AddMCPToken writes a token; one whose id is there already is left as it is.
func (db *DB) AddMCPToken(ctx context.Context, t MCPToken) error {
	_, err := db.exec(ctx, "INSERT INTO mcp_token (id, name, sha256, created_at, expires_at, revoked_at) "+
		"VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (id) DO NOTHING",
		t.ID, t.Name, t.Digest, t.CreatedAt, t.EndsAt, orNever(t.RevokedAt))
	return err
}

// UseMCPToken writes when a token last opened the endpoint.
func (db *DB) UseMCPToken(ctx context.Context, id string, at time.Time) error {
	_, err := db.exec(ctx, "UPDATE mcp_token SET last_used_at = $2 WHERE id = $1", id, at)
	return err
}

// RevokeMCPTokens revokes, at a moment, the tokens still valid then that have that name or that id, and gives them.
func (db *DB) RevokeMCPTokens(ctx context.Context, nameOrID string, at time.Time) ([]MCPToken, error) {
	return all(ctx, db, func(row pgx.CollectableRow) (t MCPToken, err error) {
		err = row.Scan(&t.ID, &t.Name, (*orNever)(&t.CreatedAt), (*orNever)(&t.EndsAt), (*orNever)(&t.RevokedAt))
		return t, err
	}, "UPDATE mcp_token SET revoked_at = $2 WHERE ($1 = name OR $1 = id) AND revoked_at IS NULL AND expires_at > $2 "+
		"RETURNING id, name, created_at, expires_at, revoked_at", nameOrID, at)
}
