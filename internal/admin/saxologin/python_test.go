package saxologin

import (
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestWhatIsTypedIsReadAsPythonReadsIt(t *testing.T) {
	reference.Each(t, "typed", func(c struct {
		Typed, Code string
		State       *string
	},
	) error {
		code, state := codeAndState(c.Typed)
		if code != c.Code || (state == nil) != (c.State == nil) || state != nil && *state != *c.State {
			return reference.Different(fmt.Sprintf("%q", c.Typed), []any{code, state}, []any{c.Code, c.State})
		}
		return nil
	})
}
