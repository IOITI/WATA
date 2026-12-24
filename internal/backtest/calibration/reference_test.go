package calibration

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

var compact = pyjson.Style{Compact: true}

// table is one the rows of a question come from (conformance/reference/execution.py).
type table struct {
	name, sql string
	columns   []string
}

var tables = []table{
	{"signals", signalsSQL, []string{"signal_timestamp", "received_timestamp", "decided_at", "outcome", "position_id"}},
	{"orders", ordersSQL, []string{
		"order_id", "purpose", "position_id", "sent_at", "accepted_at", "outcome", "instrument_uic", "position_open_price", "position_close_price",
		"position_close_reason",
	}},
	{"quotes", QuotesSQL, []string{"order_id", "bid_close", "ask_close"}},
	{"bars", barsSQL, []string{"order_id", "instrument_id", "ts", "bid_open", "bid_high", "bid_low", "bid_close", "ask_open", "ask_close"}},
	{"requests", requestsSQL, []string{"requested_at", "purpose", "outcome", "error_code"}},
}

// The columns that hold a moment, which a question gives in microseconds.
var moments = map[string]bool{
	"signal_timestamp": true, "received_timestamp": true, "decided_at": true, "sent_at": true, "accepted_at": true, "requested_at": true,
}

// recorder is a database of a question's rows. It keeps what it was asked.
type recorder struct {
	rows  map[string][]*pyjson.Object
	asked []any
}

func rowsOf(text string) (*recorder, error) {
	kept, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil, err
	}
	r := &recorder{rows: map[string][]*pyjson.Object{}}
	for _, one := range tables {
		for _, values := range kept.(*pyjson.Object).Get(one.name).([]any) {
			row := &pyjson.Object{}
			for i, value := range values.([]any) {
				if at, is := value.(int64); is && moments[one.columns[i]] {
					value = time.UnixMicro(at).UTC()
				}
				row.Set(one.columns[i], value)
			}
			r.rows[one.sql] = append(r.rows[one.sql], row)
		}
	}
	return r, nil
}

func (r *recorder) Objects(_ context.Context, sql string, arguments ...any) ([]*pyjson.Object, error) {
	for _, one := range tables {
		if one.sql != sql {
			continue
		}
		asked := []any{one.name}
		for _, argument := range arguments {
			switch given := argument.(type) {
			case time.Time:
				argument = given.UnixMicro()
			case []time.Time:
				micros := make([]int64, len(given))
				for i, at := range given {
					micros[i] = at.UnixMicro()
				}
				argument = micros
			}
			asked = append(asked, argument)
		}
		r.asked = append(r.asked, asked)
		return r.rows[sql], nil
	}
	return nil, fmt.Errorf("asked for %q", sql)
}

func said(value any) string { return string(pyjson.MustMarshal(value, compact)) }

func TestWhatWATAsOrdersTookAndCostIsWhatPythonFinds(t *testing.T) {
	type question struct {
		Zone    string `json:"zone"`
		Rows    string `json:"rows"`
		Asked   string `json:"asked"`
		Samples string `json:"samples"`
		Measure string `json:"measure"`
	}
	from, until := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"samples", "measure"} {
		reference.Each(t, name, func(c question) error {
			database, err := rowsOf(c.Rows)
			if err != nil {
				return err
			}
			rows, err := Read(t.Context(), database, from, until)
			if err != nil {
				return err
			}
			about := c.Rows[:min(300, len(c.Rows))]
			if asked := said(database.asked); asked != c.Asked {
				return reference.Different("what the database is asked for "+about, asked, c.Asked)
			}
			if samples := said(Object(rows.Samples())); samples != c.Samples {
				return reference.Different("the measures of "+about, samples, c.Samples)
			}
			if measure := said(rows.Measure(pytime.MustZone(c.Zone))); measure != c.Measure {
				return reference.Different("what is said of "+about, measure, c.Measure)
			}
			return nil
		})
	}
}

// But for the order of the signals and of the orders, which Python leaves to the database.
func TestTheDatabaseIsAskedInPythonsWords(t *testing.T) {
	ordered := map[string]string{"signals": "ORDER BY decided_at, signal_uuid\n", "orders": "ORDER BY e.sent_at, e.order_id\n"}
	reference.Each(t, "statements", func(c map[string]string) error {
		for _, one := range tables {
			if want := c[one.name] + ordered[one.name]; strings.TrimSpace(one.sql) == "" || one.sql != want {
				return reference.Different("the question of the "+one.name, one.sql, want)
			}
		}
		return nil
	})
}
