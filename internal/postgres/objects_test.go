package postgres_test

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func TestARowIsShownAsAnObject(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	row, err := db.Object(t.Context(), `
		SELECT 7::int AS whole, 7::bigint AS long, 3::smallint AS short, 1.5::float8 AS price, 'NaN'::float8 AS nothing, 12.25::numeric AS exact,
		       'é' AS text, true AS yes, NULL::text AS empty, '2026-11-26 14:30:00.25+01'::timestamptz AS at, '2026-11-26'::date AS day,
		       '{"b": 1.0, "a": [1, "two"]}'::jsonb AS figures, '"alone"'::jsonb AS word, 'null'::jsonb AS void,
		       ARRAY[1.5, NULL, 'Infinity']::float8[] AS several, $1::text AS given`, "asked")
	if err != nil {
		t.Fatal(err)
	}
	dated := func(value any) (any, error) {
		if day, is := value.(pytime.Date); is {
			return "day " + day.String(), nil
		}
		return pytime.ISO(value.(time.Time)), nil
	}
	got := string(pyjson.MustMarshal(row, pyjson.Style{Unicode: true, Default: dated}))
	// jsonb orders its keys itself: the shorter first, then by their letters.
	want := `{"whole": 7, "long": 7, "short": 3, "price": 1.5, "nothing": null, "exact": 12.25, "text": "é", "yes": true, "empty": null, ` +
		`"at": "2026-11-26T13:30:00.250000+00:00", "day": "day 2026-11-26", "figures": {"a": [1, "two"], "b": 1.0}, "word": "alone", "void": null, ` +
		`"several": [1.5, null, null], "given": "asked"}`
	if got != want {
		t.Errorf("shown as\n%s, wanted\n%s", got, want)
	}
}

func TestATableThatIsNotMadeYetIsShownEmpty(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	if rows, err := db.Objects(t.Context(), "SELECT * FROM signal_alert_time"); err != nil || len(rows) != 0 {
		t.Errorf("read %v, %v", rows, err)
	}
	if row, err := db.Object(t.Context(), "SELECT 1 AS one WHERE false"); err != nil || row != nil {
		t.Errorf("no row reads as %v, %v", row, err)
	}
	if _, err := db.Objects(t.Context(), "SELECT nothing"); err == nil {
		t.Error("a query that cannot be read passed")
	}
}
