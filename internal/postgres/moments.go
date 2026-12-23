package postgres

import (
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype/zeronull"

	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// What a column takes and gives where the zero value is NULL.
type (
	orNull  = zeronull.Text        // a text, "" being NULL
	orNever = zeronull.Timestamptz // a moment, the zero one being NULL
)

// Moment reads a moment written as text, by Saxo, in a signal or by WATA itself, as the rows take it: with its offset from
// UTC, or in UTC without one. A text that holds nothing is no moment, the zero one. field says in the refusal what it was
// for.
func Moment(text, field string) (time.Time, error) {
	written := pytext.Strip(text)
	if written == "" {
		return time.Time{}, nil
	}
	if start, is := strings.CutSuffix(written, "Z"); is {
		written = start + "+00:00"
	}
	if at, _, err := pytime.Parse(written); err == nil {
		return at, nil
	}
	for _, layout := range []string{"%Y-%m-%d %H:%M:%S", "%Y-%m-%d %H:%M:%S.%f"} {
		if at, err := pytime.Strptime(written, layout); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("Unsupported datetime value for %s: %s", field, pytext.Repr(text))
}
