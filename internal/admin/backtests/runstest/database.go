package runstest

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/backtest/calibration"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// database stands for WATA's, as a step fills it: what each reading finds, or that it is down for it. What it is asked is
// heard. conformance/reference/console_requests.py is the same in Python.
type database struct {
	life *Living
	of   *pyjson.Object
}

// down is what a database says that is not there.
var down = sync.OnceValue(func() error {
	db, err := postgres.Open("postgres://nobody@127.0.0.1:9/nowhere", postgres.Options{}, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	db.Close()
	return db.Ping(context.Background())
})

func (d *database) isDown(reading string) bool {
	return slices.Contains(d.of.List("down"), any(reading))
}

func (d *database) read(name string, asked ...any) ([]*pyjson.Object, error) {
	d.life.hear(strings.TrimSpace("read " + name + " " + strings.TrimSpace(fmt.Sprintln(asked...))))
	if d.isDown(name) {
		return nil, down()
	}
	many := d.of.In(name)
	if many == nil {
		return append([]*pyjson.Object{}, rows(d.of, name)...), nil // none found is no failure
	}
	row := rows(pyjson.Obj("rows", []any{many.In("row")}), "rows")[0] // so many of it, one after the other
	rows := make([]*pyjson.Object, count(many, "times"))
	for i := range rows {
		rows[i] = row.Clone().Set("id", int64(i+1)).
			Set("raised_at", row.Get("raised_at").(time.Time).Add(time.Duration(i*count(many, "every"))*time.Second))
	}
	return rows, nil
}

func (d *database) Balance(context.Context) (float64, bool, error) {
	_, err := d.read("balance")
	value, is := pyjson.Number(d.of.Get("balance"))
	return value, is, err
}

func (d *database) BalanceBefore(_ context.Context, day pytime.Date) (float64, bool, error) {
	_, err := d.read("balance_before", day)
	value, is := pyjson.Number(d.of.Get("balance_before"))
	return value, is, err
}

func (d *database) Performance(_ context.Context, days book.Days) (*book.Performance, error) {
	rows, err := d.read("performance", days.From)
	if err != nil {
		return nil, err
	}
	made := &book.Performance{}
	for _, row := range rows {
		one := book.Day{Day: row.Get("day_date").(pytime.Date)}
		one.Figures.Trades = count(row, "trade_count")
		one.Percent, _ = pyjson.Number(row.Get("performance_percent"))
		made.Days = append(made.Days, one)
	}
	return made, nil
}

func (d *database) Received(_ context.Context, days book.Days) ([]*pyjson.Object, error) {
	return d.read("received", days.From, days.To)
}

func (d *database) ClosedPositions(_ context.Context, days book.Days) ([]*pyjson.Object, error) {
	return d.read("positions", days.From, days.To)
}

func (d *database) RaisedBy(_ context.Context, rule string, days book.Days, most int) ([]*pyjson.Object, error) {
	return d.read("raised", rule, days.From, days.To, most)
}

func (d *database) TurboDays(_ context.Context, indice string, first, last pytime.Date) (days []book.TurboDay, err error) {
	rows, err := d.read("turbos", indice, first, last)
	for _, row := range rows {
		days = append(days, book.TurboDay{
			Day: row.Get("day").(pytime.Date), Direction: row.Text("direction"), Turbos: int64(count(row, "turbos")),
			First: row.Get("first_ts").(time.Time), Last: row.Get("last_ts").(time.Time),
		})
	}
	return days, err
}

func (d *database) counted(name string, asked ...any) (map[pytime.Date]int64, error) {
	rows, err := d.read(name, asked...)
	days := map[pytime.Date]int64{}
	for _, row := range rows {
		days[row.Get("day").(pytime.Date)] = int64(count(row, name))
	}
	return days, err
}

func (d *database) Listened(_ context.Context, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return d.counted("listened", first, last)
}

func (d *database) RecorderBars(_ context.Context, instrument int64, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return d.counted("bars", "saxo", instrument, first, last)
}

func (d *database) FeedBars(_ context.Context, epic string, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return d.counted("bars", "capital", epic, first, last)
}

// Objects answers the questions that WATA's orders are measured from. The first stands for them all in what is heard.
func (d *database) Objects(_ context.Context, sql string, between ...any) ([]*pyjson.Object, error) {
	orders := d.of.In("orders")
	switch {
	case strings.Contains(sql, "FROM order_execution"):
		return rows(orders, "orders"), nil
	case strings.Contains(sql, "JOIN LATERAL"):
		return rows(orders, "quotes"), nil
	case strings.Contains(sql, "price_bar_10s"):
		return rows(orders, "bars"), nil
	case strings.Contains(sql, "FROM order_request"):
		return rows(orders, "requests"), nil
	}
	for i, at := range between {
		between[i] = pytime.ISO(at.(time.Time).UTC())
	}
	d.life.hear("read orders " + strings.TrimSpace(fmt.Sprintln(between...)))
	if d.isDown("orders") {
		return nil, down()
	}
	return rows(orders, "signals"), nil
}

func (l *Living) requests(given *pyjson.Object) *backtests.Requests {
	zone := time.UTC
	if name := given.Text("zone"); name != "" {
		zone = pytime.MustZone(name)
	}
	return l.reading(&database{l, given.In("database")}, zone)
}

// reading is what reads a database before a run is asked for.
func (l *Living) reading(of *database, zone *time.Location) *backtests.Requests {
	return &backtests.Requests{Runs: l.Runs, Book: of, Orders: of, Prices: providers.NewHistory(filepath.Join(l.root, "prices")), Zone: zone}
}

// ofTheirDatabase are the steps that read a database of their own before a run is asked for.
var ofTheirDatabase = map[string]do{
	"ask": func(l *Living, given *pyjson.Object) (any, error) {
		body, _ := given.Get("body").(*pyjson.Object)
		return l.requests(given).Ask(context.Background(), body, by(given))
	},
	"balance": func(l *Living, given *pyjson.Object) (any, error) {
		value, err := l.requests(given).Balance(context.Background())
		return pyjson.OrNull(value), err
	},
	"measured_orders": func(l *Living, given *pyjson.Object) (any, error) {
		orders, err := l.requests(given).MeasuredOrders(context.Background())
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("from", orders.From.String(), "to", orders.To.String(), "samples", calibration.Object(orders.Samples)), nil
	},
	"newest_raised": func(l *Living, given *pyjson.Object) (any, error) {
		q := l.requests(given)
		first, rows, err := q.NewestRaised(context.Background(), "0123456789ab", given.Text("name"), day(given, "from"), day(given, "to"), q.Zone)
		ids := []any{}
		for _, row := range append(slices.Clone(rows[:min(2, len(rows))]), rows[max(0, len(rows)-2):]...) {
			ids = append(ids, row.Get("id"))
		}
		return []any{first.String(), len(rows), ids}, err
	},
	"coverage": func(l *Living, given *pyjson.Object) (any, error) {
		return l.requests(given).Coverage(context.Background(), backtests.Period{
			First: day(given, "from"), Last: day(given, "to"), Indice: given.Text("indice"), Asset: given.Text("asset"),
			Source: given.Text("source"), Rule: given.Text("rule"),
		})
	},
	"execution": func(l *Living, given *pyjson.Object) (any, error) {
		ends := make([]*pytime.Date, 2)
		for i, end := range []string{"from", "to"} {
			if given.Get(end) != nil {
				ends[i] = new(day(given, end))
			}
		}
		found, err := l.requests(given).Execution(context.Background(), ends[0], ends[1])
		return pyjson.Obj("from", found.Get("from"), "to", found.Get("to")), err // what is measured has questions of its own
	},
}
