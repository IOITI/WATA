package schema

import (
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

type split2 = [2]string

func TestAnAddressIsReadAsByPython(t *testing.T) {
	type said[T any] struct {
		Is   T      `json:"is"`
		Kind string `json:"kind"`
	}
	type question struct {
		Base   string       `json:"base"`
		Ref    string       `json:"ref"`
		Joined said[string] `json:"joined"`
		Whole  said[split2] `json:"whole"`
		Again  said[split2] `json:"again"`
	}
	for _, name := range []string{"addresses", "newer_addresses"} {
		reference.Each(t, name, func(c question) error {
			whole, err := joined(c.Base, c.Ref)
			if whole != c.Joined.Is || kindOf(err) != c.Joined.Kind {
				return reference.Different(c.Ref+" from "+c.Base, whole+kindOf(err), c.Joined.Is+c.Joined.Kind)
			}
			address, fragment, err := withoutFragment(c.Ref)
			if (split2{address, fragment}) != c.Whole.Is || kindOf(err) != c.Whole.Kind {
				return reference.Different(c.Ref+" without its fragment", split2{address, fragment}, c.Whole)
			}
			a, err := split(c.Ref)
			if again := a.String(); err == nil && again != c.Again.Is[0] || kindOf(err) != c.Again.Kind {
				return reference.Different(c.Ref+" written again", again+kindOf(err), c.Again)
			}
			return nil
		})
	}
}
