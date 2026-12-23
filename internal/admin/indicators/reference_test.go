package indicators

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func asText(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func TestALicenceIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Source  string          `json:"source"`
		Licence string          `json:"licence"`
		Owner   *string         `json:"owner"`
		Derived json.RawMessage `json:"derived"`
	}
	reference.Each(t, "licence", func(q question) error {
		licence, owner := LicenceOf(q.Source)
		got := asText([]any{licence, pyjson.OrNull(owner)})
		if want := asText([]any{q.Licence, pyjson.OrNull(q.Owner)}); got != want {
			return reference.Different("licence of "+q.Source, got, want)
		}
		want, err := pyjson.Unmarshal(q.Derived)
		if err != nil {
			t.Fatal(err)
		}
		var derived any
		if found := derivedFromHeader(q.Source); found != nil {
			derived = found
		}
		if got := asText(derived); got != asText(want) {
			return reference.Different("header of "+q.Source, got, asText(want))
		}
		return nil
	})
}

func TestWhichLicenceIsCheckedIsPythons(t *testing.T) {
	type question struct {
		Origin json.RawMessage `json:"origin"`
		Want   bool            `json:"want"`
	}
	reference.Each(t, "needs", func(q question) error {
		value, err := pyjson.Unmarshal(q.Origin)
		if err != nil {
			t.Fatal(err)
		}
		origin, _ := value.(*pyjson.Object)
		if _, needed := NeedsLicenceCheck(origin); needed != q.Want {
			return reference.Different(string(q.Origin), needed, q.Want)
		}
		return nil
	})
}

func TestAPictureIsKnownByItsFirstBytes(t *testing.T) {
	type question struct {
		Data string  `json:"data"`
		Want *string `json:"want"`
	}
	reference.Each(t, "image", func(q question) error {
		data, err := hex.DecodeString(q.Data)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if q.Want != nil {
			want = *q.Want
		}
		if got := ImageType(data); got != want {
			return reference.Different(q.Data, got, want)
		}
		return nil
	})
}
