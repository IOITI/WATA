package dayview

// Cut is how much of the answer is left out to hold it to its size. A limit of -1 leaves all.
type Cut struct {
	Listed, Plots int // the alerts listed one by one, the plots tabulated
	Coarser       int // how many steps longer the rows are
	Swings        int
}

// Said says what was cut, null when nothing was.
func (c Cut) Said() any {
	var said []any
	for i, done := range []bool{c.Listed >= 0, c.Plots >= 0, c.Coarser > 0, c.Swings >= 0} {
		if done {
			said = append(said, fitting[i])
		}
	}
	if said == nil {
		return nil
	}
	return said
}

// What is cut first when the answer would be too long, in this order.
var fitting = []string{"the alerts listed one by one", "the plots in the table beyond the first two", "the rows (longer ones)",
	"the swings beyond eight"}

// Fit is the first answer built within limit characters: its alerts listed one by one cut to 20 then to none, its
// table's plots to two, its rows made longer a step at a time, its swings to eight; the last one when none fits.
func Fit[T any](build func(Cut) T, limit int, size func(T) int) T {
	all := Cut{Listed: -1, Plots: -1, Swings: -1}
	attempts := []Cut{all, {Listed: 20, Plots: -1, Swings: -1}, {Listed: 0, Plots: -1, Swings: -1}, {Listed: 0, Plots: 2, Swings: -1}}
	for coarser := 1; coarser <= len(Steps); coarser++ {
		attempts = append(attempts, Cut{Listed: 0, Plots: 2, Coarser: coarser, Swings: -1})
	}
	attempts = append(attempts, Cut{Listed: 0, Plots: 2, Coarser: len(Steps), Swings: 8})
	var answer T
	for _, cut := range attempts {
		answer = build(cut)
		if size(answer) <= limit {
			break
		}
	}
	return answer
}
