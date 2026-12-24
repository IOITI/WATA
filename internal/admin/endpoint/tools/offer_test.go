package tools

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// The offer built in is the one the Python gives today: a description, a schema, an annotation changed there is read
// again here.
func TestTheOfferIsThePythons(t *testing.T) {
	type question struct {
		Offer string `json:"offer"`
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
			return reference.Different("the offer (make offer.json again)", "another", "today's")
		}
		return nil
	})
}
