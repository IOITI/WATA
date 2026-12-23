package book

import (
	"context"
	"math"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Balances are the account's values as each daily report wrote them, the first one first.
func (b *Book) Balances(ctx context.Context) ([]*pyjson.Object, error) {
	return b.DB.Objects(ctx, "SELECT date_day, total_value, recorded_at FROM account_balance_history ORDER BY date_day ASC")
}

// Balance is the last value written of the account, false before the first.
func (b *Book) Balance(ctx context.Context) (float64, bool, error) {
	return b.balance(ctx, "")
}

// BalanceBefore is the value that the last report before a day wrote: what the account held that morning.
func (b *Book) BalanceBefore(ctx context.Context, day pytime.Date) (float64, bool, error) {
	return b.balance(ctx, "AND date_day < $1", day.String())
}

func (b *Book) balance(ctx context.Context, which string, given ...any) (float64, bool, error) {
	type value struct{ Total float64 }
	found, err := postgres.IfMade(postgres.Rows[value](ctx, b.DB,
		"SELECT total_value FROM account_balance_history WHERE total_value IS NOT NULL "+which+" ORDER BY date_day DESC LIMIT 1", given...))
	if len(found) == 0 || math.IsNaN(found[0].Total) {
		return 0, false, err
	}
	return found[0].Total, true, nil
}
