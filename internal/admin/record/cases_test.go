package record

import "testing"

// Five days the same as the champion's say even, neither ahead nor behind.
func TestAChallengerThatDidTheSameIsEven(t *testing.T) {
	var days []any
	for _, day := range []string{"2026-10-12", "2026-10-13", "2026-10-14", "2026-10-15", "2026-10-16"} {
		days = append(days, []any{day, 0.5})
	}
	if line := Against(days, days, 1); line.Verdict != Even || line.Days != 5 || line.SignP != nil {
		t.Error(line.Verdict, line.Days, line.SignP)
	}
}
