package stream

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/IOITI/wata/internal/saxo"
)

const (
	// openWithin is how long Saxo has to take a connection, whole.
	openWithin = 10 * time.Second
	// A connection says nothing when it is lost: it is asked for a sign of life so often, and given up when none comes in
	// time.
	pingEvery  = 20 * time.Second
	pongWithin = 20 * time.Second
	// largestFrame is the most a frame may hold.
	largestFrame = 4 << 20
	// readAhead is how many frames are read before anyone takes them. What comes after them waits in the connection, and so
	// does Saxo's sign of life: a service that takes nothing for long loses the connection.
	readAhead = 16
)

// lost is the code of a connection that ended without a word from Saxo.
const lost = 1006

// Closed is the end of a connection.
type Closed struct {
	Code   int // what Saxo closed it with (RFC 6455, 7.4), 1006 when it was lost without a word
	Reason string
}

func (c *Closed) Error() string {
	return fmt.Sprintf("WebSocket closed: code=%d reason=%s", c.Code, c.Reason)
}

// Ordinary says whether Saxo closed it as one that is done with is closed.
func (c *Closed) Ordinary() bool {
	switch websocket.StatusCode(c.Code) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway, websocket.StatusNoStatusRcvd:
		return true
	}
	return false
}

// Frame is what comes over a connection at once.
type Frame struct {
	Data []byte
	Text bool // it came as a text, which Saxo never sends
}

// Conn is an open connection to Saxo's stream. It reads by itself, so that it hears that Saxo is there while whoever takes
// its frames is busy with one.
type Conn struct {
	socket  *websocket.Conn
	frames  chan Frame
	leaving chan struct{} // closed once this side closes the connection: nothing that still comes is kept
	leave   sync.Once
	silent  atomic.Bool   // no sign of life came
	over    chan struct{} // closed once the connection is
	end     Closed        // how it ended, once it has
}

// dialer opens connections, as a net.Dialer does.
type dialer func(ctx context.Context, network, address string) (net.Conn, error)

// Dial opens the stream of a context, a name the caller gives, with the login's token. With last, the number of the last
// message read of this context, Saxo first says again what followed it.
func Dial(ctx context.Context, environment saxo.Environment, token, contextID string, last *uint64) (*Conn, error) {
	return dial(ctx, (&net.Dialer{}).DialContext, environment, token, contextID, last)
}

func dial(ctx context.Context, through dialer, environment saxo.Environment, token, contextID string, last *uint64) (*Conn, error) {
	address := environment.Stream + "oapi/streaming/ws/connect?authorization=" + url.QueryEscape("BEARER "+token) + "&contextId=" + url.QueryEscape(contextID)
	if last != nil {
		address += "&messageid=" + strconv.FormatUint(*last, 10)
	}
	http1 := &http.Protocols{}
	http1.SetHTTP1(true) // the only one a WebSocket opens over
	within, cancel := context.WithTimeout(ctx, openWithin)
	defer cancel()
	socket, response, err := websocket.Dial(within, address, &websocket.DialOptions{ //nolint:bodyclose // the library closes it
		// Straight to Saxo: no proxy is looked for.
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: through, Protocols: http1, DisableKeepAlives: true, DisableCompression: true}},
		HTTPHeader: http.Header{"User-Agent": {"Python/3.14 websockets/16.1.1"}},
	})
	if err != nil {
		if stopped := ctx.Err(); stopped != nil {
			return nil, stopped
		}
		return nil, unopened(err, response)
	}
	socket.SetReadLimit(largestFrame)
	c := &Conn{socket: socket, frames: make(chan Frame, readAhead), leaving: make(chan struct{}), over: make(chan struct{})}
	go c.read()
	go c.keepAlive()
	return c, nil
}

// rejected is a connection that Saxo answered no to.
type rejected struct{ status int }

func (r *rejected) Error() string {
	return fmt.Sprintf("server rejected WebSocket connection: HTTP %d", r.status)
}

// unopened is why a connection did not open, in the words the log always had for it. The library's own hold the address,
// and the token in it: they go no further.
func unopened(err error, response *http.Response) error {
	if response != nil && response.StatusCode != http.StatusSwitchingProtocols {
		return &rejected{response.StatusCode}
	}
	if response != nil {
		return errors.Unwrap(err) // it said yes, and not as a WebSocket's server does
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timed out during opening handshake")
	}
	if name := (*net.DNSError)(nil); errors.As(err, &name) {
		if name.IsNotFound {
			return errors.New("[Errno -2] Name or service not known")
		}
		return errors.New("[Errno -3] Temporary failure in name resolution")
	}
	if dialling := (*net.OpError)(nil); errors.As(err, &dialling) && dialling.Op == "dial" {
		if why := syscall.Errno(0); errors.As(dialling, &why) {
			words := why.Error()
			return fmt.Errorf("[Errno %d] %s", int(why), strings.ToUpper(words[:1])+words[1:])
		}
		return dialling.Err
	}
	if untrusted := (*tls.CertificateVerificationError)(nil); errors.As(err, &untrusted) {
		return untrusted
	}
	return errors.New("did not receive a valid HTTP response")
}

func (c *Conn) read() {
	defer close(c.frames) // the last: whoever Next tells of the end finds the connection closed
	defer close(c.over)
	defer func() { _ = c.socket.CloseNow() }()
	for {
		kind, data, err := c.socket.Read(context.Background())
		if err != nil {
			c.end = Closed{Code: lost}
			if said := (websocket.CloseError{}); errors.As(err, &said) && !c.silent.Load() {
				c.end = Closed{int(said.Code), said.Reason}
			}
			return
		}
		select {
		case c.frames <- Frame{data, kind == websocket.MessageText}:
		case <-c.leaving:
		}
	}
}

// keepAlive asks for a sign of life now and then, and gives the connection up when none comes.
func (c *Conn) keepAlive() {
	for wait := pingEvery; ; {
		select {
		case <-time.After(wait):
		case <-c.over:
			return
		}
		asked := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), pongWithin)
		err := c.socket.Ping(ctx)
		late := ctx.Err() != nil
		cancel()
		if err != nil {
			c.silent.Store(late)
			c.closeWith(websocket.StatusInternalError, "keepalive ping timeout")
			return
		}
		wait = pingEvery - time.Since(asked)
	}
}

// Next gives the next frame, those read ahead first, then the end of the connection: a *Closed.
func (c *Conn) Next(ctx context.Context) (Frame, error) {
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	select {
	case frame, open := <-c.frames:
		if !open {
			return Frame{}, &c.end
		}
		return frame, nil
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	}
}

// more says whether a frame read ahead waits to be taken.
func (c *Conn) more() bool { return len(c.frames) > 0 }

// Open says whether the connection is there still. One that is being closed is.
func (c *Conn) Open() bool {
	select {
	case <-c.over:
		return false
	default:
		return true
	}
}

// Close closes the connection, which Saxo has a few seconds to answer, and says how it ended.
func (c *Conn) Close() *Closed {
	c.closeWith(websocket.StatusNormalClosure, "")
	return &c.end
}

func (c *Conn) closeWith(code websocket.StatusCode, reason string) {
	c.leave.Do(func() { close(c.leaving) })
	_ = c.socket.Close(code, reason) // it is closed whatever this says
	<-c.over
}
