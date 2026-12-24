// Package fault keeps a service going through a fault of its own: a nil followed, an index past the end.
//
// Python's loops go on after any exception. In Go a panic that nobody catches ends the whole program, and ends it again at
// each start when a row, a kept file or a message brings it back: a position monitor that will not start judges no position
// at all. So what goes on for weeks does each of its turns through here, and a fault costs that turn alone.
package fault

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Fault is a panic, given as an error.
type Fault struct {
	What  any
	Where string // the stack as it happened
}

func (f *Fault) Error() string { return fmt.Sprint(f.What) }

// Unwrap gives the error that it was raised with, when it was one.
func (f *Fault) Unwrap() error {
	err, _ := f.What.(error)
	return err
}

// Kind and PythonName are what it is called where an error is told by its Python name.
func (f *Fault) Kind() string       { return "RuntimeError" }
func (f *Fault) PythonName() string { return f.Kind() }

// Try does a turn, and gives its error: a fault in it is one.
func Try(turn func() error) (err error) {
	defer func() {
		what := recover()
		if one, is := what.(*Fault); is { // raised again: where it happened first is what counts
			err = one
		} else if what != nil {
			err = &Fault{what, string(debug.Stack())}
		}
	}()
	return turn()
}

// Together does things at once, and returns once each is done. A fault in one is raised again here, for whoever guards the
// caller: in a goroutine of its own, nobody would.
func Together(turns ...func()) {
	went := make([]error, len(turns))
	var all sync.WaitGroup
	for i, turn := range turns {
		all.Go(func() { went[i] = Try(func() error { turn(); return nil }) })
	}
	all.Wait()
	Raise(went)
}

// Raise raises again the first fault there is among what Try gave of things done elsewhere.
func Raise(went []error) {
	for _, one := range went {
		if one != nil {
			panic(one)
		}
	}
}

// Guard does a turn that gives no error. A fault in it is logged, after the words of what failed.
func Guard(log *slog.Logger, failed string, turn func()) {
	if err := Try(func() error { turn(); return nil }); err != nil {
		log.Error(failed + ": " + Told(err))
	}
}

// Guarded is a turn that Guard does, for a goroutine of its own.
func Guarded(log *slog.Logger, failed string, turn func()) func() {
	return func() { Guard(log, failed, turn) }
}

// Keep does what goes on until ctx ends, and takes it up again a while after a fault in it.
func Keep(ctx context.Context, log *slog.Logger, failed string, work func(ctx context.Context)) {
	for ctx.Err() == nil {
		err := Try(func() error { work(ctx); return nil })
		if err == nil {
			return
		}
		log.Error(failed + ": " + Told(err))
		select {
		case <-ctx.Done():
		case <-time.After(again):
		}
	}
}

const again = time.Minute

// Told is an error as a log holds it: a fault with where it happened, on the lines after it.
func Told(err error) string {
	if one, is := errors.AsType[*Fault](err); is {
		return err.Error() + "\n" + one.Where
	}
	return err.Error()
}
