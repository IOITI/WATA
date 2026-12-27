package login

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

var errElsewhere = errors.New("srv2 leads, not this server (srv1).")

// Saxo takes a token to renew the login with once, and may end the login over a second use: where WATA has several servers,
// only the one that leads gives it, and is asked each time whether it still does.
func TestTheLoginIsRenewedByTheServerThatLeadsAlone(t *testing.T) {
	const lapsing = 19*time.Minute + 30*time.Second // the token of the requests is at its end, and not that of the renewals
	synctest.Test(t, func(t *testing.T) {
		l, asked := lives(t, lapsing, gives("1")), 0
		l.server.sure = func(context.Context) error { asked++; return nil }
		l.is(t, "while it leads", "access-1")
		if asked != 1 || len(l.saxo.asked) != 1 {
			t.Errorf("asked %d times, and Saxo %d", asked, len(l.saxo.asked))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, lapsing, gives("1"))
		l.server.sure = func(context.Context) error { return errElsewhere }
		if token, err := l.Token(t.Context()); token != "" || !errors.Is(err, errElsewhere) || len(l.saxo.asked) != 0 {
			t.Errorf("%q, %v, and Saxo was asked %d times", token, err, len(l.saxo.asked))
		}
		if l.Refused() != "" || !strings.Contains(strings.Join(l.said(), "\n"), "The login is not renewed: srv2 leads") {
			t.Errorf("it is said to be refused by Saxo (%q), or nothing is: %v", l.Refused(), l.said())
		}
		l.server.sure = nil
		l.is(t, "the token is good still", "access-1")
	})
	// Lost between a first request without an answer and the next.
	synctest.Test(t, func(t *testing.T) {
		l, asked := lives(t, lapsing, answer{Status: 503}, gives("1")), 0
		l.server.sure = func(context.Context) error {
			if asked++; asked > 1 {
				return errElsewhere
			}
			return nil
		}
		if _, err := l.Token(t.Context()); !errors.Is(err, errElsewhere) || len(l.saxo.asked) != 1 {
			t.Errorf("%v, and Saxo was asked %d times", err, len(l.saxo.asked))
		}
	})
}

func TestACodeIsLeftToTheServerThatLeads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := lives(t, 2*time.Hour, gives("code"))
		l.rows.code = &written{Code: "code-0"}
		l.server.sure = func(context.Context) error { return errElsewhere }
		if _, err := l.Token(t.Context()); !errors.Is(err, errElsewhere) || l.rows.code == nil || len(l.saxo.asked) != 0 {
			t.Errorf("%v, the code is %v, and Saxo was asked %d times", err, l.rows.code, len(l.saxo.asked))
		}
		l.server.sure = func(context.Context) error { return nil }
		l.is(t, "once it leads", "access-code")
	})
	// Lost once the code is in its hand, before anything of it leaves.
	synctest.Test(t, func(t *testing.T) {
		l, asked := lives(t, 2*time.Hour, gives("code")), 0
		l.rows.code = &written{Code: "code-0"}
		l.server.sure = func(context.Context) error {
			if asked++; asked > 1 {
				return errElsewhere
			}
			return nil
		}
		if _, err := l.Token(t.Context()); !errors.Is(err, errElsewhere) || l.rows.code == nil || len(l.saxo.asked) != 0 || l.rows.row.refusal != nil {
			t.Errorf("%v, the code is %v, Saxo was asked %d times, and is said to refuse: %v", err, l.rows.code, len(l.saxo.asked), l.rows.row.refusal)
		}
	})
}

// A code is good for one use and a few minutes: one that never reached Saxo is tried again, and Saxo is not said to refuse it.
func TestACodeThatDidNotReachSaxoIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, tried := lives(t, 2*time.Hour, gives("code")), 0
		l.rows.code = &written{Code: "code-0"}
		l.server.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			if tried++; tried > 2 {
				return l.saxo.dial(ctx, network, address)
			}
			return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
		}
		said := any(nil)
		go func() {
			time.Sleep(time.Second)
			l.rows.alone(func() { said = l.rows.row.refusal })
		}()
		l.is(t, "once Saxo is reached", "access-code")
		if want := "Saxo could not be reached with the code handed over (ConnectionError): it is tried again"; tried != 3 || said != want {
			t.Errorf("tried %d times, and %v is said", tried, said)
		}
	})
	synctest.Test(t, func(t *testing.T) { // one that did is of no use any more, whatever became of the answer
		l := lives(t, 2*time.Hour, answer{}, gives("code"))
		l.rows.code = &written{Code: "code-0"}
		if token, err := l.Token(t.Context()); err == nil || l.rows.code != nil || len(l.saxo.asked) != 1 {
			t.Errorf("it gives %q, and Saxo was asked %d times", token, len(l.saxo.asked))
		}
	})
}
