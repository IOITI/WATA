package replica

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
)

// Socket opens a socket that a container of this server listens at, in a folder that the container writes to as root. What
// is there may be a link by now, to a socket of the server's that the container has no way to, Docker's first of all: only a
// socket is ever opened, never what a link leads to.
func Socket(ctx context.Context, at string) (net.Conn, error) {
	held, path, err := heldAt(at)
	if err != nil {
		return nil, err
	}
	defer held.Close()
	what, err := held.Stat()
	if err != nil {
		return nil, err
	}
	if what.Mode().Type() != fs.ModeSocket {
		return nil, fmt.Errorf("%s is no socket.", at)
	}
	return new(net.Dialer).DialContext(ctx, "unix", path)
}

// looked is what stands at a path without following a link, where it cannot be held open.
type looked struct{ at string }

func (l looked) Stat() (fs.FileInfo, error) { return os.Lstat(l.at) }
func (l looked) Close() error               { return nil }

type held interface {
	Stat() (fs.FileInfo, error)
	Close() error
}

var errNoSocket = errors.New("nothing listens there")
