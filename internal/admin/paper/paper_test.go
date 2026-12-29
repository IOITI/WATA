package paper_test

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests/runstest"
)

// The days on paper and their reports, evening after evening, as Python asked for them.
func TestEachDayIsTradedOnPaperAsPythonHasIt(t *testing.T) {
	runstest.Live(t, runstest.WorldOf(t), "stories")
}
