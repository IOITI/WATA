package admin

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// PostgreSQL plans a question asked six times on a connection for any value at all, which took what reads months of prices
// from two seconds to more than thirty. The console's are planned for their values each time, and still write nothing.
func TestThePagesQuestionsArePlannedForTheirValues(t *testing.T) {
	database := postgrestest.New(t)
	console, _ := made(t, func(c *pyjson.Object) { c.Set("postgresql", pyjson.Obj("dsn", database.Address())) })
	type plans struct{ Custom, Generic int64 }
	const question = "SELECT $1::int8 AS custom, 0::int8 AS generic"
	const planned = "SELECT custom_plans AS custom, generic_plans AS generic FROM pg_prepared_statements WHERE statement = $1"
	for _, pool := range []struct {
		name string
		db   *postgres.DB
		want plans
	}{
		{"any other pool", database.Open(t, postgres.ReadOnly), plans{Custom: 5, Generic: 3}},
		{"the console", console.reader, plans{Custom: 8}},
	} {
		for asked := range 8 {
			if _, err := postgres.Rows[plans](t.Context(), pool.db, question, asked); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := postgres.Rows[plans](t.Context(), pool.db, planned, question); err != nil || len(got) != 1 || got[0] != pool.want {
			t.Errorf("%s, asked eight times: %+v %v, wanted %+v", pool.name, got, err, pool.want)
		}
		if _, err := postgres.Rows[plans](t.Context(), pool.db, "CREATE TABLE written (one int)"); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Errorf("%s could write: %v", pool.name, err)
		}
	}
}
