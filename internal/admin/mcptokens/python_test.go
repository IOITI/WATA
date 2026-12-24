package mcptokens

import (
	"encoding/json"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestAFileOfTokensIsTakenAsPythonTakesIt(t *testing.T) {
	reference.Each(t, "former", func(c struct {
		Record  json.RawMessage
		Taken   []map[string]any
		Refused *string
	},
	) error {
		tokens, err := formerTokens(c.Record)
		switch {
		case c.Refused != nil && (err == nil || err.Error() != *c.Refused):
			return reference.Different(string(c.Record), err, *c.Refused)
		case c.Refused == nil && err != nil:
			return reference.Different(string(c.Record), err, c.Taken)
		case len(tokens) != len(c.Taken):
			return reference.Different(string(c.Record), tokens, c.Taken)
		}
		for i, token := range tokens {
			want := c.Taken[i]
			if token.ID != want["id"] || token.Name != want["name"] || token.Digest != want["sha256"] ||
				written(token.CreatedAt) != want["created_at"] || written(token.EndsAt) != want["expires_at"] ||
				written(token.RevokedAt) != want["revoked_at"] {
				return reference.Different(string(c.Record), token, want)
			}
		}
		return nil
	})
}
