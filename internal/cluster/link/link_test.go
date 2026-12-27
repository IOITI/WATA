package link

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func key(t *testing.T) Key {
	t.Helper()
	k, err := KeyIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestAServerKeepsItsKey(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "cluster")
	first, err := KeyIn(folder)
	if err != nil {
		t.Fatal(err)
	}
	again, err := KeyIn(folder)
	if err != nil || again.Print() != first.Print() || len(first.Print()) != 64 {
		t.Errorf("%s, %s, %v", first.Print(), again.Print(), err)
	}
	for path, mode := range map[string]os.FileMode{folder: 0o700, filepath.Join(folder, keyFile): 0o600} {
		if at, err := os.Stat(path); err != nil || at.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", path, at.Mode(), err)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, keyFile), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := KeyIn(folder); err == nil {
		t.Error("a file that holds no key is one")
	}
}

type setting struct {
	port     *Port
	own      Key
	friend   Key
	inviting atomic.Bool
	removed  atomic.Bool
}

func set(t *testing.T) *setting {
	t.Helper()
	s := &setting{own: key(t), friend: key(t)}
	port, err := Open(t.Context(), "127.0.0.1:0", s.own, Rules{
		Known:    func(k string) (string, bool) { return "srv2", k == s.friend.Print() && !s.removed.Load() },
		Inviting: s.inviting.Load,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.port = port
	t.Cleanup(func() { _ = port.Close() })
	who := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s", From(r.Context()).Name, From(r.Context()).Key[:8])
	})
	go func() { _ = port.Serve(Calls, who) }()
	go func() { _ = port.Serve(Join, who) }()
	return s
}

func (s *setting) ask(t *testing.T, as Key, key string, what Protocol) (string, error) {
	t.Helper()
	ctx, end := context.WithTimeout(t.Context(), 5*time.Second)
	defer end()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://wata/", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := Client(as, s.port.Address(), key, what)
	defer client.CloseIdleConnections()
	answer, err := client.Do(r)
	if err != nil {
		return "", err
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	return string(text), err
}

func TestAServerIsKnownByItsKey(t *testing.T) {
	s := set(t)
	if said, err := s.ask(t, s.friend, s.own.Print(), Calls); err != nil || said != "srv2 "+s.friend.Print()[:8] {
		t.Errorf("%q, %v", said, err)
	}
	if _, err := s.ask(t, s.friend, key(t).Print(), Calls); !errors.Is(err, ErrNotIt) {
		t.Errorf("a server that has not the key it is known by is talked to: %v", err)
	}
	stranger := key(t)
	for _, what := range protocols {
		if said, err := s.ask(t, stranger, s.own.Print(), what); err == nil {
			t.Errorf("a stranger is answered on %s: %q", what, said)
		}
	}
	s.inviting.Store(true)
	if said, err := s.ask(t, stranger, s.own.Print(), Join); err != nil || said != " "+stranger.Print()[:8] {
		t.Errorf("%q, %v", said, err)
	}
	for _, what := range []Protocol{Calls, Votes, Copy, Pages} {
		if said, err := s.ask(t, stranger, s.own.Print(), what); err == nil {
			t.Errorf("an invitation opens %s to a stranger: %q", what, said)
		}
	}
}

func TestAServerThatIsRemovedIsCutOffAtOnce(t *testing.T) {
	s := set(t)
	c, err := Dial(t.Context(), s.friend, s.port.Address(), s.own.Print(), Votes)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	other, err := s.port.On(Votes).Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	s.removed.Store(true)
	s.port.Drop(func(k string) bool { return k == s.friend.Print() })
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if _, err := s.ask(t, s.friend, s.own.Print(), Calls); err == nil {
		t.Error("it is still answered")
	}
}

func TestAnythingButTheNewestTLSIsRefused(t *testing.T) {
	s := set(t)
	for what, settings := range map[string]*tls.Config{
		"no key":       {MinVersion: tls.VersionTLS13, NextProtos: []string{string(Calls)}},
		"an older TLS": {MaxVersion: tls.VersionTLS12, NextProtos: []string{string(Calls)}, Certificates: []tls.Certificate{s.friend.certificate}},
		"no protocol":  {MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{s.friend.certificate}},
	} {
		settings.InsecureSkipVerify = true
		raw, err := new(net.Dialer).DialContext(t.Context(), "tcp", s.port.Address())
		if err != nil {
			t.Fatal(err)
		}
		c := tls.Client(raw, settings)
		_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
		if err == nil {
			_, err = c.Read(make([]byte, 1))
		}
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s: %v", what, err)
		}
		_ = raw.Close()
	}
}

func TestStrangersThatSayNothingDoNotHoldThePort(t *testing.T) {
	s := set(t)
	for range mostUnknown + 5 {
		raw, err := new(net.Dialer).DialContext(t.Context(), "tcp", s.port.Address())
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
	}
	began := time.Now()
	if said, err := s.ask(t, s.friend, s.own.Print(), Calls); !strings.HasPrefix(said, "srv2") || time.Since(began) > handshakeWithin/2 {
		t.Errorf("a server of the cluster is answered %q after %s: %v", said, time.Since(began), err)
	}
}

// While an invitation is open, anybody may ask to come in. Those who do hold neither memory nor files for long.
func TestStrangersThatAskToComeInAreFew(t *testing.T) {
	s := set(t)
	s.inviting.Store(true)
	var open []net.Conn
	for range 3 * mostJoining {
		c, err := Dial(t.Context(), key(t), s.port.Address(), s.own.Print(), Join)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		open = append(open, c)
	}
	closed := 0
	for _, c := range open {
		_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		if _, err := c.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
			closed++
		}
	}
	if closed != len(open)-mostJoining {
		t.Errorf("%d of %d were closed", closed, len(open))
	}
	if said, err := s.ask(t, s.friend, s.own.Print(), Calls); err != nil {
		t.Errorf("%q, %v", said, err)
	}
}

// One that was left behind, then removed, is told so when it asks. Nothing else is open to it.
func TestAServerThatWasLeftBehindMayAskAlone(t *testing.T) {
	left, own := key(t), key(t)
	port, err := Open(t.Context(), "127.0.0.1:0", own, Rules{Known: func(k string) (string, bool) { return "", k == left.Print() }, Inviting: func() bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	defer port.Close()
	go func() {
		_ = port.Serve(Calls, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "[%s]", From(r.Context()).Name) }))
	}()
	s := &setting{port: port, own: own}
	if said, err := s.ask(t, left, own.Print(), Calls); err != nil || said != "[]" {
		t.Errorf("%q, %v", said, err)
	}
	for _, what := range protocols[1:] {
		c, err := Dial(t.Context(), left, port.Address(), own.Print(), what)
		if err == nil { // the other end's refusal comes with what is read first
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, err = c.Read(make([]byte, 1))
			_ = c.Close()
		}
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s is open to it: %v", what, err)
		}
	}
}
