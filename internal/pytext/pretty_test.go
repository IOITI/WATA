package pytext

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestAValueIsLaidOutAsPprintDoes(t *testing.T) {
	type question struct {
		Text   string `json:"text"`
		Width  int    `json:"width"`
		Pretty string `json:"pretty"`
	}
	reference.Each(t, "pretty", func(c question) error {
		value, err := pyjson.UnmarshalString(c.Text)
		if err != nil {
			return err
		}
		if got := Pretty(value, c.Width); got != c.Pretty {
			return reference.Different(c.Text+" in lines of "+ReprOf(c.Width), "\n"+got, "\n"+c.Pretty)
		}
		return nil
	})
}
