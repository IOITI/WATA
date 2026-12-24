package program

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/fault"
)

func TestWhatIsUnderWayHasATimeToEndIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Background
		started := time.Now()
		b.Wait(time.Hour) // nothing runs
		var said strings.Builder
		log := slog.New(slog.NewTextHandler(&said, nil))
		b.Go(log, "The first", func() {
			time.Sleep(2 * time.Second)
			panic("nobody guards me") // which ends neither the program nor what is waited for
		})
		b.Go(log, "The second", func() { time.Sleep(3 * time.Second) })
		b.Wait(time.Second)
		if took := time.Since(started); took != time.Second {
			t.Errorf("it waited %s, not the second it was given", took)
		}
		b.Wait(time.Hour)
		if took := time.Since(started); took != 3*time.Second {
			t.Errorf("it waited until %s, not until the last had ended", took)
		}
		if !strings.Contains(said.String(), "The first: nobody guards me") {
			t.Errorf("a fault is said so: %s", said.String())
		}
	})
}

func TestAFaultInOneIsRaisedAgainOnceTheOthersAreDone(t *testing.T) {
	var done atomic.Int32
	err := fault.Try(func() error {
		InTurn([]int{0, 1, 2, 3}, 2, func(_, one int, _ func()) {
			if one == 1 {
				panic("no such one")
			}
			done.Add(1)
		})
		return nil
	})
	if done.Load() != 3 || err == nil || err.Error() != "no such one" {
		t.Errorf("%d others are done, and it gives %v", done.Load(), err)
	}
}

func TestEachIsBegunOnceTheOneBeforeIsOnItsWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			mu     sync.Mutex
			left   []int
			most   int
			at     int
			begun  = time.Now()
			ended  []time.Duration
			lasts  = []time.Duration{5, 1, 1, 1, 1}
			before = []time.Duration{2, 0, 0, 0, 0}
		)
		InTurn(lasts, 3, func(i int, long time.Duration, onItsWay func()) {
			mu.Lock()
			at++
			most = max(most, at)
			mu.Unlock()
			time.Sleep(before[i] * time.Second)
			mu.Lock()
			left = append(left, i)
			mu.Unlock()
			if i != 3 { // which says nothing: the next one waits for its end
				onItsWay()
				onItsWay()
			}
			time.Sleep(long * time.Second)
			mu.Lock()
			at--
			ended = append(ended, time.Since(begun))
			mu.Unlock()
		})
		if !slices.Equal(left, []int{0, 1, 2, 3, 4}) || most != 3 {
			t.Errorf("they left as %v, %d at a time", left, most)
		}
		if want := []time.Duration{3, 3, 4, 5, 7}; !slices.EqualFunc(ended, want, func(a, b time.Duration) bool { return a == b*time.Second }) {
			t.Errorf("they ended after %v, not %v seconds", ended, want)
		}
	})
}
