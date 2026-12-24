package dayrisk_test

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/dayrisk"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// What each day of some trades risked, whole and held short, as Python says it: conformance/reference/day_risk.py.
func TestADayRisksWhatPythonSays(t *testing.T) {
	reference.Each(t, "days", func(c struct{ Trades, Settings, Whole, Short string }) error {
		read, err := pyjson.UnmarshalString(c.Trades)
		if err != nil {
			return err
		}
		var trades []*pyjson.Object
		for _, one := range read.([]any) {
			trades = append(trades, one.(*pyjson.Object))
		}
		given, err := pyjson.UnmarshalString(c.Settings)
		if err != nil {
			return err
		}
		settings, _ := given.(*pyjson.Object)
		whole, short := pyjson.Obj(), pyjson.Obj()
		for day, risk := range dayrisk.ByDay(trades, dayrisk.Cap(settings)) {
			whole.Set(day, risk.Object())
			short.Set(day, risk.Short())
		}
		for want, got := range map[string]*pyjson.Object{c.Whole: whole, c.Short: short} {
			if text := string(pyjson.MustMarshal(got, pyjson.Style{})); text != want {
				return reference.Different(c.Trades, text, want)
			}
		}
		return nil
	})
}
