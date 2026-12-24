package release

import (
	"errors"
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Five services mount var/lib whole, and write there as root, as the console writes etc/. A link left on a path that is
// read here would lead watadeploy, root on the server, to any other of its files; a named pipe would hold it for good, and
// the deploy's lock with it.

const mostRead = 16 << 20 // of a file that a container writes: far above what they hold

var errNotPlain = errors.New("not a plain file")

func asErrno(err error, number *syscall.Errno) bool { return errors.As(err, number) }

func isOSError(err error) bool {
	number := syscall.Errno(0)
	return asErrno(err, &number)
}

// opened calls open until no signal cuts it short.
func opened(path string, open func() (int, error)) (*os.File, error) {
	for {
		descriptor, err := open()
		switch {
		case errors.Is(err, unix.EINTR):
		case err != nil:
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		default:
			return os.NewFile(uintptr(descriptor), path), nil
		}
	}
}

// openWithin opens a folder, each part of its path in the one before it, and none of them a link: a container that may write
// one of them cannot turn the path to another folder of the server, whose files would be listed, moved and removed.
func openWithin(base string, parts ...string) (*os.File, error) {
	const asFolder = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	folder, err := opened(base, func() (int, error) { return unix.Open(base, asFolder, 0) })
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		within, err := opened(part, func() (int, error) {
			return unix.Openat(int(folder.Fd()), part, asFolder|unix.O_NOFOLLOW, 0)
		})
		_ = folder.Close()
		if err != nil {
			return nil, err
		}
		folder = within
	}
	return folder, nil
}

// openPlain opens a file to read it, only if it is a plain one, and no link unless the caller follows them. It is looked at
// before it is opened, since a pipe that is opened waits for whoever writes to it, and again once it is.
func openPlain(path string, follow bool) (*os.File, error) {
	look, flags := os.Lstat, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW
	if follow {
		look, flags = os.Stat, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC
	}
	about, err := look(path)
	if err != nil {
		return nil, err
	}
	if !about.Mode().IsRegular() {
		return nil, errNotPlain
	}
	file, err := opened(path, func() (int, error) { return unix.Open(path, flags, 0) })
	if err != nil {
		return nil, err
	}
	if about, err = file.Stat(); err == nil && !about.Mode().IsRegular() {
		err = errNotPlain
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// readPlain reads such a file whole, nil when it is none, or holds more than any of them does.
func readPlain(path string, follow bool) []byte {
	file, err := openPlain(path, follow)
	if err != nil {
		return nil //nolint:nilerr // whatever keeps it from being read, it holds nothing to go by
	}
	defer file.Close() //nolint:errcheck // read only
	data, err := io.ReadAll(io.LimitReader(file, mostRead+1))
	if err != nil || len(data) > mostRead {
		return nil
	}
	return data
}

// objectIn is the object that such a file holds, nil when it holds none. One whose parts hold one another too far down is an
// error, and ends what is under way: a file of a container's own making does not say that nothing holds it back.
func objectIn(path string, follow bool) (*pyjson.Object, error) {
	return objectOf(readPlain(path, follow))
}

func objectOf(data []byte) (*pyjson.Object, error) {
	var value any
	text, err := pytext.DecodeStrict(data)
	if err == nil {
		value, err = pyjson.UnmarshalString(text)
	}
	if errors.Is(err, pyjson.ErrTooDeep) {
		return nil, err
	}
	object, _ := value.(*pyjson.Object)
	return object, nil
}
