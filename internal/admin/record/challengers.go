// Package record says how the research's conclusions held on the days after them: each forward check's candidate
// against the live configuration on the same days (the challenger board), and the track record of each family of ideas
// and each maker.
package record

import (
	"cmp"
	"encoding/binary"
	"math/big"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rules"
)

// Few days say little: from leastDays a board says anything, and never more than ahead or behind with what it rests on.
const (
	leastDays = 5
	draws     = 2000
)

// The verdicts of a line of the board.
const (
	Ahead  = "ahead"
	Behind = "behind"
	Even   = "even"
	TooFew = "too_few"
)

// Line is one challenger against the champion on their common days.
type Line struct {
	Days                  int
	First, Last           string // "" without a day
	Better, Worse         int    // the days the challenger did better, and worse
	Challenger, Champion  float64
	MeanDifference, SignP *float64
	Interval              []float64 // a 90 % interval of the mean difference, the days drawn again; nil with too few
	Verdict               string
}

// Object is the line as it is answered.
func (l *Line) Object() *pyjson.Object {
	var first, last, interval any
	if l.Days > 0 {
		first, last = l.First, l.Last
	}
	if l.Interval != nil {
		interval = []any{l.Interval[0], l.Interval[1]}
	}
	return pyjson.Obj("days", l.Days, "first", first, "last", last, "better_days", l.Better, "worse_days", l.Worse,
		"challenger_percent", l.Challenger, "champion_percent", l.Champion,
		"mean_difference", pyjson.OrNull(l.MeanDifference), "interval", interval, "sign_p", pyjson.OrNull(l.SignP),
		"verdict", l.Verdict)
}

// signTest is the two-sided probability of a split this uneven or more between wins and losses, each as likely.
func signTest(wins, losses int) *float64 {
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

// Against sets a challenger's days beside the champion's, each a list of [day, result %, …]; seed is that of its draws.
func Against(challengerDays, championDays []any, seed int64) *Line {
	champion := map[string]float64{}
	for _, entry := range championDays {
		if day, percent, ok := dayResult(entry); ok {
			champion[day] = percent
		}
	}
	line := &Line{Verdict: TooFew}
	var mine, theirs, differences []float64
	for _, entry := range challengerDays {
		day, percent, ok := dayResult(entry)
		other, both := champion[day]
		if !ok || !both {
			continue
		}
		if line.Days == 0 {
			line.First = day
		}
		line.Days, line.Last = line.Days+1, day
		mine, theirs = append(mine, percent), append(theirs, other)
		difference := percent - other
		differences = append(differences, difference)
		if difference > 0 {
			line.Better++
		} else if difference < 0 {
			line.Worse++
		}
	}
	line.Challenger, line.Champion = rules.Compounded(mine), rules.Compounded(theirs)
	line.SignP = signTest(line.Better, line.Worse)
	if len(differences) > 0 {
		mean := pynum.Round(pynum.FMean(differences), 3)
		line.MeanDifference = &mean
	}
	if line.Days < leastDays {
		return line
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
	line.Interval = []float64{pynum.Round(low, 3), pynum.Round(high, 3)}
	switch {
	case low > 0:
		line.Verdict = Ahead
	case high < 0:
		line.Verdict = Behind
	default:
		line.Verdict = Even
	}
	return line
}

// Seed is the seed of a check's draws, the same each time it is read: the first eight bytes of its id (ASCII, as they
// are made).
func Seed(checkID any) int64 {
	word := []byte("00000000")
	copy(word, pytext.Str(checkID))
	return int64(binary.BigEndian.Uint64(word))
}

// Board is every forward check with days judged, against the champion, in the order given. Each check has its id,
// title, family, state, days ([day, result %, trades]) and champion (the live paper days kept when it was settled);
// championDays are the live paper days for a check that kept none.
func Board(checks []*pyjson.Object, championDays []any) []any {
	found := []any{}
	for _, check := range checks {
		days, _ := check.Get("days").([]any)
		if len(days) == 0 {
			continue
		}
		champion, _ := check.Get("champion").([]any)
		if len(champion) == 0 {
			champion = championDays
		}
		line := pyjson.Obj("check", check.Get("id"), "experiment", check.Get("experiment"), "title", check.Get("title"),
			"family", check.Get("family"), "state", check.Get("state"))
		for key, value := range Against(days, champion, Seed(check.Get("id"))).Object().All() {
			line.Set(key, value)
		}
		found = append(found, line)
	}
	return found
}
