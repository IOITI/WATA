package logging

import (
	"context"
	"errors"
	"net"

	"github.com/IOITI/wata/internal/pytext"
)

// Words says an error of the system or of the network as Python's lines do: the name of its class,
// ConnectionRefusedError, and its text, [Errno 111] Connection refused. A time that ran out has no text. Any other error
// has no class that is known here, and its own text.
func Words(err error) (kind, text string) {
	name := (*net.DNSError)(nil)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "TimeoutError", ""
	case errors.As(err, &name) && name.IsNotFound: // in the words of the C library
		return "gaierror", "[Errno -2] Name or service not known"
	case errors.As(err, &name):
		return "gaierror", "[Errno -3] Temporary failure in name resolution"
	}
	if kind, text = pytext.OSErrorKind(err); kind == "" {
		text = err.Error()
	}
	return kind, text
}
