package trader

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Each step is run whatever became of the one before, none once a signal is in hand, and the slowest is named.
func TestARehearsalGoesThroughItsStepsUntilASignalComes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ran, busy := []string{}, false
		at := func(name string, takes time.Duration, err error, then func()) step {
			return step{name, func(context.Context) error {
				ran = append(ran, name)
				time.Sleep(takes)
				if then != nil {
					then()
				}
				return err
			}}
		}
		took := rehearse(t.Context(), []step{
			at("first", time.Millisecond, errors.New("refused"), nil),
			at("second", 20*time.Millisecond, nil, nil),
			at("third", 2*time.Millisecond, nil, func() { busy = true }),
			at("fourth", time.Millisecond, nil, nil),
		}, func() bool { return busy })
		if !slices.Equal(ran, []string{"first", "second", "third"}) || took.steps != 3 {
			t.Error(ran, took.steps)
		}
		if took.clock != 23*time.Millisecond || took.slowest != "second" || took.longest != 20*time.Millisecond {
			t.Error(took)
		}
	})
}
