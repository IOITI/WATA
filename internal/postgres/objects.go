package postgres

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Objects runs a query and gives its rows as they are shown: an object each, its keys the columns in their order. A
// moment is a time.Time, a day a pytime.Date, a jsonb column the value it holds. A number that JSON has no word for reads
// as null, and a table that no service has made yet as an empty one.
//
// It is for the pages of the admin, whose queries are their own. A service reads what it works with into types.
func (db *DB) Objects(ctx context.Context, sql string, arguments ...any) ([]*pyjson.Object, error) {
	return IfMade(db.StrictObjects(ctx, sql, arguments...))
}

// StrictObjects is Objects for the tables a WATA cannot be without: one that is not there is a failure as another, since a
// page without positions says that none is held.
func (db *DB) StrictObjects(ctx context.Context, sql string, arguments ...any) ([]*pyjson.Object, error) {
	return all(ctx, db, objectOfRow, sql, arguments...)
}

// Object is the first of Objects, nil without a row.
func (db *DB) Object(ctx context.Context, sql string, arguments ...any) (*pyjson.Object, error) {
	rows, err := db.Objects(ctx, sql, arguments...)
	if len(rows) == 0 {
		return nil, err
	}
	return rows[0], err
}

// Rows runs a query and reads its rows into structs, whose fields are the columns in their order, pointers where a column
// may be null: for what is computed, and not shown as it is. A table that is not there is a failure; IfMade says otherwise.
func Rows[T any](ctx context.Context, db *DB, sql string, arguments ...any) ([]T, error) {
	return all(ctx, db, pgx.RowToStructByPos[T], sql, arguments...)
}

// NotMade says whether a query failed because it names a table that no service has made yet: each makes its own as it first
// starts.
func NotMade(err error) bool { return noSuchTable(err) }

// IfMade is what a query gave, and nothing when its table is not made yet.
func IfMade[T any](rows []T, err error) ([]T, error) {
	if noSuchTable(err) {
		return nil, nil
	}
	return rows, err
}

func objectOfRow(row pgx.CollectableRow) (*pyjson.Object, error) {
	values, err := row.Values()
	if err != nil {
		return nil, err
	}
	object := &pyjson.Object{}
	for i, column := range row.FieldDescriptions() {
		value, err := shownValue(values[i], column.DataTypeOID, row.RawValues()[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", column.Name, err)
		}
		object.Set(column.Name, value)
	}
	return object, nil
}

func shownValue(value any, kind uint32, raw []byte) (any, error) {
	switch {
	case value == nil:
		return nil, nil
	case kind == pgtype.JSONBOID || kind == pgtype.JSONOID:
		return pyjson.Unmarshal(raw) // pgx's own reading loses the order of the keys
	}
	switch v := value.(type) {
	case int64, bool, string:
		return v, nil
	case int32:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case float32:
		return finite(float64(v)), nil
	case float64:
		return finite(v), nil
	case pgtype.Numeric:
		read, err := v.Float64Value()
		return finite(read.Float64), err
	case time.Time:
		if kind == pgtype.DateOID {
			return pytime.DateOf(v), nil
		}
		return v, nil
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			var err error
			if items[i], err = shownValue(item, 0, nil); err != nil {
				return nil, err
			}
		}
		return items, nil
	}
	return nil, fmt.Errorf("no way to show a %T", value)
}

func finite(x float64) any {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return x
}
