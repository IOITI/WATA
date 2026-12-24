package stream

import (
	"context"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// A price that comes as those before it are read, to be told, is told after them: nothing else would have it told until the
// next one, and an exit would wait for that. Each pair of changes is a little further apart than the one before.
func TestAChangeThatComesWhileOthersAreReadIsTold(t *testing.T) {
	var last atomic.Int64
	s := New(Options{Log: slog.New(slog.DiscardHandler), Positions: func(_ context.Context, held []saxo.Position) error {
		last.Store(int64(held[0].Bid.Float()))
		return nil
	}})
	ctx, end := context.WithCancel(t.Context())
	var telling sync.WaitGroup
	telling.Go(func() { s.tellPositions(ctx) })
	moves := func(bid int) {
		if err := s.takePositions(pyjson.Obj("PositionId", "7001", "PositionView", pyjson.Obj("Bid", bid))); err != nil {
			t.Error(err)
		}
		s.sayMoved()
	}
	for bid := 2; bid < 40000 && !t.Failed(); bid += 2 {
		moves(bid - 1)
		for first := time.Now(); time.Since(first) < time.Duration(bid%2000)*10*time.Nanosecond; {
		}
		moves(bid)
		for began := time.Now(); last.Load() != int64(bid); runtime.Gosched() {
			if time.Since(began) > 10*time.Second {
				t.Errorf("the bid %d is not told: the last one told is %d", bid, last.Load())
				break
			}
		}
	}
	end()
	telling.Wait()
}
