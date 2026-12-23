package logs

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// mostTrades is how many trades' timings are shown.
const mostTrades = 1000

// timingFile is what the trader writes of a day's trades, a line each.
var timingFile = regexp.MustCompile(`^execution_timing_(\d{4}-\d{2}-\d{2})\.jsonl$`)

// tradeSteps are a trade's, in the order the trader takes them. Each has the milliseconds since the trade began.
var tradeSteps = []string{
	"scale_calculated", "turbo_found", "spending_power_fetched", "amount_calculated", "order_placed", "position_confirmed", "db_persisted",
}

// Timings are how long the trader took over the trades of the last days, today's included, the newest first.
func (f Folder) Timings(today pytime.Date, days int) (*pyjson.Object, error) {
	trades := []*pyjson.Object{}
	for _, name := range f.timingFiles(today.Add(1 - days)) {
		content, err := os.ReadFile(filepath.Join(string(f), name))
		if err != nil {
			return nil, err
		}
		var written []*pyjson.Object
		for _, line := range pytext.SplitLines(pytext.Decode(content)) {
			value, _ := pyjson.UnmarshalString(line)
			record, _ := value.(*pyjson.Object)
			if steps, is := record.Get("steps").(*pyjson.Object); is {
				written = append(written, timed(record, steps))
			}
		}
		slices.Reverse(written)
		if trades = append(trades, written...); len(trades) >= mostTrades {
			trades = trades[:mostTrades]
			break
		}
	}
	var totals []pynum.Number
	for _, trade := range trades {
		if total, is := pyjson.Kept(trade.Get("total_ms")); is {
			totals = append(totals, total)
		}
	}
	slices.SortStableFunc(totals, func(a, b pynum.Number) int { return cmp.Compare(a.Float(), b.Float()) })
	summary := pyjson.Obj("trade_count", len(trades), "median_total_ms", nil, "p90_total_ms", nil, "slowest_total_ms", nil)
	if n := len(totals); n > 0 {
		summary.Set("median_total_ms", middle(totals))
		summary.Set("p90_total_ms", totals[min(int(float64(n)*0.9), n-1)])
		summary.Set("slowest_total_ms", totals[n-1])
	}
	return pyjson.Obj("steps", tradeSteps, "entries", trades, "summary", summary), nil
}

func middle(sorted []pynum.Number) pynum.Number {
	half := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[half]
	}
	return pynum.Real((sorted[half-1].Float() + sorted[half].Float()) / 2)
}

// timingFiles are those of a day and of those after it, the newest first.
func (f Folder) timingFiles(since pytime.Date) []string {
	entries, _ := os.ReadDir(string(f))
	var names []string
	for _, entry := range entries {
		if parts := timingFile.FindStringSubmatch(entry.Name()); parts != nil {
			if day, err := pytime.ParseDate(parts[1]); err == nil && !day.Before(since) {
				names = append(names, entry.Name())
			}
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	return names
}

func timed(record, steps *pyjson.Object) *pyjson.Object {
	marks, total := &pyjson.Object{}, any(nil)
	for _, step := range tradeSteps {
		mark, is := pyjson.Kept(steps.Get(step))
		if !is {
			continue
		}
		marks.Set(step, steps.Get(step))
		if most, some := pyjson.Kept(total); !some || mark.Float() > most.Float() {
			total = steps.Get(step)
		}
	}
	return pyjson.Obj("timestamp", record.Get("timestamp"), "action", record.Get("action"), "confidence", record.Get("confidence"),
		"position_scale", record.Get("position_scale"), "steps", marks, "total_ms", total)
}
