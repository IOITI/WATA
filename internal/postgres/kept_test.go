package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pytime"
)

// What the tests of the tables share: a call writes, the row is read as the table holds it, and another call reads it.

// opened gives a database of a test's own, in the zone of the server's containers, with a connection beside it.
func opened(t *testing.T, made ...func(*postgres.DB, context.Context) error) (*postgres.DB, *pgx.Conn) {
	t.Helper()
	return openedIn(t, postgrestest.New(t), made...)
}

func openedIn(t *testing.T, database *postgrestest.Database, made ...func(*postgres.DB, context.Context) error) (*postgres.DB, *pgx.Conn) {
	t.Helper()
	db, rows := database.Open(t, map[string]string{"timezone": "UTC"}), database.Connect(t)
	write(t, rows, "SET TIME ZONE 'UTC'")
	for _, tables := range made {
		done(t, tables(db, t.Context()))
	}
	return db, rows
}

// done stops the test at what failed.
func done(t *testing.T, failed ...error) {
	t.Helper()
	if err := errors.Join(failed...); err != nil {
		t.Fatal(err)
	}
}

// write runs a statement of the test's own.
func write(t *testing.T, rows *pgx.Conn, sql string, arguments ...any) {
	t.Helper()
	if _, err := rows.Exec(t.Context(), sql, arguments...); err != nil {
		t.Fatal(err)
	}
}

// aDay is today, in UTC, with enough of it left for a test.
func aDay() pytime.Date {
	today := pytime.DateOf(time.Now().UTC())
	if left := time.Until(today.Add(1).At(0, 0, 0, time.UTC)); left < 20*time.Second {
		time.Sleep(left)
		return today.Add(1)
	}
	return today
}

var aMoment = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?([+-]\d\d:\d\d|Z)`)

// timeless writes the moments of a text in UTC, and "now" for those of the last minute.
func timeless(text string) string {
	return aMoment.ReplaceAllStringFunc(text, func(moment string) string {
		at, err := time.Parse(time.RFC3339, moment)
		switch {
		case err != nil:
			return moment
		case time.Since(at).Abs() < time.Minute:
			return "now"
		}
		return at.UTC().Format(time.RFC3339Nano)
	})
}

// holds holds the rows of a table, in JSON without their empty columns, to those it must have, in any order.
func holds(t *testing.T, rows *pgx.Conn, table string, want ...string) {
	t.Helper()
	kept := texts(t, rows, "SELECT jsonb_strip_nulls(to_jsonb(one))::text FROM "+table+" one")
	for i, row := range kept {
		kept[i] = timeless(row)
	}
	slices.Sort(kept)
	slices.Sort(want)
	if !slices.Equal(kept, want) {
		t.Errorf("%s holds\n%q, and not\n%q", table, kept, want)
	}
}

// gives holds what a call gave, in JSON, to what it must give.
func gives(t *testing.T, what string, got any, err error, want string) {
	t.Helper()
	text, unwritten := json.Marshal(got)
	if err != nil || unwritten != nil {
		t.Errorf("%s: %v", what, errors.Join(err, unwritten))
	} else if said := timeless(string(text)); said != want {
		t.Errorf("%s:\n%s, and not\n%s", what, said, want)
	}
}
