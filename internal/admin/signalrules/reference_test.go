package signalrules

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := value.(*pyjson.Object)
	return found
}

func instant(t *testing.T, text string) time.Time {
	t.Helper()
	at, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestReadinessIsPythons(t *testing.T) {
	type question struct {
		Rule  json.RawMessage `json:"rule"`
		State json.RawMessage `json:"state"`
		Off   bool            `json:"off"`
		Check json.RawMessage `json:"check"`
		Zone  string          `json:"zone"`
		Now   string          `json:"now"`
		Want  []string        `json:"want"`
		Error string          `json:"error"`
	}
	reference.Each(t, "readiness", func(q question) error {
		zone, err := time.LoadLocation(q.Zone)
		if err != nil {
			t.Fatal(err)
		}
		unmet, err := Unmet(object(t, q.Rule), object(t, q.State), Edge{Off: q.Off}, instant(t, q.Now), zone, object(t, q.Check))
		asked := "rule " + string(q.Rule) + " state " + string(q.State) + " check " + string(q.Check) + " " + q.Zone + " " + q.Now
		if (err != nil) != (q.Error != "") {
			return reference.Different(asked, err, q.Error)
		}
		if got, want := reference.Uncounted(strings.Join(unmet, " | ")), strings.Join(q.Want, " | "); err == nil && got != want {
			return reference.Different(asked, got, want)
		}
		return nil
	})
}

func TestARulesBarsAreCountedAsPythonCountsThem(t *testing.T) {
	type question struct {
		Chart    json.RawMessage     `json:"chart"`
		Side     string              `json:"side"`
		Decimals *int                `json:"decimals"`
		Now      reference.Float     `json:"now"`
		Minute   int                 `json:"minute"`
		Start    int64               `json:"start"`
		Restart  int64               `json:"restart"`
		Rows     [][]json.RawMessage `json:"rows"`
		Cut      int                 `json:"cut"`
		AtStart  int                 `json:"at_restart"`
		Loaded   int                 `json:"loaded"`
		Days     json.RawMessage     `json:"days"`
	}
	reference.Each(t, "history", func(q question) error {
		asked := string(q.Chart) + " " + q.Side
		if got := lastRestart(float64(q.Now), q.Minute); got != q.Restart {
			return reference.Different("restart before "+asked, got, q.Restart)
		}
		var rows bars.Rows
		for _, row := range q.Rows {
			values := make([]reference.Float, len(row))
			var at, updates int64
			if err := json.Unmarshal(row[0], &at); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(row[9], &updates); err != nil {
				t.Fatal(err)
			}
			for i := 1; i < 9; i++ {
				// No price is a gap in the column.
				if string(row[i]) == "null" {
					values[i] = reference.Float(bars.Missing())
				} else if err := json.Unmarshal(row[i], &values[i]); err != nil {
					t.Fatal(err)
				}
			}
			price := func(i int) float64 { return float64(values[i]) }
			rows.Add(at, bars.OHLC{Open: price(1), High: price(2), Low: price(3), Close: price(4)},
				bars.OHLC{Open: price(5), High: price(6), Low: price(7), Close: price(8)}, updates)
		}
		chart, err := pine.CheckBars(object(t, q.Chart))
		if err != nil {
			t.Fatal(err)
		}
		counted := HistoryCount{start: q.Start, restart: q.Restart, now: float64(q.Now)}
		if err := counted.Count(chart, bars.Side(q.Side), q.Decimals, rows); err != nil {
			return err
		}
		if counted.AtRestart != q.AtStart || counted.Loaded != q.Loaded {
			return reference.Different("counted "+asked, []int{counted.AtRestart, counted.Loaded}, []int{q.AtStart, q.Loaded})
		}
		// No row at all: Python counts no day either.
		want, err := pyjson.Unmarshal(q.Days)
		if err != nil {
			t.Fatal(err)
		}
		a := string(pyjson.MustMarshal(counted.engineDays(), pyjson.Style{}))
		if b := string(pyjson.MustMarshal(want, pyjson.Style{})); a != b {
			i := 0
			for i < len(a) && i < len(b) && a[i] == b[i] {
				i++
			}
			return reference.Different("days of "+asked, a[max(0, i-200):min(len(a), i+100)], b[max(0, i-200):min(len(b), i+100)])
		}
		return nil
	})
}
