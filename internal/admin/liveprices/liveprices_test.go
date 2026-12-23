package liveprices

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestItListensOnlyWhileAChartDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var opened, closed atomic.Int32
		speak := make(chan func(take func([]byte), reading func(), failed func(error)))
		live := New(func(ctx context.Context, take func([]byte), reading func(), failed func(error)) {
			opened.Add(1)
			defer closed.Add(1)
			for {
				select {
				case <-ctx.Done():
					return
				case say := <-speak:
					say(take, reading, failed)
				}
			}
		}, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { live.Run(ctx); close(ended) }()
		synctest.Wait()
		if opened.Load() != 0 {
			t.Fatal("it listens though no chart does")
		}

		queue := live.Subscribe("capital/US100")
		speak <- func(take func([]byte), reading func(), failed func(error)) {
			failed(errors.New("refused"))
			reading()
			reading()
			failed(errors.New("lost, and made again without a word"))
			take([]byte("not json"))
			take([]byte(`[1]`))
			take([]byte(`{"type": "quote", "ref": "capital/US100"}`))
		}
		synctest.Wait()
		var kinds []any
		for len(queue) > 0 {
			kinds = append(kinds, (<-queue).Get("type"), live.Snapshot("capital/US100").Get("detail"))
		}
		if len(kinds) != 6 || kinds[0] != "live" || kinds[2] != "live" || kinds[4] != "quote" || kinds[1] != nil {
			t.Fatal(kinds)
		}

		live.Unsubscribe("capital/US100", queue)
		time.Sleep(idleClose - 2*time.Second)
		if closed.Load() != 0 {
			t.Fatal("closed before a minute")
		}
		time.Sleep(4 * time.Second)
		if closed.Load() != 1 || live.Snapshot("capital/US100").Get("quote") != any(nil) && live.Snapshot("capital/US100").Get("live") != false {
			t.Fatal(closed.Load(), live.Snapshot("capital/US100"))
		}

		// A chart that left while RabbitMQ was out of reach is enough not to try again.
		queue = live.Subscribe("capital/US100")
		speak <- func(_ func([]byte), _ func(), failed func(error)) { failed(errors.New("refused")) }
		live.Unsubscribe("capital/US100", queue)
		time.Sleep(2 * time.Second)
		if opened.Load() != 2 || closed.Load() != 2 {
			t.Fatal(opened.Load(), closed.Load())
		}
		stop()
		<-ended
	})
}
