package telegram

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
)

// Lines are what a part of WATA says on Telegram while it goes on: nobody waits for them, and they are said one after the
// other, in the order they were given. The zero value is ready.
type Lines struct {
	mu      sync.Mutex
	waiting []func()
	saying  bool
	under   sync.WaitGroup
}

// Say has a line said by send, which has within for it. What goes wrong is logged after unsaid, the words of what failed.
func (l *Lines) Say(log *slog.Logger, unsaid string, within time.Duration, line string, send func(ctx context.Context, text string) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.waiting = append(l.waiting, fault.Guarded(log, unsaid, func() {
		ctx, cancel := context.WithTimeout(context.Background(), within)
		defer cancel()
		if err := send(ctx, line); err != nil {
			log.Warn(unsaid + ": " + err.Error())
		}
	}))
	if !l.saying {
		l.saying = true
		l.under.Go(l.all)
	}
}

func (l *Lines) all() {
	for say := l.next(); say != nil; say = l.next() {
		say()
	}
}

func (l *Lines) next() func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.waiting) == 0 {
		l.saying = false
		return nil
	}
	first := l.waiting[0]
	l.waiting = l.waiting[1:]
	return first
}

// Wait waits for what is being said.
func (l *Lines) Wait() { l.under.Wait() }
