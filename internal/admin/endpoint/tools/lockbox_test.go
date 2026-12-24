package tools

import (
	"context"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/book"
	"github.com/IOITI/wata/internal/admin/ledger"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

type positionOf struct {
	Records
	opened time.Time
}

func (p positionOf) Position(context.Context, string) (*book.Position, error) {
	return &book.Position{Row: pyjson.Obj("position_id", "5001", "execution_time_open", p.opened)}, nil
}

// The days of the lock box are looked at by no study and no reading of the data: each is refused before anything is read.
func TestNoStudyNorReadingLooksAtTheLockBox(t *testing.T) {
	b, _, _ := writing(t)
	b.answer("lockbox_set", pyjson.Obj("start_day", "2026-10-14", "end_day", "2026-10-20"))
	// Nothing is behind these: a tool that read anything would fail otherwise than by the lock box.
	b.research.Records = positionOf{opened: time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)}
	b.research.TradeLedger = func(_ context.Context, from, to *pytime.Date) (*ledger.Ledger, error) {
		return &ledger.Ledger{From: *from, To: *to}, nil
	}
	period := func(with ...any) *pyjson.Object {
		given := pyjson.Obj("start_day", "2026-10-13", "end_day", "2026-10-15")
		for i := 0; i < len(with); i += 2 {
			given.Set(with[i].(string), with[i+1])
		}
		return given
	}
	source := "//@version=6\nindicator('x')\nplot(close)\n"
	mapped := pyjson.Obj("Up", "long")
	for _, c := range []struct {
		tool  string
		given *pyjson.Object
	}{
		{"data_bars", period("asset", "capital/US100")},
		{"data_signals", period()},
		{"data_trades", period()},
		{"data_orders", period()},
		{"data_execution", period("part", "trades")},
		{"data_execution", period("part", "ledger")},
		{"data_position", pyjson.Obj("position_id", "5001")},
		{"pine_run", period("asset", "capital/US100", "source", source)},
		{"pine_signals", period("asset", "capital/US100", "source", source, "alerts", mapped)},
		{"pine_compare", period("asset", "capital/US100", "source", source, "alerts", mapped)},
		{"pine_rule_check", period("asset", "capital/US100", "source", source)},
		{"chart_view", pyjson.Obj("day", "2026-10-14", "asset", "capital/US100")},
	} {
		b.refuses("are the lock box", c.tool, c.given)
	}
	if len(b.studied) != 0 {
		t.Error("studied", b.studied)
	}
	// A run test that names no period is told which days to leave out.
	b.call("pine_rule_check", pyjson.Obj("asset", "capital/US100", "source", source))
	if len(b.studied) != 1 || string(pyjson.MustMarshal(b.studied[0].Get("avoid"), pyjson.Style{})) != `[["2026-10-14", "2026-10-20"]]` {
		t.Error(b.studied)
	}
}
