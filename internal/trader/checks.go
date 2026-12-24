package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/turbo"
)

// Day is what the checks read of WATA's rows (postgres.DB).
type day interface {
	RiskState(ctx context.Context) (postgres.RiskState, error)
	OpenPositions(ctx context.Context) ([]postgres.OpenPosition, error)
	PercentToday(ctx context.Context) (float64, error)
	TradesToday(ctx context.Context) (int, error)
	ResultsToday(ctx context.Context) ([]float64, error)
}

// checks are what an entry goes through before anything is sold or bought for it.
type checks struct {
	rules   *rules.Entry
	indices *pyjson.Object
	rows    day
	guard   *guard
	worth   func(ctx context.Context) *float64 // the account's value, nil when Saxo does not say it
	login   func() string                      // why no entry is taken while Saxo does not renew the login, "" while it does
}

// check is one of them. What refuses the entry is a *rules.Refusal; any other error is a check that could not be made.
type check struct {
	name string
	run  func(ctx context.Context, e *entry) error
	// rehearsed says that it is gone through between two signals too (warm.go). The account guard never is, which can pause
	// the entries and say so, nor what only looks at a value in hand.
	rehearsed bool
}

// all are the checks in their order: the first that refuses is the reason that is kept.
func (c *checks) all() []check {
	return []check{
		{"the signal's age", c.age, true},
		{"market hours", c.market, true},
		{"US releases", c.release, true},
		{"the index", c.index, false},
		{"the pause", c.pause, true},
		{"the account guard", c.account, false},
		{"Saxo's login", c.renewed, false},
		{"open positions", c.positions, true},
		{"the day's result", c.dayResult, true},
		{"the cooldown after a loss", c.cooldown, true},
		{"the day's trades", c.trades, true},
		{"the day's breakers", c.breakers, true},
		{"the signal's confidence", c.confident, false},
	}
}

func (c *checks) age(_ context.Context, e *entry) error {
	raised, err := e.moment("alert_timestamp")
	if err != nil {
		return err
	}
	now := pytime.Now()
	return e.said(c.rules.Age(epoch(now), epoch(raised)), slog.LevelError, fmt.Sprintf("The signal is too old. Current time: %s, Signal time: %s", pytime.Text(now), pytime.Text(raised)))
}

func (c *checks) market(_ context.Context, e *entry) error {
	at, err := e.moment("signal_timestamp")
	if err != nil {
		return err
	}
	now := pytime.Now()
	no := c.rules.Market(epoch(now))
	if no == nil {
		return nil
	}
	hours := &c.rules.Hours
	local := now.In(hours.Zone)
	moments := fmt.Sprintf(" Current time: %s, Signal time: %s", pytime.Text(local), pytime.Text(at))
	switch {
	case slices.Contains(hours.Closed, local.Format("02/01/2006")):
		return e.said(no, slog.LevelError, no.Reason)
	case no.Rule == rules.MarketHours:
		return e.said(no, slog.LevelError, "Breaking trading rule : The signal is outside of market hours."+moments)
	case strings.HasPrefix(no.Reason, "Signal is refused due to risky"):
		return e.said(no, slog.LevelError, "Breaking trading rule: The signal is refused due to risky market hours."+moments)
	}
	return e.refused(no) // a holiday, or an early close of the US market
}

func (c *checks) release(_ context.Context, e *entry) error {
	return e.refused(c.rules.Release(epoch(pytime.Now())))
}

func (c *checks) index(_ context.Context, e *entry) error {
	if no := c.rules.Indice(e.indice); no != nil {
		return e.said(no, slog.LevelError, no.Reason)
	}
	e.underlying = c.indices.Get(e.indice)
	return nil
}

func (c *checks) pause(ctx context.Context, e *entry) error {
	state, err := c.rows.RiskState(ctx)
	if err != nil {
		return err
	}
	if state.PausedSince.IsZero() {
		return nil
	}
	by := "the operator"
	switch {
	case !state.PausedByAccountGuard.IsZero():
		by = "the account guard"
	case !state.PausedByEdgeGuard.IsZero():
		by = "the edge guard"
	}
	return e.refused(rules.Paused(by, state.PausedSince.UTC()))
}

func (c *checks) account(ctx context.Context, e *entry) error {
	if !c.rules.Guard.On() {
		return nil
	}
	reason, err := c.guard.watch(ctx, c.worth(ctx))
	if err != nil || reason == "" {
		return err
	}
	return e.refused(rules.Tripped(reason))
}

func (c *checks) renewed(context.Context, *entry) error {
	if reason := c.login(); reason != "" {
		return &rules.Refusal{Rule: "saxo_login", Reason: reason}
	}
	return nil
}

func (c *checks) positions(ctx context.Context, e *entry) error {
	open, err := c.rows.OpenPositions(ctx)
	if err != nil {
		return err
	}
	e.flat = len(open) == 0
	if slices.ContainsFunc(open, func(one postgres.OpenPosition) bool { return one.Direction == string(e.direction) }) {
		return rules.AlreadyOpen(e.direction)
	}
	return nil
}

// dayResult lets an entry through when the day's result cannot be read, as it always did.
func (c *checks) dayResult(ctx context.Context, e *entry) error {
	percent, err := c.rows.PercentToday(ctx)
	if err != nil {
		e.log.Error("Error checking daily profit: " + err.Error())
		return nil //nolint:nilerr // said, and the entry goes on
	}
	no := c.rules.DayResult(percent)
	if no != nil && no.Rule == rules.DayLoss {
		return e.said(no, slog.LevelError, no.Reason)
	}
	return e.refused(no)
}

func (c *checks) cooldown(ctx context.Context, e *entry) error {
	if c.rules.Limits.CooldownMinutes.Float() <= 0 {
		return nil
	}
	state, err := c.rows.RiskState(ctx)
	if err != nil || state.LastLoss.IsZero() {
		return err
	}
	return e.refused(c.rules.AfterLoss(epoch(pytime.Now()), epoch(state.LastLoss)))
}

func (c *checks) trades(ctx context.Context, e *entry) error {
	if c.rules.Limits.MaxTrades.Float() <= 0 {
		return nil
	}
	count, err := c.rows.TradesToday(ctx)
	if err != nil {
		return err
	}
	return e.refused(c.rules.TradesToday(count))
}

func (c *checks) breakers(ctx context.Context, e *entry) error {
	if !c.rules.Limits.Breakers.On() {
		return nil
	}
	results, err := c.rows.ResultsToday(ctx)
	if err != nil {
		return err
	}
	return e.refused(c.rules.Breakers(results))
}

func (c *checks) confident(_ context.Context, e *entry) error {
	return e.refused(c.rules.Confident(e.confidence))
}

// stands says whether the signal itself is to be believed, whatever refused the entry: its age, its index, its confidence,
// looked at again since the entry may have been refused before the last two were.
func (c *checks) stands(ctx context.Context, e *entry) bool {
	return c.age(ctx, e) == nil && c.index(ctx, e) == nil && c.confident(ctx, e) == nil
}

// epoch is a moment as the rules count it, in seconds.
func epoch(at time.Time) float64 { return float64(at.UnixMicro()) / 1e6 }

// refusalIn is the refusal an error is, nil when it is none.
func refusalIn(err error) *rules.Refusal {
	no, _ := errors.AsType[*rules.Refusal](err)
	return no
}

// otherSide is the direction an entry turns against.
func otherSide(direction turbo.Direction) turbo.Direction {
	if direction == turbo.Long {
		return turbo.Short
	}
	return turbo.Long
}
