package pydantic_test

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/endpoint/pydantic"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestArgumentsAreReadAndRefusedAsTheServerDoes(t *testing.T) {
	type question struct {
		Tool  string  `json:"tool"`
		Given string  `json:"given"`
		Want  *string `json:"want"`
		Error *string `json:"error"`
	}
	reference.Each(t, "arguments", func(c question) error {
		given, err := pyjson.UnmarshalString(c.Given)
		if err != nil {
			return err
		}
		schema := tools.Offer().Tool(c.Tool).In("inputSchema")
		taken, wrong := pydantic.Arguments(schema, given.(*pyjson.Object))
		var got, want string
		if wrong != nil {
			got = "refused: " + pydantic.Text(c.Tool+"Arguments", wrong)
		} else {
			got = string(pyjson.MustMarshal(taken, pyjson.Style{Unicode: true}))
		}
		if c.Error != nil {
			want = "refused: " + *c.Error
		} else {
			read, err := pyjson.UnmarshalString(*c.Want)
			if err != nil {
				return err
			}
			want = string(pyjson.MustMarshal(read, pyjson.Style{Unicode: true}))
		}
		if got != want {
			return reference.Different(c.Tool+" "+c.Given, got, want)
		}
		return nil
	})
}
