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
	if kind, text := OSErrorKind(err); kind != "" {
		return text
	}
	return err.Error()
}

// OSErrorKind is the class that Python gives what the system refused, FileNotFoundError, beside its text. Both are "" for
// any other error.
func OSErrorKind(err error) (kind, text string) {
	number := syscall.Errno(0)
	if !errors.As(err, &number) {
		return "", ""
	}
	// Go has the C library's words, but for their first capital.
	words := number.Error()
	text = fmt.Sprintf("[Errno %d] %s", int(number), strings.ToUpper(words[:1])+words[1:])
	// A folder is refused to Python as it is opened, under its name; to Go, as it is read.
	if at := (*fs.PathError)(nil); errors.As(err, &at) && (!onOpenFile(at.Op) || number == syscall.EISDIR) {
		text += ": " + Repr(at.Path)
	}
	if two := (*os.LinkError)(nil); errors.As(err, &two) {
		text += ": " + Repr(two.Old) + " -> " + Repr(two.New)
	}
	return kindOf(number), text
}

// onOpenFile says whether an operation is one on a file already open, of which Python knows no name to give.
func onOpenFile(operation string) bool {
	switch operation {
	case "read", "write", "seek", "sync", "close":
		return true
	}
	return false
}

func kindOf(number syscall.Errno) string {
	switch number {
	case syscall.ENOENT:
		return "FileNotFoundError"
	case syscall.EEXIST:
		return "FileExistsError"
	case syscall.EISDIR:
		return "IsADirectoryError"
	case syscall.ENOTDIR:
		return "NotADirectoryError"
	case syscall.EACCES, syscall.EPERM:
		return "PermissionError"
	case syscall.EAGAIN, syscall.EALREADY, syscall.EINPROGRESS:
		return "BlockingIOError"
	case syscall.EINTR:
		return "InterruptedError"
	case syscall.ECHILD:
		return "ChildProcessError"
	case syscall.ESRCH:
		return "ProcessLookupError"
	case syscall.ETIMEDOUT:
		return "TimeoutError"
	case syscall.EPIPE, syscall.ESHUTDOWN:
		return "BrokenPipeError"
	case syscall.ECONNREFUSED:
		return "ConnectionRefusedError"
	case syscall.ECONNRESET:
		return "ConnectionResetError"
	case syscall.ECONNABORTED:
		return "ConnectionAbortedError"
	}
	return "OSError"
}
