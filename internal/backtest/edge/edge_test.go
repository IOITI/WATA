package edge

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/recorded/recordedtest"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pyrand"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheMovesAfterASignalArePythons(t *testing.T) {
	type question struct {
		Asset *recordedtest.Walk `json:"asset"`
		Asked []struct {
			At        reference.Float `json:"at"`
			Direction string          `json:"direction"`
			Want      *[]struct {
				Minutes int             `json:"minutes"`
				End     reference.Float `json:"end"`
				Best    reference.Float `json:"best"`
				Worst   reference.Float `json:"worst"`
			} `json:"want"`
		} `json:"asked"`
	}
	reference.Each(t, "moves", func(c question) error {
		asset := c.Asset.Asset()
		for _, asked := range c.Asked {
			said := fmt.Sprintf("%s at %v on %+v", asked.Direction, float64(asked.At), *c.Asset)
			moves, priced := After(asset, float64(asked.At), asked.Direction)
			if priced != (asked.Want != nil) {
				return reference.Different(said, priced, asked.Want != nil)
			}
			if !priced {
				continue
			}
			want := *asked.Want
			for i, minutes := range Horizons {
				moved := moves[i]
				if len(want) == 0 || want[0].Minutes != minutes {
					if moved != nil {
						return reference.Different(said, *moved, fmt.Sprintf("nothing after %d minutes", minutes))
					}
					continue
				}
				if moved == nil || !want[0].End.Is(moved.End) || !want[0].Best.Is(moved.Best) || !want[0].Worst.Is(moved.Worst) {
					return reference.Different(said, moved, want[0])
				}
				want = want[1:]
			}
		}
		return nil
	})
}

func TestWhatTheMovesSayIsPythons(t *testing.T) {
	type question struct {
		Zone string `json:"zone"`
		Days []struct {
			Day    string             `json:"day"`
			Asset  *recordedtest.Walk `json:"asset"`
			Events []struct {
				ID     int             `json:"id"`
				Action string          `json:"action"`
				At     reference.Float `json:"at"`
			} `json:"events"`
		} `json:"days"`
		Fates    map[string]string             `json:"fates"`
		Kinds    map[string]map[string]*string `json:"kinds"`
		Want     string                        `json:"want"`
		Headline string                        `json:"headline"`
	}
	reference.Each(t, "report", func(c question) error {
		meter := NewMeter(pytime.MustZone(c.Zone))
		for _, day := range c.Days {
			var events []simulated.Event
			for _, one := range day.Events {
				events = append(events, simulated.Event{ID: one.ID, Action: one.Action, ArrivedAt: float64(one.At)})
			}
			meter.Add(day.Day, day.Asset.Asset(), events)
		}
		fates, kinds := map[int]string{}, map[string]map[string]string{}
		for number, fate := range c.Fates {
			id, err := strconv.Atoi(number)
			if err != nil {
				return err
			}
			fates[id] = fate
		}
		for day, groups := range c.Kinds {
			kinds[day] = map[string]string{}
			for kind, group := range groups {
				if group != nil {
					kinds[day][kind] = *group
				}
			}
		}
		report := meter.Report(fates, kinds)
		if got := written(report.Object()); got != c.Want {
			return reference.Different(fmt.Sprintf("the report of %+v", c.Days), got, c.Want)
		}
		if got := written(report.Headline()); got != c.Headline {
			return reference.Different(fmt.Sprintf("the headline of %+v", c.Days), got, c.Headline)
		}
		return nil
	})
}

func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

// A day of sixteen hours, with as many signals as a busy script raises.
func BenchmarkADaysEdge(b *testing.B) {
	draw := pyrand.New(1)
	asset := &recorded.Asset{}
	const start = 1_760_428_800
	for i := range int64(5760) {
		asset.Add(start+i*recorded.Step, 25_000+draw.Uniform(-10, 10))
	}
	var events []simulated.Event
	for i := range 100 {
		events = append(events, simulated.Event{ID: i, Action: simulated.EnterLong, ArrivedAt: start + float64(i*500)})
	}
	zone := pytime.MustZone("Europe/Paris")
	b.ReportAllocs()
	for b.Loop() {
		meter := NewMeter(zone)
		meter.Add("2026-10-14", asset, events)
		meter.Report(nil, nil)
	}
}
