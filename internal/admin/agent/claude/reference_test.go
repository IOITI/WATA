package claude

import (
	"testing"

	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
)

func TestAnAnswerCutShortIsReadAsTheSDKReadsIt(t *testing.T) {
	type question struct {
		Text, Want string
		Failed     bool
	}
	reference.Each(t, "partial", func(q question) error {
		value, err := parsePartial(q.Text)
		if (err != nil) != q.Failed {
			return reference.Different(q.Text, err, q.Want)
		}
		if err == nil && pytext.ReprOf(value) != q.Want {
			return reference.Different(q.Text, pytext.ReprOf(value), q.Want)
		}
		return nil
	})
}
