package portfolio

import (
	"cmp"
	"math"
	"slices"

	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/rules"
)

const (
	flat  = 0.05 // a session within this of zero, in points, is neither lost nor won: the day map's tie
	draws = 2000
)

func lost(made float64) bool { return made < -flat }
func won(made float64) bool  { return made > flat }

// Standing is what sessions came to, one after the other.
type Standing struct {
	Sessions, Won, Lost int
	Total, Drawdown     float64 // in percent; the fall is read at the end of the days
	LosingRun           int     // the most sessions lost in a row
	Worst               float64
}

func standing(made []float64) Standing {
	found := Standing{Sessions: len(made), Total: rules.Compounded(made), Drawdown: figures.WorstDrawdown(made)}
	run := 0
	for _, one := range made {
		switch {
		case lost(one):
			run++
			found.Lost, found.LosingRun = found.Lost+1, max(found.LosingRun, run)
		default:
			run = 0
			if won(one) {
				found.Won++
			}
		}
		found.Worst = min(found.Worst, one)
	}
	return found
}

// Object is the standing as it is answered.
func (s Standing) Object() *pyjson.Object {
	return pyjson.Obj("sessions", s.Sessions, "total_percent", s.Total, "worst_drawdown", s.Drawdown, "won", s.Won, "lost", s.Lost,
		"flat", s.Sessions-s.Won-s.Lost, "losing_run", s.LosingRun, "worst_session", pynum.Round(s.Worst, 2))
}

// ranged is where nine totals in ten fall when as many sessions are drawn again from these; nil for a handful of them.
func ranged(made []float64, least int, seed int64) any {
	if len(made) < least {
		return nil
	}
	draw := pyrand.New(seed)
	totals, drawn := make([]float64, draws), make([]float64, len(made))
	for i := range totals {
		for k := range drawn {
			drawn[k] = pyrand.Choice(draw, made)
		}
		totals[i] = rules.Compounded(drawn)
	}
	slices.SortStableFunc(totals, cmp.Compare)
	return []any{totals[draws*5/100], totals[draws*95/100-1]}
}

// correlation is that of two lists of results, from -1 to 1; nil for too few of them, or when one never moves.
func correlation(one, other []float64) *float64 {
	if len(one) < leastCorrelated {
		return nil
	}
	of, to := pynum.FMean(one), pynum.FMean(other)
	both, ones, others := 0.0, 0.0, 0.0
	for i := range one {
		a, b := one[i]-of, other[i]-to
		both, ones, others = both+float64(a*b), ones+float64(a*a), others+float64(b*b)
	}
	if ones == 0 || others == 0 {
		return nil
	}
	found := pynum.Round(both/math.Sqrt(ones*others), 2)
	return &found
}
