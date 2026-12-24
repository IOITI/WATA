package fault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestTry(t *testing.T) {
	refused := errors.New("refused")
	var nothing map[string][]int
	for name, one := range map[string]struct {
		turn func() error
		want string
		is   error
	}{
		"done":                 {func() error { return nil }, "", nil},
		"its own error":        {func() error { return refused }, "refused", refused},
		"a fault":              {func() error { _ = nothing["a"][3]; return nil }, "index out of range [3]", nil},
		"raised with an error": {func() error { panic(refused) }, "refused", refused},
	} {
		t.Run(name, func(t *testing.T) {
			err := Try(one.turn)
			if (err == nil) != (one.want == "") || err != nil && !strings.Contains(err.Error(), one.want) {
				t.Errorf("got %v", err)
			}
			if one.is != nil && !errors.Is(err, one.is) {
				t.Errorf("%v is not the error it came from", err)
			}
		})
	}
}

func TestGuardLogsAFaultWithWhereItHappened(t *testing.T) {
	var said strings.Builder
	log := slog.New(slog.NewTextHandler(&said, nil))
	Guard(log, "Keeping positions flat failed", func() { inside() })
	for _, part := range []string{"Keeping positions flat failed: ", "nil pointer dereference", "fault.inside"} {
		if !strings.Contains(said.String(), part) {
			t.Errorf("%q is not in the line: %s", part, said.String())
		}
	}
	said.Reset()
	if Guard(log, "Nothing", func() {}); said.Len() > 0 {
		t.Errorf("a turn that went well wrote %s", said.String())
	}
}

func TestTogetherRaisesAFaultAgainOnceAllAreDone(t *testing.T) {
	var others atomic.Int32
	one := func() {
		time.Sleep(time.Millisecond)
		others.Add(1)
	}
	err := Try(func() error {
		Together(one, inside, one)
		t.Error("the caller went on")
		return nil
	})
	if raised, is := errors.AsType[*Fault](err); !is || !strings.Contains(raised.Where, "fault.inside") {
		t.Errorf("got %v", err)
	}
	if others.Load() != 2 {
		t.Errorf("%d of the two others were done", others.Load())
	}
	Together(one, one)
	if others.Load() != 4 {
		t.Error("two that went well were not both done")
	}
}

func inside() {
	var none *slog.Logger
	none.Info("nobody")
}

func TestWhatGoesOnIsTakenUpAgainAfterAFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said strings.Builder
		log := slog.New(slog.NewTextHandler(&said, nil))
		ctx, end := context.WithCancel(t.Context())
		began, times := time.Now(), 0
		Keep(ctx, log, "The evening's task failed", func(ctx context.Context) {
			if times++; times < 3 {
				panic("no such evening")
			}
		})
		if took := time.Since(began); times != 3 || took != 2*time.Minute || strings.Count(said.String(), "The evening's task failed: no such evening") != 2 {
			t.Errorf("done %d times in %s, and it says %s", times, took, said.String())
		}
		time.AfterFunc(90*time.Second, end)
		Keep(ctx, log, "It", func(context.Context) { panic("always") })
		if took := time.Since(began); took != 3*time.Minute+30*time.Second {
			t.Errorf("it ends %s after ctx does", took-3*time.Minute-30*time.Second)
		}
	})
}

func TestToldGivesTheStackOfAFaultAlone(t *testing.T) {
	if got := Told(io.EOF); got != "EOF" {
		t.Errorf("got %q", got)
	}
	err := fmt.Errorf("the look: %w", Try(func() error { panic("no such thing") }))
	if got := Told(err); !strings.HasPrefix(got, "the look: no such thing\n") || !strings.Contains(got, "goroutine ") {
		t.Errorf("got %.200q", got)
	}
}
