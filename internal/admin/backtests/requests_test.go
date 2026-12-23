package backtests

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// holding stands for WATA's database, as a step fills it: conformance/reference/console_requests.py. What it is asked is
// heard.
type holding struct {
	life *living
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

func (h *holding) read(name string, asked ...any) ([]*pyjson.Object, error) {
	h.life.hear(strings.TrimSpace("read " + name + " " + strings.TrimSpace(fmt.Sprintln(asked...))))
	if slices.Contains(h.of.List("down"), any(name)) {
		return nil, down()
	}
	many := h.of.In(name)
	if many == nil {
		return rowsOf(h.of, name), nil
	}
	row := rowsOf(pyjson.Obj("rows", []any{many.In("row")}), "rows")[0] // so many of it, one after the other
	rows := make([]*pyjson.Object, count(many, "times"))
	for i := range rows {
		rows[i] = row.Clone().Set("id", int64(i+1)).
			Set("raised_at", row.Get("raised_at").(time.Time).Add(time.Duration(i*count(many, "every"))*time.Second))
	}
	return rows, nil
}

func (h *holding) Balance(context.Context) (float64, bool, error) {
	_, err := h.read("balance")
	value, is := pyjson.Number(h.of.Get("balance"))
	return value, is, err
}

func (h *holding) Received(_ context.Context, days book.Days) ([]*pyjson.Object, error) {
	return h.read("received", days.From, days.To)
}

func (h *holding) ClosedPositions(_ context.Context, days book.Days) ([]*pyjson.Object, error) {
	return h.read("positions", days.From, days.To)
}

func (h *holding) RaisedBy(_ context.Context, rule string, days book.Days, most int) ([]*pyjson.Object, error) {
	return h.read("raised", rule, days.From, days.To, most)
}

func (h *holding) TurboDays(_ context.Context, indice string, first, last pytime.Date) (days []book.TurboDay, err error) {
	rows, err := h.read("turbos", indice, first, last)
	for _, row := range rows {
		days = append(days, book.TurboDay{
			Day: row.Get("day").(pytime.Date), Direction: row.Text("direction"), Turbos: int64(count(row, "turbos")),
			First: row.Get("first_ts").(time.Time), Last: row.Get("last_ts").(time.Time),
		})
	}
	return days, err
}

func (h *holding) counted(name string, asked ...any) (map[pytime.Date]int64, error) {
	rows, err := h.read(name, asked...)
	days := map[pytime.Date]int64{}
	for _, row := range rows {
		days[row.Get("day").(pytime.Date)] = int64(count(row, name))
	}
	return days, err
}

func (h *holding) Listened(_ context.Context, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return h.counted("listened", first, last)
}

func (h *holding) RecorderBars(_ context.Context, instrument int64, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return h.counted("bars", "saxo", instrument, first, last)
}

func (h *holding) FeedBars(_ context.Context, epic string, first, last pytime.Date) (map[pytime.Date]int64, error) {
	return h.counted("bars", "capital", epic, first, last)
}

// Objects answers what is asked of WATA's orders: none at all. The first of these questions stands for them all.
func (h *holding) Objects(_ context.Context, sql string, between ...any) ([]*pyjson.Object, error) {
	if !strings.Contains(sql, "FROM signal_journal") {
		return nil, nil
	}
	for i, at := range between {
		between[i] = pytime.ISO(at.(time.Time).UTC())
	}
	return h.read("orders", between...)
}

func (l *living) requests(given *pyjson.Object) *Requests {
	zone := time.UTC
	if name := given.Text("zone"); name != "" {
		zone = pytime.MustZone(name)
	}
	holds := &holding{l, given.In("database")}
	return &Requests{Runs: l.Runs, Book: holds, Orders: holds, Prices: providers.NewHistory(filepath.Join(l.root, "prices")), Zone: zone}
}

// reads are the steps that read the database, by the name a step gives them.
var reads = map[string]func(l *living, given *pyjson.Object) (any, error){
	"ask": func(l *living, given *pyjson.Object) (any, error) {
		body, _ := given.Get("body").(*pyjson.Object)
		return l.requests(given).Ask(context.Background(), body, byOf(given))
	},
	"balance": func(l *living, given *pyjson.Object) (any, error) {
		value, err := l.requests(given).Balance(context.Background())
		return pyjson.OrNull(value), err
	},
	"measured_orders": func(l *living, given *pyjson.Object) (any, error) {
		orders, err := l.requests(given).MeasuredOrders(context.Background())
		if err != nil {
			return nil, err
		}
		return orders.object(), nil
	},
	"newest_raised": func(l *living, given *pyjson.Object) (any, error) {
		q := l.requests(given)
		first, rows, err := q.NewestRaised(context.Background(), "0123456789ab", given.Text("name"), day(given, "from"), day(given, "to"), q.Zone)
		ids := []any{}
		for _, row := range append(slices.Clone(rows[:min(2, len(rows))]), rows[max(0, len(rows)-2):]...) {
			ids = append(ids, row.Get("id"))
		}
		return []any{first.String(), len(rows), ids}, err
	},
	"coverage": func(l *living, given *pyjson.Object) (any, error) {
		return l.requests(given).Coverage(context.Background(), Period{
			First: day(given, "from"), Last: day(given, "to"), Indice: given.Text("indice"), Asset: given.Text("asset"),
			Source: given.Text("source"), Rule: given.Text("rule"),
		})
	},
	"execution": func(l *living, given *pyjson.Object) (any, error) {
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

func TestWhatIsReadBeforeARunIsAskedFor(t *testing.T) {
	_ = down() // said once, out of the lives' own time
	of := worldOf(t)
	reference.Each(t, "requests", func(told life) error { return live(t, of, &told) })
}
