package saxo

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pynum"
)

var errElsewhere = errors.New("srv2 leads, not this server (srv1).")

// leading is a client of a server that leads until a moment of the test's.
func (g *gateway) leading(until time.Duration, asked *atomic.Int64) *Client {
	return g.over(Options{Environment: Environment{Name: "live", API: "http://saxo/"}, Tokens: always("t"), Log: slog.New(slog.DiscardHandler), Leads: func() error {
		asked.Add(1)
		if time.Since(g.begun) >= until {
			return errElsewhere
		}
		return nil
	}})
}

// An order may wait long before it leaves: for its turn, for a limit of Saxo's to be reset, for a connection. Whether this
// server leads is asked after all of it.
func TestAnOrderDoesNotLeaveOnceItsServerLeadsNoMore(t *testing.T) {
	order := Market{Buy, pynum.Whole(25), 211, "MiniFuture"}.Order(ours)
	taken := scripted{Status: 201, Body: `{"OrderId": "77"}`}
	limited := scripted{Status: 429, Headers: map[string]string{"X-RateLimit-SessionOrders-Reset": "9"}}
	for name, c := range map[string]struct {
		script  []scripted
		until   time.Duration
		dialled time.Duration
		orders  int // sent one after the other
		heard   int
		asked   int64
	}{
		"while it leads":                    {[]scripted{taken, taken}, time.Hour, 0, 2, 2, 2},
		"lost before the first":             {nil, 0, 0, 1, 0, 1},
		"lost while the second has to wait": {[]scripted{taken, taken}, 500 * time.Millisecond, 0, 2, 1, 2},
		"lost while Saxo's limit is reset":  {[]scripted{limited, taken}, 5 * time.Second, 0, 1, 1, 2},
		"lost while a connection is made":   {[]scripted{taken}, 5 * time.Second, 8 * time.Second, 1, 0, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			g, asked := &gateway{begun: time.Now(), script: c.script}, &atomic.Int64{}
			defer g.close()
			client := g.leading(c.until, asked)
			defer client.Close()
			client.wire.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				time.Sleep(c.dialled)
				return g.dial(ctx, network, address)
			}
			var err error
			for range c.orders {
				if _, err = client.Place(t.Context(), RequestID(), order); err != nil {
					break
				}
			}
			requests, _ := g.told()
			if len(requests) != c.heard || asked.Load() != c.asked {
				t.Errorf("%s: Saxo heard %d orders, and it was asked %d times", name, len(requests), asked.Load())
			}
			if c.until == time.Hour {
				if err != nil {
					t.Errorf("%s: %v", name, err)
				}
				return
			}
			unsent := (*NotSent)(nil)
			if !errors.As(err, &unsent) || !errors.Is(err, errElsewhere) || Kind(err) != KindNotSent ||
				err.Error() != "The order was not sent. srv2 leads, not this server (srv1)." {
				t.Errorf("%s: %s: %v", name, Kind(err), err)
			}
			if OrderRefused(order, err) != err { //nolint:errorlint // the error itself
				t.Errorf("%s: it is told as a refusal of Saxo's", name)
			}
			// What is no order goes on, and on the connection that is there: nothing was left half done on it.
			before, connections := g.told()
			g.answers(scripted{Status: 200, Body: `{"Data": []}`})
			if _, err := client.Positions(t.Context(), ours); err != nil {
				t.Errorf("%s: the positions cannot be read any more: %v", name, err)
			}
			after, now := g.told()
			if len(after) != len(before)+1 || connections > 0 && c.script == nil && now != connections {
				t.Errorf("%s: %d requests on %d connections, after %d on %d", name, len(after), now, len(before), connections)
			}
		})
	}
}

// A cancellation and a sale are orders too: another server may be selling the same position.
func TestEachKindOfOrderAsksWhetherItsServerLeads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, asked := &gateway{begun: time.Now()}, &atomic.Int64{}
		defer g.close()
		client := g.leading(0, asked)
		defer client.Close()
		for i, call := range []string{"market", "sale", "stop", "cancel"} {
			said, err := calls[call](t.Context(), client, RequestID())
			if asked.Load() != int64(i+1) || err == nil && !strings.HasPrefix(said, KindNotSent) {
				t.Errorf("%s: %q, %v", call, said, err)
			}
		}
		if heard, _ := g.told(); len(heard) != 0 {
			t.Errorf("Saxo heard %v", heard)
		}
	})
}

// The system goes on for minutes with what a program that has ended left on its connections. Where another server may trade
// meanwhile, it is told to drop it: the other end then hears the connection cut, and no end.
func TestWhatAProgramLeavesBehindIsDroppedWhereAnotherServerMayTrade(t *testing.T) {
	for name, c := range map[string]struct {
		leads func() error
		ends  error
	}{"alone": {nil, io.EOF}, "one of several": {func() error { return nil }, syscall.ECONNRESET}} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		ended := make(chan error, 1)
		go func() {
			connection, err := listener.Accept()
			if err != nil {
				ended <- err
				return
			}
			defer connection.Close()
			reader := bufio.NewReader(connection)
			if _, err := http.ReadRequest(reader); err != nil {
				ended <- err
				return
			}
			_, _ = io.WriteString(connection, "HTTP/1.1 200 OK\r\nContent-Length: 12\r\n\r\n{\"Data\": []}")
			_, err = reader.ReadByte()
			ended <- err
		}()
		here := Environment{Name: "simulation", API: "http://" + listener.Addr().String() + "/"}
		client := NewClient(Options{Environment: here, Tokens: always("t"), Log: slog.New(slog.DiscardHandler), Leads: c.leads})
		if _, err := client.Positions(t.Context(), ours); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		client.Close()
		if err := <-ended; !errors.Is(err, c.ends) {
			t.Errorf("%s: the other end hears %v, not %v", name, err, c.ends)
		}
	}
}
