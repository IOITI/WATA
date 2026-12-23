package trades

import (
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestAnExitIsGroupedAsPythonGroupsIt(t *testing.T) {
	type question struct {
		Reason *string `json:"reason"`
		Want   string  `json:"want"`
	}
	reference.Each(t, "exit_group", func(c question) error {
		reason := ""
		if c.Reason != nil {
			reason = *c.Reason
		}
		if got := ExitGroup(reason); got != c.Want {
			return reference.Different(reason, got, c.Want)
		}
		return nil
	})
}
