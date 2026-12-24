package toolbox

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheListIsThePythons(t *testing.T) {
	type question struct {
		JSON string `json:"json"`
	}
	reference.Each(t, "listed", func(c question) error {
		want, err := pyjson.UnmarshalString(c.JSON)
		if err != nil {
			return err
		}
		got, err := pyjson.Unmarshal(listed)
		if err != nil {
			return err
		}
		if string(pyjson.MustMarshal(got, pyjson.Style{})) != string(pyjson.MustMarshal(want, pyjson.Style{})) {
			return reference.Different("the tools (python -m conformance.reference build)", "others", "today's")
		}
		return nil
	})
}
