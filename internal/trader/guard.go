package trader

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// guarded are the rows the account guard reads and writes (postgres.DB).
type guarded interface {
	RiskState(ctx context.Context) (postgres.RiskState, error)
	HighestBalance(ctx context.Context, since time.Time) (*float64, error)
	PauseByAccountGuard(ctx context.Context, at time.Time) error
}

// guard is the account guard at work, before an entry and between two signals: it pauses the entries once the account is
// worth too little, as the operator would, and says it once.
type guard struct {
	rule rules.AccountGuard
	rows guarded
	say  func(ctx context.Context, text string) error
	log  *slog.Logger

	mu    sync.Mutex
	since time.Time // of the values seen: the start, or the last time the entries were resumed after it
	peak  *float64  // the highest of them
}

// watch looks at what the account is worth, nil when it is not known, which decides nothing. It gives why the entries are
// paused when it has just paused them, "" otherwise.
func (g *guard) watch(ctx context.Context, worth *float64) (reason string, err error) {
	if !g.rule.On() || worth == nil {
		return "", nil
	}
	state, err := g.rows.RiskState(ctx)
	if err != nil || !state.PausedSince.IsZero() {
		return "", err
	}
	peak, err := g.highest(ctx, *worth, state.ResumedAt)
	if err != nil {
		return "", err
	}
	if reason = g.rule.Trip(*worth, peak); reason == "" {
		return "", nil
	}
	if err := g.rows.PauseByAccountGuard(ctx, pytime.Now()); err != nil {
		return "", err
	}
	g.log.Warn("New entries paused by the account guard: " + reason + ".")
	told := g.say(ctx, "⏸️ WATA: new entries paused by the account guard. "+reason+". They stay paused until you resume them from the admin's dashboard.")
	if told != nil {
		g.log.Error("The account guard's pause could not be said on Telegram: " + told.Error())
	}
	return reason, nil
}

// highest is the most the account was worth since the entries were last resumed: as written each day, and as seen since
// this service started.
func (g *guard) highest(ctx context.Context, worth float64, resumed time.Time) (float64, error) {
	g.mu.Lock()
	if resumed.After(g.since) {
		g.peak, g.since = nil, resumed // what was seen before counts no more
	}
	if g.peak == nil || worth > *g.peak {
		g.peak = &worth
	}
	seen := *g.peak
	g.mu.Unlock()
	written, err := g.rows.HighestBalance(ctx, resumed)
	if err != nil || written == nil {
		return seen, err
	}
	return max(seen, *written), nil
}
