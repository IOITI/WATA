package pytext

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
)

// OSError is str(e) of the OSError that Python raises where Go gives err: [Errno 2] No such file or directory:
// '/run/secrets/token'. An error that is not the system's keeps its own words.
func OSError(err error) string {
	number, is := errors.AsType[syscall.Errno](err)
	if !is {
		return err.Error()
	}
	said := number.Error() // the C library's words, with a small letter first
	words := fmt.Sprintf("[Errno %d] %s%s", int(number), strings.ToUpper(said[:1]), said[1:])
	if at, is := errors.AsType[*fs.PathError](err); is {
		words += ": " + Repr(at.Path)
	}
	return words
}
