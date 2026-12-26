package replica

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The way of the copies: PostgreSQL speaks to a socket of its own server, whose agent hands it to the leader's agent, which
// hands it to the leader's PostgreSQL, for a copy alone. No database is ever reached from a network.

const socketName = ".s.PGSQL.5432"

const (
	protocol3   = 196608
	mostStartup = 10000
	startWithin = 10 * time.Second
)

// passage is the copies' side of it.
type passage struct {
	dial func(ctx context.Context, name string) (net.Conn, error)

	mu   sync.Mutex
	to   string // "" lets nothing through
	open map[net.Conn]bool
}

// leads has it lead to a server, "" for none: whatever leads elsewhere is cut.
func (p *passage) leads(to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.to == to {
		return
	}
	p.to = to
	for c := range p.open {
		_ = c.Close()
	}
	clear(p.open)
}

func (p *passage) serve(ctx context.Context, socket net.Listener) {
	for {
		c, err := socket.Accept()
		if err != nil {
			return
		}
		go p.through(ctx, c)
	}
}

func (p *passage) through(ctx context.Context, c net.Conn) {
	defer c.Close()
	p.mu.Lock()
	to := p.to
	p.mu.Unlock()
	if to == "" {
		return
	}
	limited, end := context.WithTimeout(ctx, startWithin)
	far, err := p.dial(limited, to)
	end()
	if err != nil {
		return
	}
	defer far.Close()
	p.mu.Lock()
	if p.to != to {
		p.mu.Unlock()
		return
	}
	p.open[c], p.open[far] = true, true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.open, c)
		delete(p.open, far)
		p.mu.Unlock()
	}()
	splice(ctx, c, far)
}

// splice hands what each says to the other until one ends.
func splice(ctx context.Context, a, b net.Conn) {
	ctx, end := context.WithCancel(ctx)
	defer end()
	go func() { _, _ = io.Copy(a, b); end() }()
	go func() { _, _ = io.Copy(b, a); end() }()
	<-ctx.Done()
	_, _ = a.Close(), b.Close()
}

// listens opens the socket that PostgreSQL copies through, its owner's alone.
func listens(ctx context.Context, folder string) (net.Listener, error) {
	at := filepath.Join(folder, socketName)
	if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", at)
	if err != nil {
		return nil, err
	}
	err = os.Chmod(at, 0o600)
	if info, wrong := os.Stat(folder); wrong != nil {
		err = errors.Join(err, wrong)
	} else if owner, is := info.Sys().(*syscall.Stat_t); is {
		err = errors.Join(err, os.Lchown(at, int(owner.Uid), int(owner.Gid)))
	}
	if err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

// Lets hands a connection of another server's to the PostgreSQL of this one, when it is for a copy and this one leads.
func (k *Keeper) Lets(ctx context.Context, c net.Conn, from string) error {
	defer c.Close()
	if !k.Look().Primary {
		return errors.New("This server's database is a copy itself.")
	}
	_ = c.SetReadDeadline(time.Now().Add(startWithin))
	asked, err := startup(c)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"true", "on", "yes", "1"}, asked["replication"]) {
		return fmt.Errorf("%s asked for the database itself, not for a copy of it.", from)
	}
	_ = c.SetReadDeadline(time.Time{})
	// Whoever comes under a server's own name confirms rows for it. What makes a first copy receives them too, and must not.
	name := from + " copying"
	if asked["application_name"] == from {
		name = from
	}
	own, err := new(net.Dialer).DialContext(ctx, "unix", filepath.Join(k.Socket, socketName))
	if err != nil {
		return err
	}
	defer own.Close()
	if _, err := own.Write(starting("user", k.User, "replication", "true", "application_name", name)); err != nil {
		return err
	}
	splice(ctx, c, own)
	return nil
}

func starting(pairs ...string) []byte {
	text := binary.BigEndian.AppendUint32(make([]byte, 4), protocol3)
	for _, one := range pairs {
		text = append(append(text, one...), 0)
	}
	text = append(text, 0)
	binary.BigEndian.PutUint32(text, uint32(len(text)))
	return text
}

// startup reads what a PostgreSQL connection begins with.
func startup(c io.Reader) (map[string]string, error) {
	wrong := errors.New("What came is no beginning of a PostgreSQL connection.")
	head := make([]byte, 8)
	if _, err := io.ReadFull(c, head); err != nil {
		return nil, wrong
	}
	size := binary.BigEndian.Uint32(head)
	if binary.BigEndian.Uint32(head[4:]) != protocol3 || size < 9 || size > mostStartup {
		return nil, wrong
	}
	text := make([]byte, size-8)
	if _, err := io.ReadFull(c, text); err != nil {
		return nil, wrong
	}
	said := map[string]string{}
	parts := strings.Split(strings.TrimRight(string(text), "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		said[parts[i]] = parts[i+1]
	}
	return said, nil
}
