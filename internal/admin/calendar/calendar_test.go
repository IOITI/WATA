package calendar

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// rule gives the settings of a rule of a configuration, nil without it.
func rule(rules any, kind string) *pyjson.Object {
	for _, one := range rules.([]any) {
		if one := one.(*pyjson.Object); one.Get("rule_type") == kind {
			settings, _ := one.Get("rule_config").(*pyjson.Object)
			return settings
		}
	}
	return nil
}

func TestTheDaysWithoutEntries(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "blocked", func(c struct {
		Rules, Zone, Answer string
		Now                 reference.Float
	}) error {
		rules, err := pyjson.UnmarshalString(c.Rules)
		if err != nil {
			return err
		}
		zone, err := pytime.Zone(c.Zone)
		if err != nil {
			return err
		}
		python, err := pyjson.UnmarshalString(c.Answer)
		if err != nil {
			return err
		}
		settings := settingsOf(func(kind string) *pyjson.Object { return rule(rules, kind) }, zone)
		answer := Blocked(settings, pytime.FromTimestamp(float64(c.Now), time.UTC), func(string) any { return nil })
		// Python's holds some of the days alone, by their dates.
		kept := map[any]bool{}
		for _, day := range python.(*pyjson.Object).Get("days").([]any) {
			kept[day.(*pyjson.Object).Get("day")] = true
		}
		var days []*pyjson.Object
		for _, day := range answer.Get("days").([]*pyjson.Object) {
			if kept[day.Get("day")] {
				days = append(days, day)
			}
		}
		answer.Set("days", days)
		said := markettest.Said(string(pyjson.MustMarshal(answer, pyjson.Style{Unicode: true})))
		if said != c.Answer {
			i := 0
			for i < min(len(said), len(c.Answer)) && said[i] == c.Answer[i] {
				i++
			}
			from := max(0, i-90)
			return reference.Different(c.Rules, said[from:min(len(said), i+100)], c.Answer[from:min(len(c.Answer), i+100)])
		}
		return nil
	})
}
