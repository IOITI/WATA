package capital

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// The tokens of the session are sent in the stream's first message: to nobody but Capital.com.
func TestTheTokensGoToCapitalAlone(t *testing.T) {
	const documented = "wss://api-streaming-capital.backend-capital.com/connect"
	for named, want := range map[string]string{
		"wss://api-streaming-capital.backend-capital.com/": documented,
		"wss://other.backend-capital.com:8443/a/":          "wss://other.backend-capital.com:8443/a/connect",
		"wss://another.example/":                           documented,
		"wss://backend-capital.com.example/":               documented,
		"wss://notbackend-capital.com/":                    documented,
		"wss://api.backend-capital.com@another.example/":   documented,
		"wss:":   documented,
		"wss://": documented,
	} {
		if got := streamOf(named); got != want {
			t.Errorf("for %s, the stream is at %s", named, got)
		}
	}
	from := []*http.Request{{URL: &url.URL{Scheme: "https", Host: "api-streaming-capital.backend-capital.com"}}}
	for to, followed := range map[string]bool{"demo.backend-capital.com": true, "127.0.0.1:4000": true, "another.example": false} {
		if err := securely(&http.Request{URL: &url.URL{Scheme: "https", Host: to}}, from); (err == nil) != followed {
			t.Errorf("sent on to %s: %v", to, err)
		}
	}
}

// The stream and the recorder both ask for a session as the feed starts: a second login one second after the first is one that
// Capital.com may refuse (429), as it did on 24 December 2026.
func TestThoseWhoWaitForALoginShareItsSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, logger := newBook()
		signedIn := loggingIn{Takes: 300, Status: 200, Headers: map[string]string{"CST": "cst-1", "X-SECURITY-TOKEN": "token-1"}, Answer: "{}"}
		capitalCom := &otherEnd{begun: time.Now(), logins: []loggingIn{signedIn, signedIn}}
		client := reaching(roundTrip(capitalCom.logsIn), logger)
		opened := make(chan *Session, 2)
		for range 2 {
			go func() {
				session, err := client.Session(t.Context())
				if err != nil {
					t.Error(err)
				}
				opened <- session
			}()
		}
		if first, second := <-opened, <-opened; first == nil || first != second || len(capitalCom.asked) != 1 {
			t.Errorf("%d logins for two who asked at once; the same session for both: %v", len(capitalCom.asked), first == second)
		}
		client.forget(client.open())
		if again, err := client.Session(t.Context()); err != nil || again == nil || len(capitalCom.asked) != 2 {
			t.Errorf("once its tokens are no longer taken: %d logins, %v", len(capitalCom.asked), err)
		}
	})
}

func TestAQuoteWhoseMomentIsNoNumberIsAQuote(t *testing.T) {
	for _, at := range []any{math.NaN(), math.Inf(1), math.Inf(-1), 1e300, "soon", nil} {
		quote, whole := readQuote(pyjson.Obj("epic", "US100", "bid", 25000.1, "ofr", 25001.9, "timestamp", at))
		if !whole || quote.Bid != 25000.1 || quote.Ask != 25001.9 || !quote.Quoted.IsZero() {
			t.Errorf("dated %v: %+v, %v", at, quote, whole)
		}
	}
	if quote, _ := readQuote(pyjson.Obj("epic", "US100", "bid", 1.0, "ofr", 2.0, "timestamp", 1.7e12)); quote.Quoted.UnixMilli() != 1_700_000_000_000 {
		t.Errorf("dated as it should be: %s", quote.Quoted)
	}
}

// A stream that was silent while its markets were closed, as it should be, is given its 90 seconds once they open.
func TestTheSilenceIsCountedFromTheOpeningOfTheMarkets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, logger := newBook()
		signedIn := loggingIn{Status: 200, Headers: map[string]string{"CST": "cst-1", "X-SECURITY-TOKEN": "token-1"}, Answer: "{}"}
		capitalCom := &otherEnd{begun: time.Now(), logins: []loggingIn{signedIn}, connections: []taking{{Opens: "yes", Answers: true}, {Opens: "yes", Answers: true}}}
		var open atomic.Bool
		stream := NewStream(reaching(roundTrip(capitalCom.logsIn), logger), []string{"US100"}, func(Quote) {}, open.Load)
		stream.http.Transport = roundTrip(capitalCom.opens)
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() { stream.Run(ctx); close(over) }()
		stands := func(when string, connections int) {
			t.Helper()
			if status := stream.Status(); status.Since.IsZero() || fmt.Sprint(status.Connections) != fmt.Sprint(connections) {
				t.Errorf("%s: %+v", when, status)
			}
		}
		time.Sleep(3 * longestSilence)
		open.Store(true)
		time.Sleep(longestSilence - 5*time.Second)
		stands("85 s after the opening", 1)
		time.Sleep(10 * time.Second)
		stands("95 s after it, and still silent", 2)
		stop()
		<-over
	})
}
