package regimes

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/backtest/recorded/recordedtest"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func written(answer any) string {
	return string(pyjson.MustMarshal(answer, pyjson.Style{Compact: true}))
}

func dayOf(t *testing.T, text string) pytime.Date {
	t.Helper()
	day, err := pytime.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func TestWhatADayWasLikeIsPythons(t *testing.T) {
	type question struct {
		Day      string             `json:"day"`
		Zone     string             `json:"zone"`
		Hours    [2]int             `json:"hours"`
		Asset    *recordedtest.Walk `json:"asset"`
		Previous *reference.Float   `json:"previous"`
		Start    int64              `json:"start"`
		End      int64              `json:"end"`
		Close    *reference.Float   `json:"close"`
		Want     string             `json:"want"`
	}
	reference.Each(t, "day", func(c question) error {
		day, asset := dayOf(t, c.Day), c.Asset.Asset()
		hours := HoursOf(day, pytime.MustZone(c.Zone), c.Hours[0], c.Hours[1])
		if want := (Hours{c.Start, c.End}); hours != want {
			return reference.Different(fmt.Sprintf("the hours %v of %s in %s", c.Hours, c.Day, c.Zone), hours, want)
		}
		if closed, had := hours.Close(asset); had != (c.Close != nil) || had && !c.Close.Is(closed) {
			return reference.Different(fmt.Sprintf("the last price of %s in %v of %+v", c.Day, hours, c.Asset), closed, c.Close)
		}
		before := 0.0
		if c.Previous != nil {
			before = float64(*c.Previous)
		}
		if got := written(Of(asset, before, day, hours, market.News().On(day)).Figures()); got != c.Want {
			return reference.Different(fmt.Sprintf("%s in %v, after %v, of %+v", c.Day, hours, before, c.Asset), got, c.Want)
		}
		return nil
	})
}

func TestTheGroupsOfADayArePythons(t *testing.T) {
	type question struct {
		Days []struct {
			Move   *reference.Float `json:"move"`
			News   []string         `json:"news"`
			Handed string           `json:"handed"`
			Kind   string           `json:"kind"`
			Labels string           `json:"labels"`
		} `json:"days"`
	}
	reference.Each(t, "labels", func(c question) error {
		for _, asked := range c.Days {
			handed, err := pyjson.UnmarshalString(asked.Handed)
			if err != nil {
				return err
			}
			day := &Day{News: asked.News}
			day.Kind, _ = handed.(*pyjson.Object)
			if asked.Move != nil {
				day.OpenMove = new(float64(*asked.Move))
			}
			said := day.Object()
			if kind, labels := written(said.Get("kind")), written(said.Get("labels")); kind != asked.Kind || labels != asked.Labels {
				return reference.Different(fmt.Sprintf("%+v", asked), kind+" "+labels, asked.Kind+" "+asked.Labels)
			}
			groups := day.Labels()
			for name, label := range said.Get("labels").(*pyjson.Object).All() {
				group, there := groups[name]
				if there != (label != nil) || there && group != label {
					return reference.Different(name+" of "+asked.Labels, group, label)
				}
			}
		}
		return nil
	})
}

func TestWhereAMomentStandsAgainstTheUSOpenIsPythons(t *testing.T) {
	type question struct {
		Day   string          `json:"day"`
		Open  reference.Float `json:"open"`
		Asked []struct {
			At    reference.Float `json:"at"`
			After int             `json:"after"`
			Part  string          `json:"part"`
		} `json:"asked"`
	}
	reference.Each(t, "session", func(c question) error {
		day := dayOf(t, c.Day)
		if got := USOpen(day); float64(got) != float64(c.Open) {
			return reference.Different("the US open of "+c.Day, got, c.Open)
		}
		for _, asked := range c.Asked {
			after := MinutesAfterOpen(float64(asked.At), day)
			if part := SessionPart(after); after != asked.After || part != asked.Part {
				return reference.Different(fmt.Sprintf("%v on %s", float64(asked.At), c.Day), fmt.Sprint(after, part), fmt.Sprint(asked.After, asked.Part))
			}
		}
		return nil
	})
}
