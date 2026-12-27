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

// Listen opens a socket at a path, in the place of the one of a program that ended, and for its owner alone. Closed, it leaves its
// file there: by then it may be that of the program that came after.
func Listen(ctx context.Context, at string) (net.Listener, error) {
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	socket, err := new(net.ListenConfig).Listen(ctx, "unix", at)
	if err != nil {
		return nil, err
	}
	if own, is := socket.(*net.UnixListener); is {
		own.SetUnlinkOnClose(false)
	}
	if err := os.Chmod(at, 0o600); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

type held interface {
	Stat() (fs.FileInfo, error)
	Close() error
}

var errNoSocket = errors.New("nothing listens there")
