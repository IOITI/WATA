package trader

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/rules"
)

// account are the rows of the account guard.
type account struct {
	state   postgres.RiskState
	written *float64 // the highest day recorded since a resume
	pauses  int
}

func (a *account) RiskState(context.Context) (postgres.RiskState, error)        { return a.state, nil }
func (a *account) HighestBalance(context.Context, time.Time) (*float64, error) { return a.written, nil }
func (a *account) PauseByAccountGuard(_ context.Context, at time.Time) error {
	a.pauses++
	a.state.PausedSince = at
	return nil
}

func guarding(rule rules.AccountGuard, rows *account) (*guard, *int) {
	said := new(int)
	return &guard{rule: rule, rows: rows, log: slog.New(slog.DiscardHandler), say: func(context.Context, string) error { *said++; return nil }}, said
}

func TestTheAccountGuardPausesOnceAndSaysItOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := &account{}
		g, said := guarding(rules.AccountGuard{BelowEUR: 500}, rows)
		if reason, err := g.watch(t.Context(), nil); reason != "" || err != nil || rows.pauses != 0 {
			t.Fatal("an unknown value decides", reason, err)
		}
		worth := 400.0
		reason, err := g.watch(t.Context(), &worth)
		if err != nil || !strings.Contains(reason, "under the account guard's 500 €") || rows.pauses != 1 || *said != 1 {
			t.Fatal(reason, err, rows.pauses, *said)
		}
		if reason, err := g.watch(t.Context(), &worth); reason != "" || err != nil || rows.pauses != 1 || *said != 1 {
			t.Error("paused again while paused:", reason, err, rows.pauses, *said)
		}
	})
}

// The highest is the larger of the days recorded since the entries were last resumed and of what the trader read since;
// what it read before a resume counts no more.
func TestTheGuardsHighestStartsAgainAtAResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		written := 1000.0
		rows := &account{written: &written}
		g, _ := guarding(rules.AccountGuard{DrawdownPercent: 20}, rows)
		watch := func(worth float64) string {
			t.Helper()
			time.Sleep(time.Second)
			reason, err := g.watch(t.Context(), &worth)
			if err != nil {
				t.Fatal(err)
			}
			return reason
		}
		if reason := watch(810); reason != "" {
			t.Fatal(reason)
		}
		if reason := watch(799); !strings.Contains(reason, "(1000.00 €)") {
			t.Fatal("against the day recorded:", reason)
		}
		rows.state, rows.written = postgres.RiskState{ResumedAt: time.Now()}, nil
		if reason := watch(1500); reason != "" {
			t.Fatal(reason)
		}
		if reason := watch(1190); !strings.Contains(reason, "(1500.00 €)") {
			t.Fatal("against what it read:", reason)
		}
		rows.state = postgres.RiskState{ResumedAt: time.Now()}
		if reason := watch(900); reason != "" {
			t.Fatal("what was read before the resume still counts:", reason)
		}
		rows.written = &written
		if reason := watch(1300); reason != "" {
			t.Fatal(reason)
		}
		if reason := watch(1030); !strings.Contains(reason, "(1300.00 €)") {
			t.Fatal("what it read is above the day recorded:", reason)
		}
	})
}
