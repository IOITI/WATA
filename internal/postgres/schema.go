package postgres

import (
	"context"
	_ "embed" // the tables' definitions
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// The definitions of the tables, each made only when it is not there yet. The same text as in src/database/postgres.py.
var (
	//go:embed schema/vault.sql
	vaultSchema string
	//go:embed schema/trading.sql
	tradingSchema string
	//go:embed schema/prices.sql
	pricesSchema string
	//go:embed schema/capital.sql
	capitalSchema string
	//go:embed schema/engine.sql
	engineSchema string
)

// CreateTables makes the tables the services share: the credentials', the trades', the signals'.
func (db *DB) CreateTables(ctx context.Context) error {
	db.log.Info("Initializing PostgreSQL schema…")
	if _, err := db.exec(ctx, vaultSchema+tradingSchema); err != nil {
		return err
	}
	db.log.Info("PostgreSQL schema initialized.")
	return nil
}

// CreatePriceTables makes those of the recorder of Saxo's prices.
func (db *DB) CreatePriceTables(ctx context.Context) error {
	_, err := db.exec(ctx, pricesSchema)
	return err
}

// CreateCapitalTables makes those of the Capital.com feed.
func (db *DB) CreateCapitalTables(ctx context.Context) error {
	_, err := db.exec(ctx, capitalSchema)
	return err
}

// CreateEngineTables makes those of the TA engine.
func (db *DB) CreateEngineTables(ctx context.Context) error {
	_, err := db.exec(ctx, engineSchema)
	return err
}

// noSuchTable says whether a query failed because a table is not made yet: whoever writes it has not started once.
func noSuchTable(err error) bool {
	const undefinedTable = "42P01"
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.Code == undefinedTable
}
