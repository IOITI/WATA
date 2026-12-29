package paired

import (
	"fmt"
	"testing"
)

func days(percents ...float64) []any {
	found := make([]any, len(percents))
	for i, percent := range percents {
		found[i] = []any{fmt.Sprintf("2026-10-%02d", 12+i), percent}
	}
	return found
}

func TestARunThatDidTheSameIsEven(t *testing.T) {
	same := days(0.5, 0.5, 0.5, 0.5, 0.5)
	if found := Against(same, same, 1); found.Verdict != Even || found.Count != 5 || found.SignP != nil {
		t.Error(found.Verdict, found.Count, found.SignP)
	}
}

func TestFourDaysSayNothingOfWhichIsBetter(t *testing.T) {
	found := Against(days(3, 3, 3, 3), days(1, 1, 1, 1), 1)
	if found.Verdict != TooFew || found.Interval != nil || found.Better != 4 {
		t.Errorf("%+v", found)
	}
	if found := Against(days(3, 3, 3, 3, 3), days(1, 1, 1, 1, 1), 1); found.Verdict != Ahead || *found.MeanDifference != 2 {
		t.Errorf("five days at two points more: %+v", found)
	}
}

func TestOnlyTheDaysOfBothAreCompared(t *testing.T) {
	found := Against(days(1, 1, 1), days(0, 0, 0)[1:], 1)
	if found.Count != 2 || found.First != "2026-10-13" || found.Last != "2026-10-14" {
		t.Errorf("%+v", found)
	}
}
