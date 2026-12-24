package stream

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way. A
// subscription refused after a reset is in TestAResetOfEverything.

// emptied is a desk whose account holds nothing any more once its positions are asked for again.
type emptied struct{ *desk }

func (e emptied) Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	answer, err := e.desk.Subscribe(ctx, feed, asked)
	if feed == saxo.PositionFeed && len(e.was()) > 1 {
		return pyjson.Obj("Snapshot", pyjson.Obj("Data", []any{})), err
	}
	return answer, err
}

func TestAListThatIsEmptyAfterAResetIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began, told := time.Now(), []string{}
		s, _ := streaming(t, Options{Client: emptied{&desk{}}, Positions: func(_ context.Context, held []saxo.Position) error {
			told = append(told, fmt.Sprint(time.Since(began), " ", len(held)))
			return nil
		}}, connection{Opens: "yes", Then: []event{
			{1000, "frame", messageOf("_resetsubscriptions", "{}")}, {2000, "frame", messageOf("_resetsubscriptions", "{}")},
		}})
		over := running(t, s)
		time.Sleep(5 * time.Second)
		s.Stop(t.Context())
		over()
		if want := []string{"0s 1", "1s 0"}; !slices.Equal(told, want) {
			t.Errorf("the positions were told %q, not %q", told, want)
		}
	})
}

// Saxo says again what followed the last message read. Without one, what it told since the subscriptions is lost.
func TestWhatIsFollowedIsAskedForAgainWhenNothingWasRead(t *testing.T) {
	for name, is := range map[string]struct {
		first []event
		want  []string
	}{
		"nothing was": {[]event{{3000, "drop", ""}}, []string{
			"subscribe pos-2", "subscribe long", "unsubscribe pos-2", "unsubscribe long", "subscribe pos-3", "subscribe long",
		}},
		"a message was": {[]event{{1000, "frame", messageOf("_heartbeat", "{}")}, {3000, "drop", ""}}, []string{"subscribe pos-2", "subscribe long"}},
	} {
		synctest.Test(t, func(t *testing.T) {
			saxoAPI, told := &desk{}, new(atomic.Int64)
			s, _ := streaming(t, Options{Client: saxoAPI, Positions: func(context.Context, []saxo.Position) error {
				told.Add(1)
				return nil
			}}, connection{Opens: "yes", Then: is.first}, connection{Opens: "yes"})
			if err := s.Follow(t.Context(), []Subscription{{Reference: "long", UICs: []int{211}}}); err != nil {
				t.Fatal(err)
			}
			over := running(t, s)
			time.Sleep(10 * time.Second)
			if asked := saxoAPI.was(); !slices.Equal(asked, is.want) || told.Load() != int64(1+len(is.want)/6) {
				t.Errorf("%s: %q was asked, not %q, and the positions were told %d times", name, asked, is.want, told.Load())
			}
			s.Stop(t.Context())
			over()
		})
	}
}

// wary is a desk whose login gives another token once it is told that Saxo refused one.
type wary struct {
	*desk
	mu     sync.Mutex
	tokens []string
	told   []string
}

func (w *wary) Token(context.Context) (string, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.tokens[0], false, nil
}

func (w *wary) Distrust(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.told, w.tokens = append(w.told, token), w.tokens[1:]
}

func TestATokenTheStreamIsRefusedForIsUsedNoMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		login := &wary{tokens: []string{"first", "second", "third"}}
		login.desk = &desk{does: func(_ context.Context, asked string) error {
			switch asked {
			case "authorise second":
				return &saxo.Refusal{Status: 401}
			case "authorise third":
				return &saxo.Refusal{Status: 500}
			}
			return nil
		}}
		s, log := streaming(t, Options{Client: login, AuthoriseEvery: time.Minute}, connection{Opens: "401"}, connection{Opens: "503"}, connection{Opens: "yes"})
		over := running(t, s)
		time.Sleep(3 * time.Minute)
		s.Stop(t.Context())
		over()
		if want := []string{"first", "second"}; !slices.Equal(login.told, want) || !strings.Contains(log.String(), "rejected WebSocket connection: HTTP 401") {
			t.Errorf("the login was told of %v, not of %v\n%s", login.told, want, log)
		}
	})
}

// A snapshot that cannot be read leaves the positions as they were, for whoever is told of one that goes.
func TestASnapshotThatCannotBeReadEmptiesNothing(t *testing.T) {
	s := New(Options{Client: odd{&desk{}}, Log: slog.New(slog.DiscardHandler)})
	s.positionsAs = "pos"
	s.held.put("7001", pyjson.Obj("PositionId", "7001"))
	if err := s.askPositions(t.Context()); err == nil || len(s.held.keys) != 1 || s.subscribed {
		t.Errorf("%v, and %d are held", err, len(s.held.keys))
	}
}

type odd struct{ *desk }

func (odd) Subscribe(context.Context, saxo.Feed, *pyjson.Object) (*pyjson.Object, error) {
	return pyjson.Obj("Snapshot", pyjson.Obj("Data", []any{nil})), nil
}
