package pytext

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// OSError is what Python says of what the system refused: "[Errno 2] No such file or directory: '/app/etc/config.json'",
// the file named when it was one. Any other error is said in its own words.
func OSError(err error) string {
	number, is := errors.AsType[syscall.Errno](err)
	if !is {
		return err.Error()
	}
	words := number.Error()
	said := fmt.Sprintf("[Errno %d] %s%s", int(number), strings.ToUpper(words[:1]), words[1:])
	if file, is := errors.AsType[*fs.PathError](err); is {
		return said + ": " + Repr(file.Path)
	}
	if link, is := errors.AsType[*os.LinkError](err); is {
		return said + ": " + Repr(link.Old) + " -> " + Repr(link.New)
	}
	return said
}
