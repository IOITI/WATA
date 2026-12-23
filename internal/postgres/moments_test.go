package postgres

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/reference"
)

func TestAMomentIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Text  string     `json:"text"`
		Want  *time.Time `json:"want"`
		Error string     `json:"error"`
	}
	reference.Each(t, "moments", func(c question) error {
		at, err := Moment(c.Text, "execution_time_open")
		if c.Error != "" {
			if err == nil || "ValueError: "+err.Error() != c.Error {
				return reference.Different(c.Text, err, c.Error)
			}
			return nil
		}
		want := time.Time{} // no moment
		if c.Want != nil {
			want = *c.Want
		}
		if err != nil || !at.Equal(want) || at.IsZero() != (c.Want == nil) {
			return reference.Different(c.Text, []any{at, err}, want)
		}
		return nil
	})
}
