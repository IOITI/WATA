package paired

import (
	"cmp"
	"math/big"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
)

// Few days say little: from LeastDays a comparison says anything, and never more than ahead or behind with what it rests on.
const (
	LeastDays = 5
	draws     = 2000
)

// What a run did beside another on the days of both.
const (
	Ahead  = "ahead"
	Behind = "behind"
	Even   = "even"
	TooFew = "too_few"
)

// Days are two runs on the days they both tested.
type Days struct {
	Count                 int
	First, Last           string // "" without a day
	Better, Worse         int    // the days the one did better than the other, and worse
	One, Other            float64
	MeanDifference, SignP *float64
	Interval              []float64 // a 90 % interval of the mean difference, whole days drawn again; nil with too few
	Verdict               string
}

// Object is the comparison as it is answered, one and other being what the two are called.
func (d *Days) Object(one, other string) *pyjson.Object {
	var first, last, interval any
	if d.Count > 0 {
		first, last = d.First, d.Last
	}
	if d.Interval != nil {
		interval = []any{d.Interval[0], d.Interval[1]}
	}
	return pyjson.Obj("days", d.Count, "first", first, "last", last, "better_days", d.Better, "worse_days", d.Worse,
		one+"_percent", d.One, other+"_percent", d.Other,
		"mean_difference", pyjson.OrNull(d.MeanDifference), "interval", interval, "sign_p", pyjson.OrNull(d.SignP),
		"verdict", d.Verdict)
}

// SignTest is the two-sided probability of a split this uneven or more between wins and losses, each as likely; nil without one.
func SignTest(wins, losses int) *float64 {
	count := wins + losses
	if count == 0 {
		return nil
	}
	sum, choose := new(big.Int), new(big.Int)
	for k := range min(wins, losses) + 1 {
		sum.Add(sum, choose.Binomial(int64(count), int64(k)))
	}
	tail, _ := new(big.Rat).SetFrac(sum, new(big.Int).Lsh(big.NewInt(1), uint(count))).Float64()
	p := pynum.Round(min(1, 2*tail), 4)
	return &p
}

// dayResult is a day of a list of [day, result %, …]; ok false for a day without a result.
func dayResult(entry any) (day string, percent float64, ok bool) {
	row, _ := entry.([]any)
	if len(row) < 2 {
		return "", 0, false
	}
	percent, ok = pyjson.Real(row[1])
	return pytext.Str(row[0]), percent, ok
}

// Against sets a run's days beside another's, each a list of [day, result %, …]; seed is that of its draws.
func Against(days, others []any, seed int64) *Days {
	theirs := map[string]float64{}
	for _, entry := range others {
		if day, percent, ok := dayResult(entry); ok {
			theirs[day] = percent
		}
	}
	found := &Days{Verdict: TooFew}
	var one, other, differences []float64
	for _, entry := range days {
		day, percent, ok := dayResult(entry)
		beside, both := theirs[day]
		if !ok || !both {
			continue
		}
		if found.Count == 0 {
			found.First = day
		}
		found.Count, found.Last = found.Count+1, day
		one, other = append(one, percent), append(other, beside)
		difference := percent - beside
		differences = append(differences, difference)
		if difference > 0 {
			found.Better++
		} else if difference < 0 {
			found.Worse++
		}
	}
	found.One, found.Other = rules.Compounded(one), rules.Compounded(other)
	found.SignP = SignTest(found.Better, found.Worse)
	if len(differences) > 0 {
		found.MeanDifference = new(pynum.Round(pynum.FMean(differences), 3))
	}
	if found.Count < LeastDays {
		return found
	}
	draw := pyrand.New(seed)
	means := make([]float64, draws)
	drawn := make([]float64, len(differences))
	for i := range means {
		for k := range drawn {
			drawn[k] = pyrand.Choice(draw, differences)
		}
		means[i] = pynum.FMean(drawn)
	}
	slices.SortStableFunc(means, cmp.Compare)
	low, high := means[draws*5/100], means[draws*95/100-1]
	found.Interval = []float64{pynum.Round(low, 3), pynum.Round(high, 3)}
	switch {
	case low > 0:
		found.Verdict = Ahead
	case high < 0:
		found.Verdict = Behind
	default:
		found.Verdict = Even
	}
	return found
}
