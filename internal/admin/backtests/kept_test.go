package backtests

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// A signal that was sent holds what the trader made of it: its moments are written there as the row's own are.
func TestTheMomentsOfARowAreWrittenAtAnyDepth(t *testing.T) {
	raised := time.Date(2026, 12, 22, 18, 46, 20, 701_800_000, time.FixedZone("CET", 3600))
	rows := keptRows([]*pyjson.Object{pyjson.Obj(
		"raised_at", raised, "day", pytime.NewDate(2026, 12, 22), "trader", pyjson.Obj("decided_at", raised.Add(time.Second), "reason", nil),
		"tries", []any{raised, "again"}, "price", 4.5,
	)})
	const want = `[{"raised_at": "2026-12-22T17:46:20.701800Z", "day": "2026-12-22", ` +
		`"trader": {"decided_at": "2026-12-22T17:46:21.701800Z", "reason": null}, ` +
		`"tries": ["2026-12-22T17:46:20.701800Z", "again"], "price": 4.5}]`
	got, err := pyjson.Marshal(rows, pyjson.Style{})
	if err != nil || string(got) != want {
		t.Errorf("it is written %s, %v", got, err)
	}
}
