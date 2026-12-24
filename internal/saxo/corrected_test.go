package saxo

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pynum"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

var turbos = Market{Buy, pynum.Whole(25), 211, "MiniFuture"}

// An order said to have failed though Saxo took it has no row: nobody manages its position.
func TestAnOrderSaxoTookIsNeverSaidToHaveFailed(t *testing.T) {
	const taken = `{"OrderId": "5001"}`
	for name, is := range map[string]struct {
		answers []scripted
		says    string
	}{
		"created":                             {[]scripted{{Status: 201, Body: taken}}, ""},
		"accepted":                            {[]scripted{{Status: 202, Body: taken}}, ""},
		"a limit that cannot be read":         {[]scripted{{Status: 200, Body: taken, Headers: map[string]string{"X-RateLimit-Session-Remaining": "many"}}}, "literal for int() with base 10: 'many'"},
		"a reset that cannot be read":         {[]scripted{{Status: 200, Body: taken, Headers: map[string]string{"X-RateLimit-Session-Reset": "2 s"}}}, "literal for int() with base 10: '2 s'"},
		"a limit unreadable, then taken":      {[]scripted{{Status: 429, Headers: map[string]string{"X-RateLimit-Session-Reset": "soon"}}, {Status: 200, Body: taken}}, "'soon'"},
		"a limit unreadable once asked again": {[]scripted{{Status: 429}, {Status: 201, Body: taken, Headers: map[string]string{"X-RateLimit-Session-Remaining": "?"}}}, "'?'"},
	} {
		synctest.Test(t, func(t *testing.T) {
			saxo := &gateway{begun: time.Now(), script: is.answers}
			defer saxo.close()
			log, said := newLines()
			c := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log})
			answer, err := c.Place(t.Context(), "id-1", turbos.Order(ours))
			if err != nil || OrderID(answer) != "5001" {
				t.Errorf("%s: %v, %v", name, answer, err)
			}
			if lines := strings.Join(said(), "\n"); strings.Contains(lines, "limit of the minute cannot be read") != (is.says != "") || !strings.Contains(lines, is.says) {
				t.Errorf("%s: %s", name, lines)
			}
			if _, err := c.Accounts(t.Context()); err == nil {
				t.Error("nothing was left to answer")
			}
		})
	}
	synctest.Test(t, func(t *testing.T) { // which is no answer of Saxo's
		saxo := &gateway{begun: time.Now(), script: []scripted{{Status: 302, Body: taken}}}
		defer saxo.close()
		log, _ := newLines()
		if answer, err := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log}).Place(t.Context(), "id-1", turbos.Order(ours)); err == nil {
			t.Errorf("sent elsewhere, it gives %v", answer)
		}
	})
}

// What an answer does not say of the minute's limit is not what the one before said: a sale would wait two minutes for it.
func TestAResetThatIsNotSaidIsNotTheOneSaidBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &limiter{turn: make(turn, 1), log: slog.New(slog.DiscardHandler)}
		for _, headers := range []http.Header{
			{"X-Ratelimit-Session-Remaining": {"40"}, "X-Ratelimit-Session-Reset": {"119"}}, {"X-Ratelimit-Session-Remaining": {"1"}},
		} {
			l.note(t.Context(), headers)
		}
		begun := time.Now()
		if err := l.wait(t.Context()); err != nil || time.Since(begun) != time.Second {
			t.Errorf("%v was waited (%v)", time.Since(begun), err)
		}
	})
}

// wary is a login that gives another token once it is told that Saxo refused one, when it has another.
type wary struct {
	mu       sync.Mutex
	tokens   []string
	told     []string
	renewing time.Duration
}

func (w *wary) Token(context.Context) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.tokens[0], nil
}

func (w *wary) Distrust(token string) {
	time.Sleep(w.renewing)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.told = append(w.told, token); token == w.tokens[0] && len(w.tokens) > 1 {
		w.tokens = w.tokens[1:]
	}
}

func TestARequestRefusedForItsTokenLeavesOnceMoreWithAnother(t *testing.T) {
	no, yes := scripted{Status: 401, Body: `{"Message": "expired"}`}, scripted{Status: 200, Body: `{"OrderId": "5001"}`}
	for name, is := range map[string]struct {
		tokens  []string
		answers []scripted
		heard   []string
	}{
		"another is there":             {[]string{"first", "second"}, []scripted{no, yes}, []string{"first", "second"}},
		"there is no other":            {[]string{"first"}, []scripted{no, yes}, []string{"first"}},
		"the other is refused as well": {[]string{"first", "second", "third"}, []scripted{no, no, yes}, []string{"first", "second"}},
	} {
		synctest.Test(t, func(t *testing.T) {
			saxo := &gateway{begun: time.Now(), script: is.answers}
			defer saxo.close()
			login := &wary{tokens: is.tokens}
			log, said := newLines()
			c := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: login, Log: log})
			answer, err := c.Place(t.Context(), "id-1", turbos.Order(ours))
			if (err == nil) != (name == "another is there") || err == nil && OrderID(answer) != "5001" || err != nil && Kind(err) != KindLoginRefused {
				t.Errorf("%s: %v, %v", name, answer, err)
			}
			requests, _ := saxo.told()
			heard := []string{}
			for i, one := range requests {
				heard = append(heard, one.Request[strings.Index(one.Request, "Bearer ")+7:][:len(is.heard[i])])
				if one.ID != "id-1" {
					t.Errorf("%s: request %d is %s", name, i, one.ID)
				}
			}
			if !slices.Equal(heard, is.heard) || login.told[0] != "first" {
				t.Errorf("%s: it left with %v, and the login was told of %v", name, heard, login.told)
			}
			if lines := strings.Join(said(), "\n"); strings.Count(lines, "Code=UNKNOWN") > 0 && strings.Contains(lines, "Bearer") {
				t.Error(lines)
			}
		})
	}
}

// Those that were on their way together are all sent again, with the one token the login gave in its place.
func TestRequestsRefusedTogetherAreSentAgainWithOneToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		no, yes := scripted{Status: 401, Takes: 100}, scripted{Status: 200, Body: `{"Data": []}`}
		saxo := &gateway{begun: time.Now(), script: []scripted{no, no, no, no, yes, yes, yes, yes}}
		defer saxo.close()
		login := &wary{tokens: []string{"first", "second", "third"}, renewing: 50 * time.Millisecond}
		log, _ := newLines()
		c := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: login, Log: log})
		var asking sync.WaitGroup
		for range 4 {
			asking.Go(func() {
				if _, err := c.Positions(t.Context(), ours); err != nil {
					t.Error(err)
				}
			})
		}
		asking.Wait()
		requests, _ := saxo.told()
		second := slices.DeleteFunc(requests, func(one heard) bool { return !strings.Contains(one.Request, "Bearer second") })
		if len(second) != 4 || slices.Contains(login.told, "second") {
			t.Errorf("%d left with the second token, and the login was told of %v", len(second), login.told)
		}
	})
}
