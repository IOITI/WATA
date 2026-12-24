package sweep

import (
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func read(text string) (any, error) { return pyjson.UnmarshalString(text) }

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestTheAxesOfASweepAreReadAsPythonReadsThem(t *testing.T) {
	type question struct {
		Asked     string   `json:"asked"`
		Known     []string `json:"known"`
		Refused   *string  `json:"refused"`
		Cells     *string  `json:"cells"`
		InputSets *string  `json:"input_sets"`
	}
	reference.Each(t, "axes", func(c question) error {
		asked, err := read(c.Asked)
		if err != nil {
			return err
		}
		var known func(string) bool
		if c.Known != nil {
			known = func(name string) bool { return slices.Contains(c.Known, name) }
		}
		axes, err := Check(asked, known)
		if c.Refused != nil || err != nil {
			if c.Refused == nil || err == nil || err.Error() != *c.Refused {
				return reference.Different(c.Asked, err, c.Refused)
			}
			return nil
		}
		cells := []any{}
		for _, cell := range Cells(axes) {
			cells = append(cells, cell)
		}
		if got := said(cells); got != *c.Cells {
			return reference.Different("cells of "+c.Asked, got, *c.Cells)
		}
		sets := []any{}
		for _, inputs := range InputSets(axes) {
			pairs := []any{}
			for _, one := range inputs {
				pairs = append(pairs, []any{one.Name, one.Value})
			}
			sets = append(sets, pairs)
		}
		if got := said(sets); got != *c.InputSets {
			return reference.Different("inputs of "+c.Asked, got, *c.InputSets)
		}
		// What was checked is written in the request, and read back from it.
		written := []any{}
		for _, axis := range axes {
			written = append(written, axis.Object())
		}
		if again := Read(written); said(again[0].Object()) != said(axes[0].Object()) || len(again) != len(axes) {
			return reference.Different(c.Asked, again, axes)
		}
		return nil
	})
}

func TestACombinationChangesTheSettingsAsPythonDoes(t *testing.T) {
	type question struct {
		Settings string      `json:"settings"`
		Axes     [][2]string `json:"axes"`
		Values   string      `json:"values"`
		Changed  *string     `json:"changed"`
		Refused  *string     `json:"refused"`
	}
	kept := func(text string) (settings.Settings, error) {
		file, err := read(text)
		if err != nil {
			return settings.Settings{}, err
		}
		return settings.Read(file.(*pyjson.Object))
	}
	reference.Each(t, "cells", func(c question) error {
		run, err := kept(c.Settings)
		if err != nil {
			return err
		}
		var axes []Axis
		for _, axis := range c.Axes {
			axes = append(axes, Axis{Kind: Kind(axis[0]), Name: axis[1]})
		}
		values, err := read(c.Values)
		if err != nil {
			return err
		}
		changed, err := SettingsOf(run, axes, values.([]any))
		if c.Refused != nil || err != nil {
			if c.Refused == nil || err == nil || err.Error() != *c.Refused {
				return reference.Different(c.Values, err, c.Refused)
			}
			return nil
		}
		want, err := kept(*c.Changed)
		if err != nil {
			return err
		}
		if got, want := said(changed.Object()), said(want.Object()); got != want {
			return reference.Different(c.Values, got, want)
		}
		return nil
	})
}

func TestTheDaysHeldOutArePythons(t *testing.T) {
	type question struct {
		Days  []string        `json:"days"`
		Share reference.Float `json:"share"`
		From  *string         `json:"from"`
	}
	reference.Each(t, "held_out", func(c question) error {
		day, held := HeldOutFrom(c.Days, float64(c.Share))
		if held != (c.From != nil) || held && day != *c.From {
			return reference.Different(said(c.Days), day, c.From)
		}
		return nil
	})
}
