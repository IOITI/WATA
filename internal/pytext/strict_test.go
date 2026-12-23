package pytext

import (
	"encoding/hex"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestBytesThatAreNoUTF8AreRefusedInPythonsWords(t *testing.T) {
	type question struct {
		Hex   string `json:"hex"`
		Want  string `json:"want"`
		Error string `json:"error"`
	}
	reference.Each(t, "strict", func(c question) error {
		data, err := hex.DecodeString(c.Hex)
		if err != nil {
			return err
		}
		got, err := DecodeStrict(data)
		said := ""
		if err != nil {
			said = "UnicodeDecodeError: " + err.Error()
		}
		if got != c.Want || said != c.Error {
			return reference.Different("the bytes "+c.Hex, strconv.QuoteToASCII(got)+" "+said, strconv.QuoteToASCII(c.Want)+" "+c.Error)
		}
		return nil
	})
}
