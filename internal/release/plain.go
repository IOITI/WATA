package release

import (
	"errors"
	"syscall"

	"github.com/IOITI/wata/internal/plain"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Five services mount var/lib whole, and write there as root, as the console writes etc/. What is read there is opened as a
// plain file alone (internal/plain): a named pipe would hold watadeploy for good, and the deploy's lock with it.

const mostRead = 16 << 20 // of a file that a container writes: far above what they hold

func asErrno(err error, number *syscall.Errno) bool { return errors.As(err, number) }

func isOSError(err error) bool {
	number := syscall.Errno(0)
	return asErrno(err, &number)
}

// readPlain reads such a file whole, nil when it is none, or holds more than any of them does.
func readPlain(path string, follow bool) []byte {
	data, err := plain.Read(path, follow, mostRead)
	if err != nil {
		return nil // whatever keeps it from being read, it holds nothing to go by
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
