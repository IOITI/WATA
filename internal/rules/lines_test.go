package rules

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestAServiceSaysItsRulesAsPythonsDoesAndStartsWhenItDoes(t *testing.T) {
	reference.Each(t, "lines", func(q struct {
		Zone    string
		Limits  *string // JSON; nil without the rule
		Lines   []string
		Refused *string
	}) error {
		limits, refused := "null", "<nil>"
		if q.Limits != nil {
			limits = *q.Limits
		}
		if q.Refused != nil {
			refused = *q.Refused
		}
		value, err := pyjson.UnmarshalString(limits)
		if err != nil {
			return err
		}
		settings, _ := value.(*pyjson.Object)
		lines, err := Lines(q.Zone, settings)
		if got, want := fmt.Sprintf("%q, %v", lines, err), fmt.Sprintf("%q, %s", q.Lines, refused); got != want {
			return reference.Different(q.Zone+" "+limits, got, want)
		}
		return nil
	})
}
