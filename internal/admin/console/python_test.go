package console

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestTheLineIsReadAsPythonReadIt(t *testing.T) {
	reference.Each(t, "line", func(c struct {
		Line   []string
		Code   int
		Said   string
		Values *struct {
			SetPassword bool     `json:"set_password"`
			EnableTOTP  bool     `json:"enable_totp"`
			DisableTOTP bool     `json:"disable_totp"`
			MCPToken    []string `json:"mcp_token"`
			Days        int      `json:"days"`
		}
	},
	) error {
		var want asked
		line := parser
		line.Options = options(&want)
		var out, wrong bytes.Buffer
		code, ends := line.Parse(c.Line, &out, &wrong)
		if !ends {
			code = -1
		}
		_, said, _ := strings.Cut(wrong.String(), ": error: ")
		if code != c.Code || strings.TrimSuffix(said, "\n") != c.Said {
			return reference.Different(fmt.Sprintf("%q", c.Line), []any{code, said}, []any{c.Code, c.Said})
		}
		if v := c.Values; v != nil && (v.SetPassword != want.setPassword || v.EnableTOTP != want.enableTOTP ||
			v.DisableTOTP != want.disableTOTP || v.Days != want.days || !slices.Equal(v.MCPToken, want.mcpToken)) {
			return reference.Different(fmt.Sprintf("%q", c.Line), want, *v)
		}
		return nil
	})
}

func TestAWholeNumberIsReadAsPythonReadsIt(t *testing.T) {
	reference.Each(t, "int", func(c struct {
		Text  string
		Value *int
	},
	) error {
		n, err := whole(c.Text)
		if (err == nil) != (c.Value != nil) || c.Value != nil && n != *c.Value {
			return reference.Different(fmt.Sprintf("%q", c.Text), []any{n, err}, c.Value)
		}
		return nil
	})
}
