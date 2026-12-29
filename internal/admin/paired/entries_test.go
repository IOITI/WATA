package paired

import (
	"slices"
	"testing"
	"time"
)

func at(minute int, direction string) Entry {
	return Entry{time.Date(2026, 11, 2, 9, minute, 0, 0, time.UTC), direction}
}

func TestTheEntriesOfTwoRunsArePairedByDirectionAndTime(t *testing.T) {
	one := []Entry{at(0, "long"), at(20, "short"), at(40, "long")}
	other := []Entry{at(4, "long"), at(21, "long"), at(46, "long")}
	pairs, alone, others := Entries(one, other, 300)
	if !slices.Equal(pairs, []Pair{{0, 0}}) {
		t.Errorf("paired %v: four minutes apart the same way, and nothing else", pairs)
	}
	if !slices.Equal(alone, []int{1, 2}) || !slices.Equal(others, []int{1, 2}) {
		t.Errorf("alone %v and %v: another direction, and six minutes apart", alone, others)
	}
}

func TestAnEntryIsPairedOnce(t *testing.T) {
	pairs, alone, others := Entries([]Entry{at(0, "long"), at(1, "long")}, []Entry{at(1, "long")}, 300)
	if len(pairs) != 1 || len(alone) != 1 || len(others) != 0 {
		t.Errorf("%v, alone %v, others %v", pairs, alone, others)
	}
}
