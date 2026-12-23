package stream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/IOITI/wata/internal/saxo"
)

var somewhere = saxo.Environment{Stream: "http://saxo/"}

// opened opens a connection to a server that takes the request and answers as it is told to.
func opened(t *testing.T, serve func(wire net.Conn, request *http.Request)) (*Conn, error) {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() {
		_ = ours.Close()
		_ = theirs.Close()
	})
	go func() {
		if request, err := http.ReadRequest(bufio.NewReader(theirs)); err == nil {
			serve(theirs, request)
		}
	}()
	through := func(context.Context, string, string) (net.Conn, error) { return ours, nil }
	return dial(t.Context(), through, somewhere, "a token", "ctx-1", nil)
}

// welcome opens the WebSocket a request asks for.
func welcome(wire io.Writer, request *http.Request) {
	_, _ = io.WriteString(wire, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+
		accepted(request.Header.Get("Sec-WebSocket-Key"))+"\r\n\r\n")
}

func TestTheRequestThatOpensAStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := (*http.Request)(nil)
		conn, err := opened(t, func(wire net.Conn, request *http.Request) {
			asked = request
			welcome(wire, request)
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked.Method != "GET" || asked.Proto != "HTTP/1.1" || asked.Host != "saxo" ||
			asked.RequestURI != "/oapi/streaming/ws/connect?authorization=BEARER+a+token&contextId=ctx-1" {
			t.Error(asked.Method, asked.Proto, asked.Host, asked.RequestURI)
		}
		if key := asked.Header.Get("Sec-WebSocket-Key"); len(key) != 24 {
			t.Error("its key is", key)
		}
		asked.Header.Del("Sec-WebSocket-Key")
		want := http.Header{
			"User-Agent": {"Python/3.14 websockets/16.1.1"}, "Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"},
		}
		if len(asked.Header) != len(want) {
			t.Error(asked.Header)
		}
		for name := range want {
			if asked.Header.Get(name) != want.Get(name) {
				t.Errorf("%s: %q, not %q", name, asked.Header.Get(name), want.Get(name))
			}
		}
		if !conn.Open() {
			t.Error("it is not open")
		}
	})
}

func TestAConnectionThatDoesNotOpenSaysWhy(t *testing.T) {
	answers := func(text string) func(net.Conn, *http.Request) {
		return func(wire net.Conn, _ *http.Request) {
			_, _ = io.WriteString(wire, text)
			_ = wire.Close()
		}
	}
	for _, one := range []struct {
		what  string
		serve func(net.Conn, *http.Request)
		says  string // what Python said, but for the last three, which are the library's own words
	}{
		{"refused by Saxo", answers("HTTP/1.1 401 Unauthorized\r\nContent-Length: 0\r\n\r\n"), "server rejected WebSocket connection: HTTP 401"},
		{"answered as a page is", answers("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi"), "server rejected WebSocket connection: HTTP 200"},
		{"closed", answers(""), "did not receive a valid HTTP response"},
		{"half a head", answers("HTTP/1.1 101 Switching"), "did not receive a valid HTTP response"},
		{"no HTTP", answers("hello\r\n\r\n"), "did not receive a valid HTTP response"},
		{"silent", func(net.Conn, *http.Request) {}, "timed out during opening handshake"},
		{"no upgrade", answers("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\n\r\n"), `WebSocket protocol violation: Upgrade header "" does not contain websocket`},
		{"not upgraded", answers("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n"), `WebSocket protocol violation: Connection header "" does not contain Upgrade`},
		{"another's answer", answers("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: abc\r\n\r\n"), `WebSocket protocol violation: invalid Sec-WebSocket-Accept "abc", key "`},
	} {
		t.Run(one.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				_, err := opened(t, one.serve)
				if err == nil || !strings.HasPrefix(err.Error(), one.says) || strings.HasSuffix(one.says, "response") && err.Error() != one.says {
					t.Errorf("%v, not %s", err, one.says)
				}
				if took := time.Since(began); took > openWithin || one.what == "silent" && took != openWithin {
					t.Error("it took", took)
				}
			})
		})
	}
}

func TestANetworkThatDoesNotLeadToSaxoIsSaidAsTheSystemSaysIt(t *testing.T) {
	refused := syscall.ECONNREFUSED
	for _, one := range []struct {
		why  error
		says string
	}{
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", refused)}, "[Errno " + errno(refused) + "] Connection refused"},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "saxo", IsNotFound: true}}, "[Errno -2] Name or service not known"},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", Name: "saxo", IsTemporary: true}}, "[Errno -3] Temporary failure in name resolution"},
		{&net.OpError{Op: "dial", Err: errors.New("no route")}, "no route"},
	} {
		_, err := dial(t.Context(), func(context.Context, string, string) (net.Conn, error) { return nil, one.why }, somewhere, "a token", "ctx-1", nil)
		if err == nil || err.Error() != one.says {
			t.Errorf("%v, not %s", err, one.says)
		}
	}
}

func errno(of syscall.Errno) string { return map[syscall.Errno]string{61: "61", 111: "111"}[of] }

func TestAServerNobodyVouchesForIsNotTrusted(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	_, err := Dial(t.Context(), saxo.Environment{Stream: server.URL + "/"}, "a token", "ctx-1", nil)
	if err == nil || !strings.HasPrefix(err.Error(), "tls: failed to verify certificate: ") || strings.Contains(err.Error(), "token") {
		t.Error(err)
	}
}

func TestAConnectionOverTheNetwork(t *testing.T) {
	asked := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.RequestURI
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		_ = socket.Write(r.Context(), websocket.MessageBinary, []byte("one"))
		_ = socket.Close(4001, "Token expired")
	}))
	defer server.Close()
	last := uint64(1<<64 - 1)
	conn, err := Dial(t.Context(), saxo.Environment{Stream: server.URL + "/sim/"}, "a+b/c==", "ctx 1", &last)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-asked; got != "/sim/oapi/streaming/ws/connect?authorization=BEARER+a%2Bb%2Fc%3D%3D&contextId=ctx+1&messageid=18446744073709551615" {
		t.Error(got)
	}
	if one, err := conn.Next(t.Context()); err != nil || string(one.Data) != "one" || one.Text {
		t.Error(one, err)
	}
	_, err = conn.Next(t.Context())
	if closed := (*Closed)(nil); !errors.As(err, &closed) || *closed != (Closed{4001, "Token expired"}) || closed.Ordinary() || conn.Open() {
		t.Error(err)
	}
	if end := conn.Close(); *end != (Closed{4001, "Token expired"}) {
		t.Error("closed again, it ended as", end)
	}
}

// A service that takes nothing leaves what comes in the connection, and so Saxo's signs of life: the connection is given up.
func TestAConnectionNobodyReadsIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, err := opened(t, func(wire net.Conn, request *http.Request) {
			go func() { _, _ = io.Copy(io.Discard, wire) }()
			welcome(wire, request)
			for range 40 {
				if _, err := io.WriteString(wire, frame(binaryF, []byte("one"), true)); err != nil {
					return
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(pingEvery + pongWithin - time.Second)
		if !conn.Open() {
			t.Error("it is lost too soon")
		}
		time.Sleep(time.Minute)
		if conn.Open() {
			t.Error("it is open still")
		}
		n := 0
		for {
			_, err := conn.Next(t.Context())
			if closed := (*Closed)(nil); errors.As(err, &closed) {
				if *closed != (Closed{Code: lost}) || closed.Error() != "WebSocket closed: code=1006 reason=" {
					t.Error(closed)
				}
				break
			}
			n++
		}
		if n != readAhead {
			t.Errorf("%d frames were read ahead", n)
		}
	})
}

func TestAFrameHoldsFourMegabytesAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, err := opened(t, func(wire net.Conn, request *http.Request) {
			welcome(wire, request)
			_, _ = io.WriteString(wire, frame(binaryF, make([]byte, largestFrame), true))
			_, _ = io.WriteString(wire, frame(binaryF, make([]byte, largestFrame+1), true))
		})
		if err != nil {
			t.Fatal(err)
		}
		if one, err := conn.Next(t.Context()); err != nil || len(one.Data) != 4_194_304 {
			t.Error(len(one.Data), err)
		}
		_, err = conn.Next(t.Context())
		if closed := (*Closed)(nil); !errors.As(err, &closed) || *closed != (Closed{Code: lost}) {
			t.Error(err)
		}
	})
}

func TestAWaitForAFrameEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, err := opened(t, func(wire net.Conn, request *http.Request) {
			welcome(wire, request)
			time.Sleep(3 * time.Second)
			_, _ = io.WriteString(wire, frame(binaryF, []byte("late"), true))
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := conn.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		if one, err := conn.Next(t.Context()); err != nil || string(one.Data) != "late" {
			t.Error("what came later is lost:", one, err)
		}
	})
}
