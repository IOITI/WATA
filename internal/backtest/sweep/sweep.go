// Package sweep makes a run again for every combination of the values of one or two of its settings, or of its script's
// inputs, in one pass over the recorded days.
//
// The signals are computed once for each set of the script's inputs; the settings change only how they are traded. Each
// combination is an account of its own. Its figures are given for the days a value is chosen on, for the last days, held
// out of that choice, and for all of them: a value that only shines on the days it was chosen on was chosen for them.
package sweep

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// How much one sweep may try.
const (
	MaxAxes      = 2
	MaxCells     = 64
	MaxValues    = 12
	MaxInputSets = 12 // each a replay of the script
)

// The share of the days held out of the choice of a value.
const (
	HeldOut      = 0.3
	LeastHeldOut = 0.1
	MostHeldOut  = 0.5
)

// Kind is what an axis varies.
type Kind string

const (
	Setting Kind = "setting"
	Input   Kind = "input"
)

// Axis is a setting, or an input of the script, and the values tried of it, as JSON gives them.
type Axis struct {
	Kind   Kind
	Name   string
	Values []any
}

// Object is the axis as a request and sweep.json have it.
func (a Axis) Object() *pyjson.Object {
	return pyjson.Obj("kind", string(a.Kind), "name", a.Name, "values", a.Values)
}

// Check reads the axes asked for: each of a setting a run may change or of an input the script has, known saying which
// those are (nil for none).
func Check(asked any, known func(input string) bool) ([]Axis, error) {
	given, is := asked.([]any)
	if !is || len(given) < 1 || len(given) > MaxAxes {
		return nil, fmt.Errorf("A sweep tries one or two settings (%d at most)", MaxAxes)
	}
	var axes []Axis
	cells, inputSets := 1, 1
	for _, one := range given {
		object, _ := one.(*pyjson.Object)
		axis, err := next(axes, object, known)
		if err != nil {
			return nil, err
		}
		axes = append(axes, axis)
		cells *= len(axis.Values)
		if axis.Kind == Input {
			inputSets *= len(axis.Values)
		}
	}
	if cells > MaxCells {
		return nil, fmt.Errorf("%d combinations: %d at most", cells, MaxCells)
	}
	if inputSets > MaxInputSets {
		return nil, fmt.Errorf("%d sets of the script's inputs: %d at most, each a replay of the script", inputSets, MaxInputSets)
	}
	return axes, nil
}

// next is one more axis beside those read.
func next(axes []Axis, asked *pyjson.Object, known func(string) bool) (Axis, error) {
	kind, _ := asked.Get("kind").(string)
	axis := Axis{Kind: Kind(kind)}
	if axis.Kind != Setting && axis.Kind != Input {
		return Axis{}, errors.New("An axis is a setting or an input of the script")
	}
	name, named := asked.Get("name").(string)
	if !named || slices.ContainsFunc(axes, func(before Axis) bool { return before.Name == name }) {
		return Axis{}, errors.New("Each axis names a different setting")
	}
	axis.Name = name
	if _, is := settings.FieldOf(name); axis.Kind == Setting && !is {
		return Axis{}, fmt.Errorf("'%s' is not a setting a backtest can change", name)
	}
	if axis.Kind == Input && (known == nil || !known(name)) {
		return Axis{}, fmt.Errorf("'%s' is not an input of the script", name)
	}
	axis.Values, _ = asked.Get("values").([]any)
	different := make(map[string]bool, len(axis.Values))
	for _, value := range axis.Values {
		different[pytext.ReprOf(value)] = true
	}
	if len(axis.Values) < 2 || len(axis.Values) > MaxValues || len(different) != len(axis.Values) {
		return Axis{}, fmt.Errorf("An axis tries 2 to %d different values", MaxValues)
	}
	return axis, nil
}

// Read is the axes of a request that was checked when it was asked.
func Read(axes []any) []Axis {
	read := make([]Axis, len(axes))
	for i, one := range axes {
		axis, _ := one.(*pyjson.Object)
		kind, _ := axis.Get("kind").(string)
		name, _ := axis.Get("name").(string)
		values, _ := axis.Get("values").([]any)
		read[i] = Axis{Kind(kind), name, values}
	}
	return read
}

// Cells are all the combinations of the axes' values, the first axis's changing last.
func Cells(axes []Axis) [][]any {
	cells := [][]any{{}}
	for _, axis := range axes {
		longer := make([][]any, 0, len(cells)*len(axis.Values))
		for _, cell := range cells {
			for _, value := range axis.Values {
				longer = append(longer, append(slices.Clip(cell), value))
			}
		}
		cells = longer
	}
	return cells
}

// SettingsOf are the settings of a run as a combination changes them.
func SettingsOf(run settings.Settings, axes []Axis, cell []any) (settings.Settings, error) {
	changes := &pyjson.Object{}
	for i, axis := range axes {
		if axis.Kind == Setting {
			changes.Set(axis.Name, cell[i])
		}
	}
	changed, _, err := run.With(changes)
	return changed, err
}

// Set is an input of the script, and the value a combination gives it.
type Set struct {
	Name  string
	Value any
}

// Inputs are those a combination gives. Combinations with the same ones share a replay of the script.
type Inputs []Set

// InputsOf are the inputs a combination gives its script.
func InputsOf(axes []Axis, cell []any) Inputs {
	var inputs Inputs
	for i, axis := range axes {
		if axis.Kind == Input {
			inputs = append(inputs, Set{axis.Name, cell[i]})
		}
	}
	return inputs
}

// Equal says whether two combinations give the script the same inputs: 1 is the same as 1.0, as Python has it.
func (i Inputs) Equal(other Inputs) bool {
	return slices.EqualFunc(i, other, func(a, b Set) bool { return a.Name == b.Name && same(a.Value, b.Value) })
}

func same(a, b any) bool {
	if x, is := pyjson.Real(a); is {
		y, is := pyjson.Real(b)
		return is && x == y
	}
	return a == b
}

// InputSets are the different inputs the combinations give, in the order the script is run with them.
func InputSets(axes []Axis) []Inputs {
	var sets []Inputs
	for _, cell := range Cells(axes) {
		inputs := InputsOf(axes, cell)
		if !slices.ContainsFunc(sets, inputs.Equal) {
			sets = append(sets, inputs)
		}
	}
	slices.SortStableFunc(sets, func(a, b Inputs) int { return cmp.Compare(a.text(), b.text()) })
	return sets
}

// text is how Python writes them, which their order goes by.
func (i Inputs) text() string {
	if len(i) == 0 {
		return "()"
	}
	pairs := make([]string, len(i))
	for n, one := range i {
		pairs[n] = "(" + pytext.Repr(one.Name) + ", " + pytext.ReprOf(one.Value) + ")"
	}
	if len(pairs) == 1 {
		return "(" + pairs[0] + ",)"
	}
	return "(" + strings.Join(pairs, ", ") + ")"
}

// HeldOutFrom is the first day held out: the last share of the days tested, one at least and never all of them. There is
// none with fewer than two days.
func HeldOutFrom(days []string, share float64) (day string, held bool) {
	if len(days) < 2 {
		return "", false
	}
	out := max(1, min(len(days)-1, int(pynum.Round(float64(len(days))*share, 0))))
	return days[len(days)-out], true
}
