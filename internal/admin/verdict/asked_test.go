package verdict

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// question is what Python was given and what it answered, both as JSON text, or the words it raised.
type question struct {
	Fn    string  `json:"fn"`
	In    string  `json:"in"`
	Want  *string `json:"want"`
	Error *string `json:"error"`
}

// asked puts each question of a subject to answer, and compares what Go writes with what Python wrote.
func asked(t *testing.T, name string, answer func(fn string, given any) (any, error)) {
	t.Helper()
	reference.Each(t, name, func(q question) error {
		given, err := pyjson.UnmarshalString(q.In)
		if err != nil {
			return err
		}
		got, err := answer(q.Fn, given)
		if q.Error != nil {
			if err == nil || err.Error() != *q.Error {
				return reference.Different(q.Fn+" "+q.In, err, *q.Error)
			}
			return nil
		}
		if err != nil {
			return reference.Different(q.Fn+" "+q.In, err, *q.Want)
		}
		whole, err := pyjson.Marshal(got, pyjson.Style{})
		if err != nil {
			return err
		}
		if text := reference.Spaced(string(whole)); text != *q.Want {
			at := 0
			for at < len(text) && at < len(*q.Want) && text[at] == (*q.Want)[at] {
				at++
			}
			from := max(0, at-150)
			return reference.Different(q.Fn+" "+q.In, "…"+text[from:min(len(text), at+100)],
				"…"+(*q.Want)[from:min(len(*q.Want), at+100)])
		}
		return nil
	})
}
