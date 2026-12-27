package link

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Protocol is what a connection is for, settled as it is made.
type Protocol string

const (
	Calls Protocol = "wata-call/1" // questions and orders between agents
	Votes Protocol = "wata-vote/1" // Raft's
	Copy  Protocol = "wata-copy/1" // the database's copy
	Pages Protocol = "wata-page/1" // the console's, from a standby
	Works Protocol = "wata-work/1" // the console's that leads, to the one that runs its backtests
	Join  Protocol = "wata-join/1" // a server that asks to come in: the only one an unknown key may have
)

var protocols = []Protocol{Calls, Votes, Copy, Pages, Works, Join}

const (
	handshakeWithin = 10 * time.Second
	mostUnknown     = 16 // connections whose handshake is not over: past them, the oldest is closed
	mostJoining     = 4  // and those of who asks to come in, which anybody may be while an invitation is open
	askedWithin     = 10 * time.Second
	silentAfter     = 15 * time.Second
)

// Conn is a connection with a server whose key was proven.
type Conn struct {
	net.Conn
	Name string // as the cluster knows it, "" for one that asks to come in
	Key  string
}

// Rules are who may talk to this server.
type Rules struct {
	// Known gives the name of the server that has a key, false for none. One that is known without a name may ask (Calls), to be
	// answered as the others are, and nothing else.
	Known func(key string) (string, bool)
	// Inviting says whether a server that is not known may ask to come in now.
	Inviting func() bool
}

// Port is this server's one port.
type Port struct {
	key   Key
	rules Rules
	on    map[Protocol]*queue
	raw   net.Listener

	mu      sync.Mutex
	open    map[*Conn]struct{}
	joining []*Conn // oldest first
}

// Open listens at an address, until it is closed.
func Open(ctx context.Context, address string, key Key, rules Rules) (*Port, error) {
	raw, err := (&net.ListenConfig{KeepAliveConfig: kept}).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	p := &Port{key: key, rules: rules, raw: raw, on: map[Protocol]*queue{}, open: map[*Conn]struct{}{}}
	for _, one := range protocols {
		p.on[one] = &queue{coming: make(chan net.Conn), closed: make(chan struct{}), at: raw.Addr()}
	}
	go p.accept()
	return p, nil
}

// kept finds out in about half a minute that the other end is gone.
var kept = net.KeepAliveConfig{Enable: true, Idle: silentAfter, Interval: 5 * time.Second, Count: 3}

// On gives the connections of a protocol.
func (p *Port) On(what Protocol) net.Listener { return p.on[what] }

// Address is where it listens.
func (p *Port) Address() string { return p.raw.Addr().String() }

// Close ends the port, and all that goes through it.
func (p *Port) Close() error {
	err := p.raw.Close()
	for _, one := range p.on {
		_ = one.Close()
	}
	p.Drop(func(string) bool { return true })
	return err
}

// Drop closes the connections of the servers whose key is one of those: a server that is removed is cut off at once.
func (p *Port) Drop(those func(key string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for one := range p.open {
		if those(one.Key) {
			_ = one.Conn.Close()
		}
	}
}

func (p *Port) accept() {
	var mu sync.Mutex
	var unknown []net.Conn // oldest first
	for {
		raw, err := p.raw.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		} else if err != nil {
			time.Sleep(100 * time.Millisecond) // no more files for a moment
			continue
		}
		mu.Lock()
		if unknown = append(unknown, raw); len(unknown) > mostUnknown {
			_ = unknown[0].Close() // a server of the cluster proves its key in a moment: those that take their time are not waited for
			unknown = unknown[1:]
		}
		mu.Unlock()
		go func() {
			c, what := p.meet(raw)
			mu.Lock()
			unknown = slices.DeleteFunc(unknown, func(one net.Conn) bool { return one == raw })
			mu.Unlock()
			if c != nil {
				p.on[what].give(c)
			}
		}()
	}
}

// meet has the other end prove its key. What it may do then is its protocol's.
func (p *Port) meet(raw net.Conn) (*Conn, Protocol) {
	settings := settingsOf(p.key)
	for _, one := range protocols {
		settings.NextProtos = append(settings.NextProtos, string(one))
	}
	settings.ClientAuth = tls.RequireAnyClientCert
	var name, key string
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("no key")
		}
		key = printOf(state.PeerCertificates[0])
		called, known := p.rules.Known(key)
		if known {
			name = called
		}
		switch what := Protocol(state.NegotiatedProtocol); {
		case what == "":
			return errors.New("no protocol")
		case what == Join && p.rules.Inviting():
			return nil
		case known && (name != "" && what != Join || what == Calls):
			return nil
		}
		return errors.New("not a server of this cluster")
	}
	c := tls.Server(raw, settings)
	ctx, end := context.WithTimeout(context.Background(), handshakeWithin)
	defer end()
	if err := c.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, ""
	}
	met, what := &Conn{Conn: c, Name: name, Key: key}, Protocol(c.ConnectionState().NegotiatedProtocol)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open[met] = struct{}{}
	met.Conn = &counted{Conn: c, gone: func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.open, met)
		p.joining = slices.DeleteFunc(p.joining, func(one *Conn) bool { return one == met })
	}}
	if what == Join {
		if p.joining = append(p.joining, met); len(p.joining) > mostJoining {
			_ = p.joining[0].Conn.Close()
			p.joining = p.joining[1:]
		}
	}
	return met, what
}

// counted tells when it is closed, once.
type counted struct {
	net.Conn
	once sync.Once
	gone func()
}

func (c *counted) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { go c.gone() }) // Drop closes it with the lock in hand
	return err
}

func settingsOf(key Key) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{key.certificate}, SessionTicketsDisabled: true}
}

// ErrNotIt is a server that answers with another key than the one it is known by.
var ErrNotIt = errors.New("The server at this address does not have the key it is known by.")

// Dial opens a connection to the server that has a key, for one protocol.
func Dial(ctx context.Context, own Key, address, key string, what Protocol) (net.Conn, error) {
	raw, err := (&net.Dialer{Timeout: handshakeWithin, KeepAliveConfig: kept}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	settings := settingsOf(own)
	settings.NextProtos = []string{string(what)}
	settings.InsecureSkipVerify = true // no authority: VerifyConnection holds it to its key, always
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 || subtle.ConstantTimeCompare([]byte(printOf(state.PeerCertificates[0])), []byte(key)) != 1 {
			return ErrNotIt
		}
		return nil
	}
	c := tls.Client(raw, settings)
	limited, end := context.WithTimeout(ctx, handshakeWithin)
	defer end()
	if err := c.HandshakeContext(limited); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("No link with %s: %w", address, err)
	}
	return c, nil
}

// Client asks one server in HTTP. The host of an address asked for means nothing.
func Client(own Key, address, key string, what Protocol) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				c, err := Dial(ctx, own, address, key, what)
				if err != nil {
					return nil, err
				}
				return plain{c}, nil
			},
			MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second, DisableCompression: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// plain hides from net/http that the connection has a protocol of its own, which it would look for among its own.
type plain struct{ net.Conn }

type peer struct{}

// Serve answers in HTTP over a protocol, until the port is closed. From tells a request's server.
func (p *Port) Serve(what Protocol, handler http.Handler) error {
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 1 << 16,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if met, is := c.(*Conn); is {
				ctx = context.WithValue(ctx, peer{}, met)
			}
			return ctx
		},
	}
	if what == Join {
		server.ReadTimeout = askedWithin // whoever asks may be anybody
	}
	if err := server.Serve(p.On(what)); !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// From is the server that sent a request, nil for one that came another way.
func From(ctx context.Context) *Conn {
	met, _ := ctx.Value(peer{}).(*Conn)
	return met
}

// queue is a listener that is handed its connections.
type queue struct {
	coming chan net.Conn
	closed chan struct{}
	once   sync.Once
	at     net.Addr
}

func (q *queue) give(c net.Conn) {
	select {
	case q.coming <- c:
	case <-q.closed:
		_ = c.Close()
	case <-time.After(handshakeWithin): // nobody serves this protocol
		_ = c.Close()
	}
}

func (q *queue) Accept() (net.Conn, error) {
	select {
	case c := <-q.coming:
		return c, nil
	case <-q.closed:
		return nil, net.ErrClosed
	}
}

func (q *queue) Close() error {
	q.once.Do(func() { close(q.closed) })
	return nil
}

func (q *queue) Addr() net.Addr { return q.at }
