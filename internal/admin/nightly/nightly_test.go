package nightly_test

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/backtests/runstest"
)

// The configurations made again each evening, as Python made them, then with the days on paper beside them:
// conformance/reference/console_evenings.py.
func TestAConfigurationIsMadeAgainAsPythonHasIt(t *testing.T) {
	of := runstest.WorldOf(t)
	for _, subject := range []string{
		"stories", // told on purpose
		"lives",   // made up as they go
	} {
		t.Run(subject, func(t *testing.T) { runstest.Live(t, of, subject) })
	}
}
