package postgres

import (
	"context"
	"io"
	"time"
)

// CopyCSV writes the rows of a query to w as CSV with its header, as COPY ... TO STDOUT writes them. It says false, and
// writes nothing, while a table the query reads is not made yet. The query takes no arguments: COPY has none. It may
// last within, which is more than a command may.
func (db *DB) CopyCSV(ctx context.Context, w io.Writer, query string, within time.Duration) (present bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	connection, err := db.pool.Acquire(ctx)
	if err != nil {
		return false, inWords(ctx, err)
	}
	defer connection.Release()
	_, err = connection.Conn().PgConn().CopyTo(ctx, w, "COPY ("+query+") TO STDOUT (FORMAT csv, HEADER TRUE)")
	if NotMade(err) {
		return false, nil
	}
	return err == nil, inWords(ctx, err)
}
