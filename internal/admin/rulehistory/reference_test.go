package rulehistory

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func read(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return floats(t, value)
}

// floats reads the floats of a question, written as Python's float.hex().
func floats(t *testing.T, value any) any {
	switch value := value.(type) {
	case string:
		if strings.HasPrefix(strings.TrimPrefix(value, "-"), "0x") {
			x, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
	case *pyjson.Object:
		made := &pyjson.Object{}
		for key, one := range value.All() {
			made.Set(key, floats(t, one))
		}
		return made
	case []any:
		made := make([]any, len(value))
		for i, one := range value {
			made[i] = floats(t, one)
		}
		return made
	}
	return value
}

func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	found, _ := read(t, raw).(*pyjson.Object)
	return found
}

func objects(t *testing.T, raw json.RawMessage) []*pyjson.Object {
	list, _ := read(t, raw).([]any)
	found := []*pyjson.Object{}
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestATimelineIsPythons(t *testing.T) {
	type question struct {
		Lines json.RawMessage `json:"lines"`
		Audit json.RawMessage `json:"audit"`
		Rule  json.RawMessage `json:"rule"`
		Names json.RawMessage `json:"names"`
		Want  json.RawMessage `json:"want"`
		Error string          `json:"error"`
	}
	reference.Each(t, "timeline", func(q question) error {
		names := map[string]string{}
		for id, name := range object(t, q.Names).All() {
			names[id] = name.(string)
		}
		// What Python cannot say (an entry without its moment among others) is not Go's to match.
		if q.Error != "" {
			return nil
		}
		got := written(Timeline(objects(t, q.Lines), objects(t, q.Audit), object(t, q.Rule), names))
		if want := written(read(t, q.Want)); got != want {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			return reference.Different("timeline", got[max(0, i-200):min(len(got), i+200)], want[max(0, i-200):min(len(want), i+200)])
		}
		return nil
	})
}

func TestWhatARuleRanThenIsPythons(t *testing.T) {
	type question struct {
		Lines json.RawMessage `json:"lines"`
		Rule  json.RawMessage `json:"rule"`
		At    float64         `json:"at"`
		Want  json.RawMessage `json:"want"`
	}
	reference.Each(t, "definition", func(q question) error {
		definition, known := DefinitionAt(objects(t, q.Lines), object(t, q.Rule), "abcdef012345", q.At)
		var given any
		if definition != nil {
			given = definition
		}
		got := written([]any{given, known})
		if want := written(read(t, q.Want)); got != want {
			return reference.Different("definition of "+string(q.Lines)+" "+string(q.Rule), got, want)
		}
		return nil
	})
}
