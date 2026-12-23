// Package requests reads a backtest's request as the research method handles it: how many configurations it tries, the
// request a finished run was asked with, what a run had for a setting or an input, and the values around it.
package requests

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Trials are the configurations a request tries: one, or each combination of its sweep.
func Trials(body *pyjson.Object) int {
	sweep, _ := body.Get("sweep").(*pyjson.Object)
	if !pyjson.Truthy(body.Get("sweep")) {
		return 1
	}
	count := 1
	for _, axis := range sweep.Objects("axes") {
		count *= len(axis.List("values"))
	}
	return count
}

func missing(object *pyjson.Object, keys ...string) error {
	for _, key := range keys {
		if !object.Has(key) {
			return fmt.Errorf("KeyError: %s", pytext.Repr(key))
		}
	}
	return nil
}

// Body is the request a finished run was asked with, as the Backtests form would ask it again.
func Body(run *pyjson.Object) (*pyjson.Object, error) {
	request := run.In("request")
	source := request.In("source")
	if err := missing(source, "kind"); err != nil {
		return nil, err
	}
	body := &pyjson.Object{}
	for _, key := range []string{"name", "tags", "from", "to", "indice"} {
		if request.Has(key) {
			body.Set(key, request.Get(key))
		}
	}
	changes := &pyjson.Object{}
	if given, is := request.Get("changes").(*pyjson.Object); is {
		changes = given.Clone()
	}
	body.Set("changes", changes)
	switch source.Get("kind") {
	case "pine":
		rule := source.In("rule")
		script := rule.In("script")
		if err := missing(script, "id", "version"); err != nil {
			return nil, err
		}
		made := pyjson.Obj("kind", "pine", "script", pyjson.Obj("id", script.Get("id"), "version", script.Get("version")))
		for _, key := range []string{"asset", "side", "bars", "inputs", "alerts", "alert_calls", "confidence_plot"} {
			if rule.Has(key) {
				made.Set(key, rule.Get(key))
			}
		}
		return body.Set("source", made), nil
	case "ta_signals":
		// The signals a rule raised, read again for the period: never a journal replay in their place.
		body.Set("source", pyjson.Obj("kind", "ta_signals", "rule", source.Get("rule")))
	default:
		body.Set("source", pyjson.Obj("kind", "journal"))
	}
	if err := missing(request, "chart"); err != nil {
		return nil, err
	}
	return body.Set("chart", request.Get("chart")), nil
}

// Value is what a run had for a setting or for an input of its script (in_N).
func Value(run *pyjson.Object, parameter string) (any, error) {
	if strings.HasPrefix(parameter, "in_") {
		for _, entry := range run.In("request").In("source").In("rule").Objects("inputs") {
			if entry.Get("id") == parameter {
				return entry.Get("value"), nil
			}
		}
		return nil, fmt.Errorf("%s is not an input the run gave its script: give its values", parameter)
	}
	settings := run.In("settings").In("settings")
	if !settings.Has(parameter) {
		return nil, fmt.Errorf("%s is not a setting of a backtest", parameter)
	}
	return settings.Get(parameter), nil
}

// Around says which neighbours of a value are asked: so many steps on each side (a tenth of the value by default, a whole
// step for a whole number), within the setting's limits.
type Around struct {
	Step, Least, Most any // numbers; nil for none
	Count             int
}

// Neighbours are a value and those around it.
func Neighbours(value any, around Around) ([]any, error) {
	given, numeric := pyjson.Number(value)
	if !numeric {
		return nil, fmt.Errorf("%s has no neighbours: give the values", pytext.ReprOf(value))
	}
	_, whole := pyjson.Whole(value)
	step, stepped := pyjson.Real(around.Step)
	if stepped {
		whole = whole && step == math.Trunc(step)
	} else if whole {
		step = max(1, float64(pynum.RoundInt(float64(math.Abs(given)*0.1))))
	} else {
		if step = float64(math.Abs(given) * 0.1); step == 0 {
			step = 0.1
		}
	}
	least, bounded := pyjson.Real(around.Least)
	most, capped := pyjson.Real(around.Most)
	var found []any
	var numbers []float64
	for k := -around.Count; k <= around.Count; k++ {
		candidate := given + float64(float64(k)*step)
		var made any
		if whole {
			candidate = float64(pynum.RoundInt(candidate))
			made = int64(candidate)
		} else {
			candidate = pynum.Round(candidate, 6)
			made = candidate
		}
		if bounded && candidate < least || capped && candidate > most || slices.Contains(numbers, candidate) {
			continue
		}
		found, numbers = append(found, made), append(numbers, candidate)
	}
	if len(found) < 2 {
		return nil, fmt.Errorf("The setting's limits leave no neighbour: give the values") //nolint:staticcheck // the sentence of the Python
	}
	return found, nil
}
