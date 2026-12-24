package pause

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestAPauseLastsAsLongAsItsContextAtMost(t *testing.T) {
	for name, c := range map[string]struct {
		long, ends, want time.Duration
		wrong            error
	}{
		"whole":                {3 * time.Second, time.Minute, 3 * time.Second, nil},
		"cut":                  {time.Minute, 2 * time.Second, 2 * time.Second, context.DeadlineExceeded},
		"none":                 {0, time.Minute, 0, nil},
		"none, already over":   {-time.Second, 0, 0, context.DeadlineExceeded},
		"some, already over":   {time.Second, 0, 0, context.DeadlineExceeded},
		"a moment that passed": {-time.Second, time.Minute, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), c.ends)
				defer cancel()
				began := time.Now()
				if err := For(ctx, c.long); !errors.Is(err, c.wrong) || time.Since(began) != c.want {
					t.Errorf("%v after %v, want %v after %v", err, time.Since(began), c.wrong, c.want)
				}
			})
		})
	}
}
