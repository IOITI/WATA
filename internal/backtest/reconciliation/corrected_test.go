package reconciliation

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): a backtest of the journal whose trades pair with
// positions that say nothing of what they made failed at its end, all its work lost.
func TestPairsWithoutAResultAreSaidInWords(t *testing.T) {
	trade := &simulated.Trade{ID: 1, SignalID: 7, Day: "2026-12-01", Direction: "long", Turbo: &recorded.Turbo{}, Result: 1.5}
	signal := &simulated.Signal{ID: 7, Source: simulated.FromJournal, Detail: pyjson.Obj("signal_uuid", "u1")}
	journal := []any{pyjson.Obj("signal_uuid", "u1", "position_id", "5001", "outcome", "executed")}
	positions := []any{pyjson.Obj("position_id", "5001", "position_total_performance_percent", nil, "position_close_reason", "Stop")}
	said := Of([]*simulated.Trade{trade}, []*simulated.Signal{signal}, journal, positions).Headline()
	if said.Get("paired") != 1 || !strings.Contains(said.Text("sentence"), "1 trades set beside WATA's positions of the same signals: none of these positions says what it made") {
		t.Errorf("said: %s", pyjson.MustMarshal(said, pyjson.Style{}))
	}
}
