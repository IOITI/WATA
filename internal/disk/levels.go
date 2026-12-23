// Package disk is about the server's disk: how much each kind of file takes, where it goes, and when it is low.
package disk

import (
	"fmt"

	"github.com/IOITI/wata/internal/pyjson"
)

// thresholds are the alarm levels of the reporting section, with the least and the most of each.
var thresholds = []struct {
	key       string
	low, high int64
}{
	{"disk_warning_free_percent", 1, 50},
	{"disk_critical_free_percent", 1, 50},
	{"disk_warning_days_left", 0, 365},
}

// CheckThresholds says why the alarm levels of the reporting section are not valid; each one absent has its default.
func CheckThresholds(reporting *pyjson.Object) error {
	for _, level := range thresholds {
		value := reporting.Get(level.key)
		if value == nil {
			continue
		}
		if n, is := pyjson.Whole(value); !is || n < level.low || n > level.high {
			return fmt.Errorf("Config field 'reporting.%s' must be a whole number between %d and %d", level.key, level.low, level.high)
		}
	}
	return nil
}
