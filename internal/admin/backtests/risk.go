package backtests

import (
	"iter"

	"github.com/IOITI/wata/internal/admin/dayrisk"
)

// Risks are what the days of a finished run risked, under the loss cap it traded with.
func (r *Runs) Risks(id string) (iter.Seq2[string, *dayrisk.Risk], error) {
	trades, err := r.Trades(id)
	if err != nil {
		return nil, err
	}
	made, err := r.SettingsOf(id)
	if err != nil {
		return nil, err
	}
	return dayrisk.ByDay(trades, dayrisk.Cap(made)), nil
}
