package tools

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// The offer built in is the one the Python gives today: a description, a schema, an annotation changed there is read
// again here.
func TestTheOfferIsThePythons(t *testing.T) {
	type question struct {
		Offer string `json:"offer"`
		Tools string `json:"tools"`
	}
	reference.Each(t, "offer", func(c question) error {
		want, err := pyjson.UnmarshalString(c.Offer)
		if err != nil {
			return err
		}
		got, err := pyjson.UnmarshalString(string(offerText))
		if err != nil {
			return err
		}
		written := func(v any) string { return string(pyjson.MustMarshal(v, pyjson.Style{Compact: true, Unicode: true})) }
		if written(got) != written(want) {
			return reference.Different("the offer (python -m conformance.reference build)", "another", "today's")
		}
		listed := written(Offer().List())
		if wanted, err := pyjson.UnmarshalString(c.Tools); err != nil {
			return err
		} else if listed != written(wanted) {
			return reference.Different("the tools as they are listed", "toolbox's, in the wire's order", "Python's")
		}
		return nil
	})
}

// Every tool listed has its function, and no function is of a tool that is not listed.
func TestEveryListedToolHasItsFunction(t *testing.T) {
	server := NewServer(&Research{}, &endpoint.Runner{})
	listed := map[string]bool{}
	for _, tool := range Offer().Tools {
		name := tool.Text("name")
		listed[name] = true
		if _, has := server.tools[name]; !has {
			t.Errorf("the tool %s has no function", name)
		}
	}
	for name := range server.tools {
		if !listed[name] {
			t.Errorf("the function %s is of no listed tool", name)
		}
	}
}
