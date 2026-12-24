package program

import (
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
)

// Background is the work a service does beside its main one and never waits for: a row written, a message sent. Its zero
// value is ready.
type Background struct {
	mu      sync.Mutex
	running int
	idle    chan struct{} // closed once nothing runs, nil while nobody waits for that
}

// Go begins some work, and returns at once. A fault in it is logged, after the words of what failed.
func (b *Background) Go(log *slog.Logger, failed string, work func()) {
	b.mu.Lock()
	b.running++
	b.mu.Unlock()
	go func() {
		defer b.ended()
		fault.Guard(log, failed, work)
	}()
}

func (b *Background) ended() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running--; b.running == 0 && b.idle != nil {
		close(b.idle)
		b.idle = nil
	}
}

// Wait gives what is under way a time to end in, at a stop.
func (b *Background) Wait(within time.Duration) {
	b.mu.Lock()
	if b.running == 0 {
		b.mu.Unlock()
		return
	}
	if b.idle == nil {
		b.idle = make(chan struct{})
	}
	idle := b.idle
	b.mu.Unlock()
	select {
	case <-idle:
	case <-time.After(within):
	}
}

// InTurn does something with each, so many at a time at most, and returns once all are done. Each is begun once the one
// before says that it is on its way, or is done: what they ask of a server then leaves in their order. A fault in one is
// raised again once the others are done.
func InTurn[T any](ones []T, atOnce int, do func(i int, one T, onItsWay func())) {
	var all sync.WaitGroup
	free, went := make(chan struct{}, atOnce), make([]error, len(ones))
	for i, one := range ones {
		free <- struct{}{}
		gone := make(chan struct{})
		onItsWay := sync.OnceFunc(func() { close(gone) })
		all.Go(func() {
			defer func() {
				onItsWay()
				<-free
			}()
			went[i] = fault.Try(func() error { do(i, one, onItsWay); return nil })
		})
		<-gone
	}
	all.Wait()
	fault.Raise(went)
}
