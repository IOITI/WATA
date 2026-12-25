package stream

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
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

var _ Client = (*saxo.Client)(nil)

// desk is Saxo's REST API and the login, in these tests: what is asked of them is noted, then done as the test says.
type desk struct {
	mu    sync.Mutex
	asked []string
	does  func(ctx context.Context, asked string) error // nil for what is done at once
	token func(ctx context.Context) (string, bool, error)
}

func (d *desk) ask(ctx context.Context, what string) error {
	d.mu.Lock()
	d.asked = append(d.asked, what)
	d.mu.Unlock()
	if d.does == nil {
		return nil
	}
	return d.does(ctx, what)
}

func (d *desk) was() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.asked)
}

func (d *desk) Token(ctx context.Context) (string, bool, error) {
	if d.token == nil {
		return "a token", false, nil
	}
	return d.token(ctx)
}

func (d *desk) Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	if err := d.ask(ctx, "subscribe "+asked.Get("ReferenceId").(string)); err != nil {
		return nil, err
	}
	thing := pyjson.Obj("PositionId", "7001", "PositionBase", pyjson.Obj("Amount", 10, "Status", "Open"))
	if feed == saxo.InfoPriceFeed {
		thing = pyjson.Obj("Uic", int64(211), "Quote", pyjson.Obj("Bid", 5.07))
	}
	return pyjson.Obj("Snapshot", pyjson.Obj("Data", []any{thing})), nil
}

func (d *desk) Unsubscribe(ctx context.Context, _ saxo.Feed, _, reference string) error {
	return d.ask(ctx, strings.TrimSpace("unsubscribe "+reference))
}

func (d *desk) Authorise(ctx context.Context, _, token string) error {
	return d.ask(ctx, "authorise "+token)
}

// streaming makes a stream of a desk's, whose connections do as they are told, one after the other.
func streaming(t *testing.T, o Options, connections ...connection) (*Stream, *bytes.Buffer) {
	t.Helper()
	log := &bytes.Buffer{}
	o.Environment, o.Log = somewhere, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if o.RetryAfter == 0 {
		o.RetryAfter, o.RetryAtMost = time.Second, time.Minute
	}
	if o.AuthoriseEvery == 0 {
		o.AuthoriseEvery = time.Hour
	}
	s, names, began := New(o), 0, time.Now()
	s.name = func(prefix string) string {
		names++
		return prefix + "-" + string(rune('0'+names))
	}
	s.dial = func(context.Context, string, string) (net.Conn, error) {
		if len(connections) == 0 {
			return nil, errors.New("Saxo is not there")
		}
		does := connections[0]
		connections = connections[1:]
		ours, theirs := net.Pipe()
		t.Cleanup(func() { _ = theirs.Close() })
		go (&standIn{wire: theirs, does: does, began: began, writing: make(chan struct{}, 1)}).serve()
		return ours, nil
	}
	return s, log
}

// running runs a stream, and gives what waits for its end.
func running(t *testing.T, s *Stream) (over func() time.Duration) {
	t.Helper()
	began := time.Now()
	ended := make(chan time.Duration, 1)
	go func() {
		s.Run(t.Context())
		ended <- time.Since(began)
	}()
	return func() time.Duration { return <-ended }
}

func TestAStreamStoppedBeforeItRunsNeverDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saxo := &desk{}
		s, log := streaming(t, Options{Client: saxo})
		s.Stop(t.Context())
		s.Run(t.Context())
		s.Stop(t.Context())
		if len(saxo.was()) > 0 || log.Len() > 0 || s.Connected() || !s.LastHeard().IsZero() {
			t.Error(saxo.was(), log)
		}
	})
}

func TestAStopEndsTheWaitForAnotherConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, log := streaming(t, Options{Client: &desk{}, RetryAfter: 30 * time.Second, RetryAtMost: 30 * time.Second})
		over := running(t, s)
		time.Sleep(5 * time.Second)
		s.Stop(t.Context())
		if took := over(); took != 5*time.Second {
			t.Error("it ended after", took)
		}
		if !strings.Contains(log.String(), "logger=src.saxo_streaming.client") || strings.Count(log.String(), "Connecting to Saxo") != 1 {
			t.Error(log)
		}
	})
}

// What is asked of Saxo as the stream stops is not waited for, be it the login's token, for which a lapsed login waits for
// minutes.
func TestAStopEndsWhatIsBeingAsked(t *testing.T) {
	never := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	for _, one := range []struct {
		what  string
		saxo  *desk
		wants []string // what is asked, whole
	}{
		{"the token of a connection", &desk{token: func(ctx context.Context) (string, bool, error) { return "", false, never(ctx) }}, nil},
		{"the positions", &desk{does: func(ctx context.Context, asked string) error {
			if asked == "subscribe pos-2" {
				return never(ctx)
			}
			return nil
		}}, []string{"subscribe pos-2"}},
		{"prices", &desk{does: func(ctx context.Context, asked string) error {
			if asked == "subscribe long" {
				return never(ctx)
			}
			return nil
		}}, []string{"subscribe pos-2", "subscribe long", "unsubscribe"}},
	} {
		t.Run(one.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				nothing := func(context.Context, []saxo.Position) error { return nil }
				s, log := streaming(t, Options{Client: one.saxo, Positions: nothing}, connection{Opens: "yes"})
				if err := s.Follow(t.Context(), []Subscription{{Reference: "long", AssetType: "MiniFuture", UICs: []int{211}}}); err != nil {
					t.Error(err)
				}
				over := running(t, s)
				time.Sleep(5 * time.Second)
				s.Stop(t.Context())
				if took := over(); took != 5*time.Second {
					t.Error("it ended after", took)
				}
				if got := one.saxo.was(); !slices.Equal(got, one.wants) {
					t.Errorf("%q was asked, not %q", got, one.wants)
				}
				if strings.Contains(log.String(), "context canceled") {
					t.Error("a stop is no error:", log)
				}
			})
		})
	}
}

// A stream whose context ends leaves its connection and its subscriptions, until Stop.
func TestAStreamEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saxo := &desk{}
		s, log := streaming(t, Options{Client: saxo, Prices: func(context.Context, Prices) error { return nil }}, connection{Opens: "yes"})
		_ = s.Follow(t.Context(), []Subscription{{Reference: "long", AssetType: "MiniFuture", UICs: []int{211}}})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		s.Run(ctx)
		if active, wanted := s.Subscriptions(); !s.Connected() || active != 1 || wanted != 1 {
			t.Error(s.Connected(), active, wanted)
		}
		s.Stop(t.Context())
		if active, wanted := s.Subscriptions(); s.Connected() || active != 0 || wanted != 1 || !slices.Equal(saxo.was(), []string{"subscribe long", "unsubscribe"}) {
			t.Error(s.Connected(), active, wanted, saxo.was())
		}
		if !strings.Contains(log.String(), "WebSocket closed gracefully.") {
			t.Error(log)
		}
	})
}

// A login that waits for its code holds up the reading of the stream, never what the positions are for: selling them.
func TestATokenThatTakesLongDoesNotHoldThePositions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lapsed := make(chan struct{})
		saxoAPI := &desk{}
		saxoAPI.token = func(ctx context.Context) (string, bool, error) {
			if len(saxoAPI.was()) == 0 {
				return "a token", false, nil
			}
			select {
			case <-lapsed:
				return "another", true, nil
			case <-ctx.Done():
				return "", false, ctx.Err()
			}
		}
		told := make(chan int, 9)
		s, _ := streaming(t, Options{Client: saxoAPI, Positions: func(_ context.Context, held []saxo.Position) error {
			told <- len(held)
			return nil
		}}, connection{Opens: "yes", Then: []event{{3000, "frame", messageOf("_resetsubscriptions", "{}")}}})
		over := running(t, s)
		time.Sleep(time.Minute) // the reset waits for a token
		if n := <-told; n != 1 || len(told) > 0 {
			t.Error("positions told:", n)
		}
		if gone := s.Forget("7001", "7002"); !slices.Equal(gone, []string{"7001"}) {
			t.Error(gone)
		}
		synctest.Wait()
		if len(told) != 1 || <-told != 0 {
			t.Error("a position sold meanwhile was not told")
		}
		close(lapsed)
		synctest.Wait()
		if got := saxoAPI.was(); !slices.Equal(got, []string{"subscribe pos-2", "unsubscribe pos-2", "subscribe pos-3"}) || <-told != 1 {
			t.Error(got)
		}
		s.Stop(t.Context())
		over()
	})
}

// What the service does with its positions is told that the stream ends, and Stop waits for it: a sale is not left half done.
func TestWhatTheServiceDoesEndsBeforeTheStream(t *testing.T) {
	for _, asked := range []string{"stop", "_disconnect"} {
		t.Run(asked, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				does := connection{Opens: "yes"}
				if asked == "_disconnect" {
					does.Then = []event{{5000, "frame", messageOf("_disconnect", "{}")}, {5001, "frame", messageOf("_heartbeat", "{}")}}
				}
				ended := time.Time{}
				s, log := streaming(t, Options{Client: &desk{}, Positions: func(ctx context.Context, _ []saxo.Position) error {
					<-ctx.Done()
					time.Sleep(2 * time.Second)
					ended = time.Now()
					return errors.New("the stream ended meanwhile")
				}}, does)
				began := time.Now()
				over := running(t, s)
				if asked == "_disconnect" {
					if took := over(); took != 5001*time.Millisecond {
						t.Error("it ended after", took)
					}
				} else {
					time.Sleep(5001 * time.Millisecond)
				}
				s.Stop(t.Context())
				if at := ended.Sub(began); at != 7001*time.Millisecond || !time.Now().Equal(ended) {
					t.Error("it ended after", at, "and the stream after", time.Since(began))
				}
				if strings.Contains(log.String(), "callback") {
					t.Error("a stop is no error:", log)
				}
			})
		})
	}
}

// What goes wrong in what the service does with its positions, or in opening the stream, is said, and the stream goes on.
func TestAFaultLeavesTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told, asked atomic.Int32
		client := &desk{does: func(context.Context, string) error {
			if asked.Add(1) == 1 {
				panic("no such subscription")
			}
			return nil
		}}
		s, log := streaming(t, Options{Client: client, Positions: func(context.Context, []saxo.Position) error {
			if told.Add(1) == 1 {
				panic("no such position")
			}
			return nil
		}}, connection{Opens: "yes"}, connection{Opens: "yes", Then: []event{
			{2000, "frame", messageOf("pos-2", `[{"PositionId": "7001", "PositionBase": {"Amount": 9}}]`)},
		}})
		over := running(t, s)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if !s.Connected() || told.Load() != 2 {
			t.Errorf("connected: %t, and told %d times", s.Connected(), told.Load())
		}
		for _, line := range []string{"Stream error: no such subscription", "Error in positions-update callback: no such position"} {
			if !strings.Contains(log.String(), line) {
				t.Errorf("%q is not said:\n%s", line, log)
			}
		}
		s.Stop(t.Context())
		over()
	})
}

// While the service is slow with the prices it is told, a message that changes none is over at once and those after it are read;
// one that changes some waits for its turn to be told.
func TestAMessageThatChangesNoPriceWaitsForNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began, told := time.Now(), []string{}
		s, log := streaming(t, Options{Client: &desk{}, Prices: func(_ context.Context, now Prices) error {
			at := time.Since(began)
			told = append(told, fmt.Sprint(at, " ", now.Of.Reference, " ", now.Rows[0].Get("Quote").(*pyjson.Object).Get("Bid")))
			if at > 0 && now.Of.Reference == "b" {
				time.Sleep(10 * time.Second)
			}
			return nil
		}}, connection{Opens: "yes", Then: []event{
			{1000, "frame", messageOf("_resetsubscriptions", `{"TargetReferenceIds": ["b"]}`)},
			{2000, "frame", messageOf("a", `{}`)},
			{3000, "frame", messageOf("a", `7`)},
			{4000, "frame", messageOf("a", `{"Uic": 211, "Quote": {"Bid": 6}}`)},
		}})
		if err := s.Follow(t.Context(), []Subscription{{Reference: "a", UICs: []int{211}}, {Reference: "b", UICs: []int{211}}}); err != nil {
			t.Fatal(err)
		}
		over := running(t, s)
		time.Sleep(15 * time.Second)
		s.Stop(t.Context())
		over()
		if !regexp.MustCompile(`:00:03\.000\S* .*Unexpected info price payload type: <class 'int'>`).MatchString(log.String()) {
			t.Error("the message after one that changes nothing is not read as it comes:", log)
		}
		if want := []string{"0s a 5.07", "0s b 5.07", "1s b 5.07", "11s a 6"}; !slices.Equal(told, want) {
			t.Errorf("it is told %q, not %q", told, want)
		}
	})
}

// A reset of everything makes the positions' subscription again, then those to prices. When Saxo refuses the first, the others
// are left as they are, and the positions are asked for again when the stream comes back.
func TestAResetOfEverything(t *testing.T) {
	for name, want := range map[string][]string{
		"taken": {
			"subscribe pos-2", "subscribe long", "unsubscribe pos-2", "subscribe pos-3", "unsubscribe long", "subscribe long",
		},
		// And asked for again, on another connection each time. Python left the positions unfollowed until the connection ended.
		"refused": {"subscribe pos-2", "subscribe long", "unsubscribe pos-2", "subscribe pos-3", "subscribe pos-3", "subscribe pos-3"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began, told := time.Now(), []string{}
				saxoAPI := &desk{does: func(_ context.Context, asked string) error {
					if name == "refused" && asked == "subscribe pos-3" && time.Since(began) < 3*time.Second {
						return errors.New("not now")
					}
					return nil
				}}
				s, log := streaming(t, Options{Client: saxoAPI, Positions: func(_ context.Context, held []saxo.Position) error {
					told = append(told, fmt.Sprint(time.Since(began), " ", len(held)))
					return nil
				}},
					connection{Opens: "yes", Then: []event{{1000, "frame", messageOf("_resetsubscriptions", "{}")}}},
					connection{Opens: "yes"}, connection{Opens: "yes"})
				if err := s.Follow(t.Context(), []Subscription{{Reference: "long", UICs: []int{211}}}); err != nil {
					t.Fatal(err)
				}
				over := running(t, s)
				time.Sleep(10 * time.Second)
				if asked := saxoAPI.was(); !slices.Equal(asked, want) {
					t.Errorf("%q was asked, not %q", asked, want)
				}
				s.Stop(t.Context())
				over()
				if want := map[string][]string{"taken": {"0s 1", "1s 1"}, "refused": {"0s 1", "4s 1"}}[name]; !slices.Equal(told, want) {
					t.Errorf("the positions were told %q, not %q", told, want)
				}
				if strings.Contains(log.String(), "Error parsing WS frame: not now") != (name == "refused") {
					t.Error(log)
				}
			})
		})
	}
}

// What Saxo tells of a subscription being made again comes after its snapshot, in order; from then on it comes as before.
// Asked for again before the old one has ended, it is made again once; asked for later, once more.
func TestWhatComesWhileASubscriptionIsMadeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began, told := time.Now(), []string{}
		saxoAPI := &desk{does: func(_ context.Context, asked string) error {
			switch {
			case asked == "unsubscribe long":
				time.Sleep(time.Second)
			case time.Since(began) > 0:
				time.Sleep(2 * time.Second)
			}
			return nil
		}}
		again := messageOf("_resetsubscriptions", `{"TargetReferenceIds": ["long"]}`)
		bid := func(price string) string { return messageOf("long", `{"Uic": 211, "Quote": {"Bid": `+price+`}}`) }
		s, _ := streaming(t, Options{Client: saxoAPI, Prices: func(_ context.Context, now Prices) error {
			told = append(told, fmt.Sprint(time.Since(began), " ", now.Rows[0].Get("Quote").(*pyjson.Object).Get("Bid")))
			return nil
		}}, connection{Opens: "yes", Then: []event{
			{1000, "frame", again}, {1500, "frame", again}, {1700, "frame", bid("4")}, // the last words of the one before: not told
			{2500, "frame", bid("6")}, {3000, "frame", bid("7")}, {5000, "frame", bid("8")},
			{6000, "frame", again}, {8000, "frame", again},
		}})
		if err := s.Follow(t.Context(), []Subscription{{Reference: "long", UICs: []int{211}}}); err != nil {
			t.Fatal(err)
		}
		over := running(t, s)
		time.Sleep(20 * time.Second)
		s.Stop(t.Context())
		over()
		if want := []string{"0s 5.07", "4s 5.07", "4s 6", "4s 7", "5s 8", "9s 5.07", "12s 5.07"}; !slices.Equal(told, want) {
			t.Errorf("it is told %q, not %q", told, want)
		}
		if asked, want := strings.Join(saxoAPI.was(), ", "), "subscribe long"+strings.Repeat(", unsubscribe long, subscribe long", 3)+", unsubscribe"; asked != want {
			t.Errorf("%s was asked, not %s", asked, want)
		}
	})
}

// A subscription that waits for its turn is made again once, however often Saxo asks; and one that is being made again is
// not asked for a second time by a change of what is followed.
func TestASubscriptionBeingMadeAgainIsAskedForOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		saxoAPI := &desk{does: func(context.Context, string) error {
			if time.Since(began) > 0 {
				time.Sleep(time.Second)
			}
			return nil
		}}
		s, _ := streaming(t, Options{Client: saxoAPI, Prices: func(context.Context, Prices) error { return nil }},
			connection{Opens: "yes", Then: []event{
				{1000, "frame", messageOf("_resetsubscriptions", `{"TargetReferenceIds": ["long", "short"]}`)},
				{1500, "frame", messageOf("_resetsubscriptions", `{"TargetReferenceIds": ["short"]}`)},
			}})
		wanted := []Subscription{{Reference: "long", UICs: []int{211}}, {Reference: "short", UICs: []int{212}}}
		if err := s.Follow(t.Context(), wanted); err != nil {
			t.Fatal(err)
		}
		over := running(t, s)
		time.Sleep(2500 * time.Millisecond) // the first has ended, and the new one is being asked for
		if err := s.Follow(t.Context(), wanted); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		if asked, want := strings.Join(saxoAPI.was(), ", "),
			"subscribe long, subscribe short, unsubscribe long, subscribe long, unsubscribe short, subscribe short"; asked != want {
			t.Errorf("%s was asked, not %s", asked, want)
		}
		s.Stop(t.Context())
		over()
	})
}

// The watchlist keeps the turbos that are followed, and is asked for them at any moment: at each of its searches, a list that
// changed is ended a moment before the new one is there.
func TestASubscriptionBeingReplacedIsFollowed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s *Stream
		var refused error
		followed := []string{}
		notes := func(_ context.Context, asked string) error {
			if strings.HasSuffix(asked, "scribe long") {
				time.Sleep(50 * time.Millisecond)
				followed = append(followed, fmt.Sprint(asked, " ", s.Follows("long"), " ", s.Follows("another")))
			}
			if asked == "subscribe long" {
				return refused
			}
			return nil
		}
		s, _ = streaming(t, Options{Client: &desk{does: notes}}, connection{Opens: "yes"})
		over := running(t, s)
		time.Sleep(time.Second)
		for _, one := range []struct {
			uics    []int
			refused error
			after   bool
		}{{[]int{211}, nil, true}, {[]int{211, 212}, nil, true}, {[]int{212}, &saxo.Refusal{Status: 400}, false}, {[]int{211}, nil, true}, {nil, nil, false}} {
			refused = one.refused
			if err := s.Follow(t.Context(), []Subscription{{Reference: "long", UICs: one.uics}}); !errors.Is(err, one.refused) || s.Follows("long") != one.after {
				t.Errorf("%v: %v, and it is followed: %t", one.uics, err, s.Follows("long"))
			}
		}
		if want := []string{
			"subscribe long true false", "unsubscribe long true false", "subscribe long true false", "unsubscribe long true false", "subscribe long true false",
			"subscribe long true false", "unsubscribe long true false",
		}; !slices.Equal(followed, want) {
			t.Errorf("%q, not %q", followed, want)
		}
		s.Stop(t.Context())
		over()
	})
}

// messageOf is what Saxo says under a reference, as a connection's script holds it.
func messageOf(reference, payload string) string {
	said := []byte{7, 0, 0, 0, 0, 0, 0, 0, 0, 0, byte(len(reference))}
	said = append(append(said, reference...), 0, byte(len(payload)), 0, 0, 0)
	return hex.EncodeToString(append(said, payload...))
}

// Python cancels the loop that reads at a stop: an old subscription whose removal the stop cut has not failed to be removed.
func TestAResetCutByTheStopSaysNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saxoAPI := &desk{}
		s, log := streaming(t, Options{Client: saxoAPI, Positions: func(context.Context, []saxo.Position) error { return nil }},
			connection{Opens: "yes", Then: []event{{1000, "frame", messageOf("_resetsubscriptions", "{}")}}})
		var once sync.Once
		saxoAPI.does = func(ctx context.Context, asked string) error {
			cut := false
			if strings.HasPrefix(asked, "unsubscribe") {
				once.Do(func() { cut = true })
			}
			if !cut {
				return nil
			}
			<-ctx.Done()
			return ctx.Err()
		}
		over := running(t, s)
		time.Sleep(5 * time.Second)
		s.Stop(t.Context())
		over()
		if strings.Contains(log.String(), "Failed to delete old subscription") {
			t.Error(log)
		}
	})
}
