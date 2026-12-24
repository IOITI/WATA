package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
)

// webServer answers the signals as it is told to, one answer after the other, the last one for good.
type webServer struct {
	answers []any // an *ask.Answer or an error
	tokens  []string
	asked   []ask.Request
	at      []time.Duration // since the first one
	first   time.Time
}

func (w *webServer) do(_ context.Context, request ask.Request) (*ask.Answer, error) {
	if w.first.IsZero() {
		w.first = time.Now()
	}
	w.asked, w.at = append(w.asked, request), append(w.at, time.Since(w.first))
	next := w.answers[0]
	if len(w.answers) > 1 {
		w.answers = w.answers[1:]
	}
	if err, is := next.(error); is {
		return nil, err
	}
	return next.(*ask.Answer), nil
}

func (w *webServer) token(context.Context) (string, error) {
	if len(w.tokens) == 0 {
		return "", errors.New("PostgresError")
	}
	token := w.tokens[0]
	w.tokens = w.tokens[1:]
	return token, nil
}

func (w *webServer) paths() (paths []string) {
	for _, request := range w.asked {
		paths = append(paths, strings.TrimPrefix(request.URL, "http://web.test"))
	}
	return paths
}

func handedTo(w *webServer) *sender {
	return &sender{address: "http://web.test", ask: w.do, read: w.token, log: slog.New(slog.DiscardHandler)}
}

func said(status int, body string) *ask.Answer {
	return &ask.Answer{Status: status, Body: []byte(body)}
}

const signalID = "5e1f2a3b-0000-4000-8000-000000000001"

var (
	taken       = said(200, `{"status": "success", "signal_uuid": "`+signalID+`"}`)
	noServer    = &ask.Unanswered{Kind: "ConnectError", Words: "All connection attempts failed"}
	brokenOff   = &ask.Unanswered{Kind: "RemoteProtocolError", Words: "Server disconnected without sending a response."}
	tookTooLong = &ask.Unanswered{Kind: "ReadTimeout"}
)

func TestASignalIsPostedWithTheTokenAndItsKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := &webServer{answers: []any{taken}, tokens: []string{"secret"}}
		body := pyjson.Obj("action", "long")
		became := handedTo(server).send(t.Context(), body, "rule:7", time.Minute)
		if !became.taken || *became.status != 200 || became.uuid != signalID || became.attempts != 1 {
			t.Errorf("%+v", became)
		}
		posted := server.asked[0]
		want := map[string]string{"Authorization": "Bearer secret", "X-WATA-Signal-Key": "rule:7"}
		if posted.Method != "POST" || posted.URL != "http://web.test/internal/signal" || posted.JSON != body || !reflect.DeepEqual(posted.Headers, want) {
			t.Errorf("%+v", posted)
		}
	})
}

// Without an answer nobody knows whether the signal was taken. Its key settles it: it is the same each time.
func TestASignalWithoutAnAnswerIsSentAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := &webServer{answers: []any{noServer, &ask.Unanswered{Kind: "ReadError"}, brokenOff, taken}, tokens: []string{"secret"}}
		became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", time.Minute)
		if !became.taken || became.attempts != 4 {
			t.Errorf("%+v", became)
		}
		if want := []time.Duration{0, 250 * time.Millisecond, time.Second, 2500 * time.Millisecond}; !reflect.DeepEqual(server.at, want) {
			t.Errorf("sent after %v, not %v", server.at, want)
		}
		for _, posted := range server.asked {
			if posted.Headers["X-WATA-Signal-Key"] != "rule:7" || posted.Headers["Authorization"] != "Bearer secret" {
				t.Errorf("%v", posted.Headers)
			}
		}
	})
}

func TestASignalIsSentAgainAsLongAsItMayBeSent(t *testing.T) {
	for patience, attempts := range map[time.Duration]int{
		-time.Second: 1, 249 * time.Millisecond: 1, 250 * time.Millisecond: 2, 1200 * time.Millisecond: 3, time.Minute: 5,
	} {
		synctest.Test(t, func(t *testing.T) {
			server := &webServer{answers: []any{noServer}, tokens: []string{"secret"}}
			became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", patience)
			if became.taken || became.attempts != attempts || became.why != "ConnectError: All connection attempts failed" {
				t.Errorf("%v: %+v, not %d attempts", patience, became, attempts)
			}
		})
	}
}

// The web server may have taken a signal that it answers badly or late: it is not sent again.
func TestAnAnswerIsFinal(t *testing.T) {
	for _, one := range []struct {
		answer any
		why    string
	}{
		{said(503, "unavailable"), "unavailable"},
		{said(400, strings.Repeat("é", 400)), strings.Repeat("é", 300)},
		{tookTooLong, "ReadTimeout"},
		{&ask.Unanswered{Kind: "ConnectTimeout"}, "ConnectTimeout"},
	} {
		server := &webServer{answers: []any{one.answer, taken}, tokens: []string{"secret"}}
		became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", time.Minute)
		if became.taken || became.attempts != 1 || became.why != one.why || len(server.asked) != 1 {
			t.Errorf("%+v, not %s", became, one.why)
		}
	}
}

// A refused signal was not stored. The token may have been rotated: it is read again, once.
func TestARefusedTokenIsReadAgainOnce(t *testing.T) {
	server := &webServer{answers: []any{said(401, ""), taken}, tokens: []string{"old", "new"}}
	hand := handedTo(server)
	if became := hand.send(t.Context(), pyjson.Obj(), "rule:7", time.Minute); !became.taken || became.attempts != 2 {
		t.Errorf("%+v", became)
	}
	if first, then := server.asked[0].Headers["Authorization"], server.asked[1].Headers["Authorization"]; first != "Bearer old" || then != "Bearer new" {
		t.Errorf("%s, then %s", first, then)
	}
	server = &webServer{answers: []any{said(401, "")}, tokens: []string{"old", "new", "never read"}}
	became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", time.Minute)
	if became.taken || became.attempts != 2 || became.why != "The web server refused the token" || *became.status != 401 {
		t.Errorf("%+v", became)
	}
}

func TestNothingIsSentWithoutAToken(t *testing.T) {
	server := &webServer{answers: []any{taken}}
	became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", time.Minute)
	if became.taken || became.attempts != 1 || became.why != "The web server's token could not be read: PostgresError" || len(server.asked) != 0 {
		t.Errorf("%+v", became)
	}
	// Nor once the one held was refused.
	synctest.Test(t, func(t *testing.T) {
		server := &webServer{answers: []any{noServer, said(401, ""), taken}, tokens: []string{"old"}}
		became := handedTo(server).send(t.Context(), pyjson.Obj(), "rule:7", time.Minute)
		if became.taken || became.attempts != 2 || became.why != "The web server's token could not be read: PostgresError" || len(server.asked) != 2 {
			t.Errorf("%+v", became)
		}
	})
}

func TestTheTokenIsReadAheadAndHeld(t *testing.T) {
	server := &webServer{}
	hand := handedTo(server)
	if err := hand.prepare(t.Context()); err == nil || err.Error() != "The web server's token could not be read: PostgresError" {
		t.Error(err)
	}
	server.tokens = []string{"secret", "never read"}
	for range 3 {
		if err := hand.prepare(t.Context()); err != nil {
			t.Error(err)
		}
	}
	if hand.token != "secret" || len(server.tokens) != 1 {
		t.Errorf("%q, %q left", hand.token, server.tokens)
	}
}

func TestARehearsalTakesTheWayOfASignalAndCostsNothing(t *testing.T) {
	server := &webServer{answers: []any{noServer}, tokens: []string{"secret", "new"}}
	hand := handedTo(server)
	hand.warm(t.Context(), pyjson.Obj()) // the token is not read for it
	if len(server.asked) != 0 {
		t.Error("rehearsed without a token")
	}
	_ = hand.prepare(t.Context())
	for _, answer := range []any{said(200, ""), noServer, tookTooLong, said(500, "")} {
		server.answers = []any{answer}
		hand.warm(t.Context(), pyjson.Obj("action", "daily_stats"))
	}
	if got := fmt.Sprint(server.paths()); got != "[/internal/warm /internal/warm /internal/warm /internal/warm]" {
		t.Error("each once, whatever the answer: ", got)
	}
	if first := server.asked[0]; first.Headers["X-WATA-Signal-Key"] != "" || first.Within != time.Second {
		t.Errorf("%+v", first)
	}
	// Refused, the token is read again before a signal needs it.
	server.answers = []any{said(401, "")}
	hand.warm(t.Context(), pyjson.Obj())
	if hand.token != "" {
		t.Error("the refused token is held")
	}
	if keepConnection <= 2*rehearseEvery {
		t.Error("the connection of a rehearsal is closed before the next one")
	}
}
