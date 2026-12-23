package postgres_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Go beside Python: the same calls, drawn from a seed, made to the managers of src/database/postgres.py on one schema and
// to this package on another. Everything they give is compared, then every row of every table.
//
//	go test ./internal/postgres/ -run Beside -args -draws 50 -calls 800      many more of them, for one run
var (
	draws = flag.Int("draws", 2, "how many sequences of calls each group of tables is given")
	calls = flag.Int("calls", 400, "how many calls a sequence holds")
)

const managers = "src.database.postgres:"

// beside is Go and Python, each on tables of its own, given the same calls.
type beside struct {
	*rand.Rand
	t      *testing.T
	db     *postgres.DB // ours
	theirs *postgres.DB // on the tables of the Python
	python *postgrestest.Python
	rows   [2]*pgx.Conn // ours, then the Python's
	began  time.Time
	made   []string // the calls so far, for what goes wrong
	// opened gives a row with what is sealed in it opened, since nothing is sealed twice the same.
	opened func(table, row string) string
}

// setBeside runs a sequence of calls for each draw: call makes one of them, on both sides. made makes the place of each
// side. read reads all there is to read: before the first call, when nothing is there yet, and after the last.
func setBeside(t *testing.T, made func(testing.TB) *postgrestest.Database, tables func(*postgres.DB, context.Context) error, read, call func(*beside)) {
	for seed := range uint64(*draws) {
		t.Run(fmt.Sprintf("draw %d", seed), func(t *testing.T) {
			b := newBeside(t, seed, made, tables)
			defer func() {
				if t.Failed() {
					t.Logf("after these calls:\n%s", strings.Join(b.made[max(0, len(b.made)-12):], "\n"))
				}
			}()
			read(b)
			for i := range *calls {
				call(b)
				if i%10 == 9 { // a later call may write over what this one did wrong
					b.sameTables()
				}
				if t.Failed() {
					return
				}
			}
			read(b)
			b.sameRows()
		})
	}
}

func newBeside(t *testing.T, seed uint64, made func(testing.TB) *postgrestest.Database, tables func(*postgres.DB, context.Context) error) *beside {
	t.Helper()
	// The day must be the same one on both sides.
	if left := time.Until(pytime.DateOf(time.Now().UTC()).Add(1).At(0, 0, 0, time.UTC)); left < 20*time.Second {
		time.Sleep(left)
	}
	ours, theirs := made(t), made(t)
	b := &beside{
		Rand: rand.New(rand.NewPCG(seed, 20261223)), t: t, db: ours.Open(t, nil), theirs: theirs.Open(t, nil), python: theirs.Python(t),
		rows: [2]*pgx.Conn{ours.Connect(t), theirs.Connect(t)}, began: time.Now().Add(-time.Second),
		opened: func(_, row string) string { return row },
	}
	for _, db := range []*postgres.DB{b.db, b.theirs} {
		if err := tables(db, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// answer is what a call gave, in the JSON of both sides, or what it was refused for.
type answer struct{ gave, refused string }

func (a answer) String() string {
	if a.refused != "" {
		return "refused: " + a.refused
	}
	return a.gave
}

// asked makes a call of the Python.
func (b *beside) asked(call string, arguments ...any) answer {
	b.t.Helper()
	if !strings.Contains(call, ":") {
		call = managers + call
	}
	b.made = append(b.made, "  "+string(pyjson.MustMarshal(postgrestest.Asked(call, arguments...), pyjson.Style{Unicode: true})))
	gave, err := b.python.Ask(call, arguments...)
	var raised *postgrestest.Raised
	if errors.As(err, &raised) {
		return answer{refused: raised.Words}
	}
	return answer{gave: b.timeless(string(pyjson.MustMarshal(gave, pyjson.Style{Unicode: true})))}
}

// gave is what a call of ours gave.
func (b *beside) gave(value any, err error) answer {
	b.t.Helper()
	if err != nil {
		return answer{refused: err.Error()}
	}
	text, err := pyjson.Marshal(postgrestest.Plain(value), pyjson.Style{Unicode: true})
	if err != nil {
		b.t.Fatal(err)
	}
	return answer{gave: b.timeless(string(text))}
}

// done is what a call of ours that gives nothing gave.
func (b *beside) done(err error) answer { return b.gave(nil, err) }

// same holds ours to the Python's.
func (b *beside) same(what string, ours, python answer) {
	b.t.Helper()
	if ours != python {
		b.t.Errorf("%s: Go: %s\nPython: %s", what, ours, python)
	}
}

// sameOrRefused is same for a call of the Python that says of a failure its kind alone: both fail, in other words.
func (b *beside) sameOrRefused(what string, ours, python answer) {
	b.t.Helper()
	if ours.refused == "" || python.refused == "" {
		b.same(what, ours, python)
	}
}

// both runs a statement on the tables of each side.
func (b *beside) both(sql string, arguments ...any) {
	b.t.Helper()
	for _, c := range b.rows {
		if _, err := c.Exec(b.t.Context(), sql, arguments...); err != nil {
			b.t.Fatal(err)
		}
	}
}

// sameKeys holds a map of ours to a dict of the Python's, whose order says nothing.
func sameKeys[V any](b *beside, what string, ours map[string]V, err error, python answer, plain func(string, V) any) {
	b.t.Helper()
	held := &pyjson.Object{}
	for key, value := range ours {
		held.Set(key, plain(key, value))
	}
	sorted := func(a answer) answer {
		if a.refused == "" {
			value, err := pyjson.UnmarshalString(a.gave)
			if err != nil {
				b.t.Fatal(err)
			}
			a.gave = string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true, SortKeys: true}))
		}
		return a
	}
	b.same(what, sorted(b.gave(held, err)), sorted(python))
}

var aMoment = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?([+-]\d\d(:\d\d)?|Z)`)

// timeless writes "now" for the moments of this run, and "in ten minutes" for those of ten minutes after: the clock is read
// by each side on its own. What it takes for one or the other does not depend on when it is asked: a moment drawn there
// reads the same on both sides.
func (b *beside) timeless(text string) string {
	const longest = 5 * time.Minute // of a sequence of calls
	return aMoment.ReplaceAllStringFunc(text, func(moment string) string {
		at, _, err := pytime.Parse(moment)
		if err != nil {
			b.t.Fatalf("%s: %v", moment, err)
		}
		switch after := at.Sub(b.began); {
		case after > 0 && after < longest:
			return "now"
		case after > 10*time.Minute && after < 10*time.Minute+longest:
			return "in ten minutes"
		}
		return moment
	})
}

// sameIds makes the next id of a table the same on both sides. A row the server refuses for a text that is too long takes an
// id or not, as the server made its plan of the statement on that connection.
func (b *beside) sameIds(table string) {
	b.t.Helper()
	b.both("SELECT setval('" + table + "_id_seq', (SELECT coalesce(max(id), 0) + 1 FROM " + table + "))")
}

// sameRows holds every row of every table of ours to the Python's, once there are some.
func (b *beside) sameRows() {
	b.t.Helper()
	if b.sameTables() == 0 {
		b.t.Error("no row was written")
	}
}

// sameTables does it at any time, and says how many rows of ours there are.
func (b *beside) sameTables() (filled int) {
	b.t.Helper()
	const (
		here   = " FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p') "
		tables = "SELECT c.relname::text" + here + "AND NOT c.relispartition ORDER BY 1"
		parts  = "SELECT c.relname || ' ' || pg_get_expr(c.relpartbound, c.oid)" + here + "AND c.relispartition ORDER BY 1"
	)
	names := texts(b.t, b.rows[0], tables)
	if others := texts(b.t, b.rows[1], tables); !slices.Equal(names, others) {
		b.t.Fatalf("the tables are %v, and the Python's %v", names, others)
	}
	if ours, others := texts(b.t, b.rows[0], parts), texts(b.t, b.rows[1], parts); !slices.Equal(ours, others) {
		b.t.Errorf("the partitions are %v, and the Python's %v", ours, others)
	}
	for _, name := range names {
		var held [2][]string
		for side, c := range b.rows {
			for _, row := range texts(b.t, c, "SELECT to_jsonb(kept)::text FROM "+name+" kept") {
				held[side] = append(held[side], b.timeless(b.opened(name, row)))
			}
			slices.Sort(held[side])
		}
		filled += len(held[0])
		if !slices.Equal(held[0], held[1]) {
			ours, python := apart(held[0], held[1])
			b.t.Errorf("%s: %d rows, and %d of the Python's; Go alone has\n%s\nand Python alone\n%s", name, len(held[0]), len(held[1]), ours, python)
		}
	}
	return filled
}

// apart gives the first rows each side has alone.
func apart(ours, python []string) (string, string) {
	alone := func(rows, others []string) string {
		left := slices.DeleteFunc(slices.Clone(rows), func(row string) bool { return slices.Contains(others, row) })
		return strings.Join(left[:min(3, len(left))], "\n")
	}
	return alone(ours, python), alone(python, ours)
}

// What the draws are made of. Ids come from a small pool, so that a row is often met again; moments fall around the ends
// of the days, those of UTC and those of the server's zone, and some are the same.

// oneOf draws one of them.
func oneOf[T any](b *beside, all ...T) T { return all[b.IntN(len(all))] }

// orNone is the value, or none once in so many.
func orNone[T any](b *beside, in int, value T) *T {
	if b.IntN(in) == 0 {
		return nil
	}
	return &value
}

func (b *beside) id(kind string) string { return fmt.Sprintf("%s %d", kind, b.IntN(pool(kind))) }

// pool is how many ids there are of a kind.
func pool(kind string) int {
	if kind == "position" { // whose row is written once, and says the most
		return 60
	}
	return 20
}

func (b *beside) price() float64 { return pynum.Round(b.Float64()*20, 2) }

func (b *beside) percent() float64 { return pynum.Round(b.NormFloat64()*8, 2) }

// recently is a moment of the last days, mostly of today.
func (b *beside) recently() time.Time {
	const day = 24 * time.Hour
	midnight := pytime.DateOf(time.Now().UTC()).At(0, 0, 0, time.UTC)
	within := time.Duration(b.Int64N(int64(day))).Truncate(oneOf(b, time.Microsecond, time.Millisecond, time.Second))
	if b.IntN(3) == 0 { // the same moment as another's
		within = time.Duration(8+4*b.IntN(2)) * time.Hour
	}
	switch b.IntN(8) {
	case 0:
		return midnight.Add(time.Duration(b.IntN(3)-1)*day - time.Duration(b.IntN(3))*time.Hour + time.Duration(b.IntN(3)-1)*time.Microsecond)
	case 1, 2:
		return midnight.Add(within - time.Duration(b.IntN(9))*day)
	case 3:
		return midnight.AddDate(-b.IntN(5), -b.IntN(12), 0).Add(within)
	}
	return midnight.Add(within)
}

// moments are those that a column of a table of ours holds, in order.
func (b *beside) moments(table, column string) []time.Time {
	b.t.Helper()
	rows, err := b.rows[0].Query(b.t.Context(), fmt.Sprintf("SELECT %s FROM %s WHERE %[1]s IS NOT NULL ORDER BY 1", column, table))
	if err != nil {
		b.t.Fatal(err)
	}
	moments, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		b.t.Fatal(err)
	}
	return moments
}

// between is a stretch of time, either end of which is one of those moments half of the time.
func (b *beside) between(table, column string) (from, until time.Time) {
	b.t.Helper()
	moments := b.moments(table, column)
	end := func() time.Time {
		if len(moments) > 0 && b.IntN(2) == 0 {
			return moments[b.IntN(len(moments))].UTC()
		}
		return b.recently()
	}
	if from, until = end(), end(); until.Before(from) {
		return until, from
	}
	return from, until
}

// written is a moment as Saxo writes it, or a signal, or WATA itself; or a text that is none.
func (b *beside) written(at time.Time) *string {
	switch b.IntN(14) {
	case 0:
		return nil
	case 1:
		return new(oneOf(b, "", "  "))
	case 2:
		return new(oneOf(b, "soon", "2026-13-45T00:00:00Z", "2026-12-23 25:00:00", "2026-12-23T10:00:00+01:00Z"))
	case 3:
		return new(" " + at.Format(time.DateTime) + "\n")
	case 4:
		return new(pytime.ISO(at.In(pytime.MustZone("Europe/Paris"))))
	case 5:
		return new(pytime.ISONaive(at))
	}
	return new(at.Format("2006-01-02T15:04:05.000000Z"))
}

// read is the moment of a text, as a service gives it to this package.
func read(text *string, field string) (time.Time, error) {
	if text == nil {
		return time.Time{}, nil
	}
	return postgres.Moment(*text, field)
}

// null is what the Python is given for a text that is "" here when there is none.
func null(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func (b *beside) instrument() postgres.Instrument {
	return postgres.Instrument{
		Name:     orNone(b, 8, oneOf(b, "Turbo Long Nasdaq 100 - 25,000", "“Turbo” é\t'x' \\ \"y\"", "")),
		Symbol:   orNone(b, 8, oneOf(b, "AB12C:xmil", "")),
		Currency: orNone(b, 8, "EUR"),
		UIC:      orNone(b, 8, b.IntN(1<<31)),
	}
}

// named are the fields of an instrument, as the Python names them.
func named(i postgres.Instrument) *pyjson.Object {
	return pyjson.Obj("instrument_name", i.Name, "instrument_symbol", i.Symbol, "instrument_uic", i.UIC, "instrument_currency", i.Currency)
}
