package saxo

import (
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// Figure is a number Saxo may leave out.
type Figure struct {
	pynum.Number
	Known bool
}

// String is the number as Python writes it, and None for one that is not known.
func (f Figure) String() string {
	if !f.Known {
		return "None"
	}
	return f.Number.String()
}

func figure(value any) Figure {
	number, is := pyjson.Kept(value)
	return Figure{number, is}
}

// Instrument is what a position is in, nil for what Saxo does not say of it.
type Instrument struct {
	UIC                    *int // Saxo's number for it, with its AssetType
	AssetType              string
	Name, Symbol, Currency *string
}

func text(value any) string {
	text, _ := value.(string)
	return text
}

func given(value any) *string {
	if text, is := value.(string); is {
		return &text
	}
	return nil
}

// identifier is the id Saxo gives to an order or a position: a text, "" for none.
func identifier(value any) string {
	if !pyjson.Truthy(value) {
		return ""
	}
	return pytext.Str(value)
}

// part is an object under another, nil when it is not there.
func part(of *pyjson.Object, name string) *pyjson.Object {
	object, _ := of.Get(name).(*pyjson.Object)
	return object
}

// item is what an object holds under a name, which must be there.
func item(of any, name string) (any, error) {
	object, is := of.(*pyjson.Object)
	if !is {
		return nil, noParts(of)
	}
	if !object.Has(name) {
		return nil, &odd{"KeyError", pytext.Repr(name)}
	}
	return object.Get(name), nil
}

// object is an answer that is one object, nil when there is none.
func object(answered any) (*pyjson.Object, error) {
	object, is := answered.(*pyjson.Object)
	if !is && pyjson.Truthy(answered) {
		return nil, noObject(answered)
	}
	return object, nil
}

// rows are the objects under an answer's Data, none when it is empty or has no Data.
func rows(answer *pyjson.Object) ([]*pyjson.Object, error) {
	data := answer.Get("Data")
	if !pyjson.Truthy(data) {
		return nil, nil
	}
	switch data := data.(type) {
	case []any:
		rows := make([]*pyjson.Object, len(data))
		for i, one := range data {
			row, is := one.(*pyjson.Object)
			if !is {
				return nil, noObject(one)
			}
			rows[i] = row
		}
		return rows, nil
	case string, *pyjson.Object:
		return nil, noObject("") // Python goes through their letters, or their names
	}
	return nil, noList(data)
}
