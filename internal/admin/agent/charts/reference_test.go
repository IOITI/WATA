package charts

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestAChartIsCheckedAsPythonChecksIt(t *testing.T) {
	type question struct{ Given, Want, Refused string }
	reference.Each(t, "checked", func(q question) error {
		given, err := pyjson.UnmarshalString(q.Given)
		if err != nil {
			t.Fatal(err)
		}
		chart, err := Checked(given.(*pyjson.Object))
		got, refused := "", ""
		if err != nil {
			refused = err.Error()
		} else {
			got = string(pyjson.MustMarshal(chart, pyjson.Style{Compact: true, Unicode: true}))
		}
		if got != q.Want || refused != q.Refused {
			return reference.Different(q.Given, got+refused, q.Want+q.Refused)
		}
		return nil
	})
}
