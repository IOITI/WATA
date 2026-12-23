package requests

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func read(text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err)
	}
	return value
}

func object(text string) *pyjson.Object {
	found, _ := read(text).(*pyjson.Object)
	return found
}

// written is a value as Python's json.dumps(..., ensure_ascii=False) writes it.
func written(t *testing.T, value any) string {
	t.Helper()
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTrials(t *testing.T) {
	reference.Each(t, "trials", func(c struct {
		Body string
		Want int
	}) error {
		if got := Trials(object(c.Body)); got != c.Want {
			return reference.Different(c.Body, got, c.Want)
		}
		return nil
	})
}

func TestBody(t *testing.T) {
	reference.Each(t, "body", func(c struct{ Run, Parameter, Want, Value, Refused string }) error {
		body, err := Body(object(c.Run))
		if err != nil {
			return err
		}
		if got := written(t, body); got != c.Want {
			return reference.Different(c.Run, got, c.Want)
		}
		value, err := Value(object(c.Run), c.Parameter)
		got, refused := "", ""
		if err != nil {
			refused = err.Error()
		} else {
			got = written(t, value)
		}
		if got != c.Value || refused != c.Refused {
			return reference.Different(c.Run+" "+c.Parameter, got+refused, c.Value+c.Refused)
		}
		return nil
	})
}

func TestNeighbours(t *testing.T) {
	reference.Each(t, "neighbours", func(c struct{ Value, Given, Want, Refused string }) error {
		given := object(c.Given)
		count, _ := pyjson.Whole(given.Get("count"))
		found, err := Neighbours(read(c.Value), Around{
			Step: given.Get("step"), Least: given.Get("least"), Most: given.Get("most"), Count: int(count),
		})
		got, refused := "", ""
		if err != nil {
			refused = err.Error()
		} else {
			got = written(t, found)
		}
		if got != c.Want || refused != c.Refused {
			return reference.Different(fmt.Sprint(c.Value, c.Given), got+refused, c.Want+c.Refused)
		}
		return nil
	})
}
