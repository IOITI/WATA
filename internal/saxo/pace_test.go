package saxo

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestOrdersLeaveInTheOrderTheyWereAskedIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			p     pacer
			mu    sync.Mutex
			left  []int
			at    []time.Duration
			all   sync.WaitGroup
			begun = time.Now()
		)
		stopped, stop := context.WithCancel(t.Context())
		for n := range 5 {
			ctx, placed := t.Context(), make(chan struct{})
			if n == 2 {
				ctx = stopped // the third one gives up while it waits
			}
			all.Go(func() {
				if err := p.wait(WhenInLine(ctx, func() { close(placed) })); err != nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				left, at = append(left, n), append(at, time.Since(begun))
			})
			<-placed
		}
		time.Sleep(500 * time.Millisecond)
		stop()
		all.Wait()
		if !slices.Equal(left, []int{0, 1, 3, 4}) || !slices.Equal(at, []time.Duration{0, orderSpacing, 2 * orderSpacing, 3 * orderSpacing}) {
			t.Errorf("they left as %v, after %v", left, at)
		}
		time.Sleep(time.Minute)
		if again := time.Now(); p.wait(t.Context()) != nil || time.Since(again) != 0 {
			t.Error("an order waits long after the last one")
		}
	})
}
