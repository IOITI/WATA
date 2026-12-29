// Package paired sets two runs of the same days beside one another. Two runs that do not buy at the same moments are paired
// by the direction and the time of what they bought.
package paired

import (
	"time"

	"github.com/IOITI/wata/internal/admin/compared"
)

// Entry is something a run bought.
type Entry struct {
	At        time.Time
	Direction string
}

// Pair is an entry of one run and the one of the other it stands for, by their places.
type Pair struct{ One, Other int }

// Entries pairs what two runs bought: the same direction, seconds apart at most, each once, the nearest first come. It gives
// the pairs, and the places of those that stand alone in each.
func Entries(one, other []Entry, seconds int) (pairs []Pair, alone, others []int) {
	for _, match := range compared.Pair(signals(one), signals(other), seconds) {
		switch {
		case match.Ours < 0:
			others = append(others, match.Theirs)
		case match.Theirs < 0:
			alone = append(alone, match.Ours)
		default:
			pairs = append(pairs, Pair{match.Ours, match.Theirs})
		}
	}
	return pairs, alone, others
}

func signals(entries []Entry) []compared.Signal {
	found := make([]compared.Signal, len(entries))
	for i, entry := range entries {
		found[i] = compared.Signal{At: entry.At, Action: entry.Direction}
	}
	return found
}
