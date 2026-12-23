package ask

import (
	"cmp"
	"compress/flate"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"

	"github.com/IOITI/wata/internal/pytext"
)

// Unanswered is a request that got no answer, or not the whole of it.
type Unanswered struct {
	Kind  string // ConnectError, ConnectTimeout, ReadError, ReadTimeout, RemoteProtocolError or DecodingError
	Words string // "" where there is nothing to say but the kind
	Cause error
}

// Error is what went wrong, in words, or its kind where there are none.
func (e *Unanswered) Error() string { return cmp.Or(e.Words, e.Kind) }

func (e *Unanswered) Unwrap() error { return e.Cause }

// errSilent ends a request whose server is waited for no longer.
var errSilent = errors.New("no answer in time")

// cutShort is an answer that stopped in its body.
type cutShort struct {
	received int
	expected int64 // -1 when it did not say
}

func unanswered(err error, connected bool, cut *cutShort) *Unanswered {
	var (
		name    *net.DNSError
		dialled *net.OpError
		garbled flate.CorruptInputError
	)
	switch {
	case err == errSilent && !connected: //nolint:errorlint // the very one
		return &Unanswered{"ConnectTimeout", "", err}
	case err == errSilent: //nolint:errorlint // the very one
		return &Unanswered{"ReadTimeout", "", err}
	case !connected && errors.As(err, &name) && name.IsNotFound: // in the words of the C library Python asks
		return &Unanswered{"ConnectError", "[Errno -2] Name or service not known", err}
	case !connected && name != nil:
		return &Unanswered{"ConnectError", "[Errno -3] Temporary failure in name resolution", err}
	case !connected && errors.As(err, &dialled) && dialled.Op == "dial" && dialled.Net == "unix":
		return &Unanswered{"ConnectError", pytext.OSError(err), err}
	case !connected && errors.As(err, &dialled) && dialled.Op == "dial":
		return &Unanswered{"ConnectError", "All connection attempts failed", err}
	case !connected:
		return &Unanswered{"ConnectError", err.Error(), err}
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return &Unanswered{"ReadError", "", err}
	case errors.Is(err, gzip.ErrHeader):
		return &Unanswered{"DecodingError", "Error -3 while decompressing data: incorrect header check", err}
	case errors.Is(err, gzip.ErrChecksum):
		return &Unanswered{"DecodingError", "Error -3 while decompressing data: incorrect data check", err}
	case errors.As(err, &garbled):
		return &Unanswered{"DecodingError", "Error -3 while decompressing data: " + err.Error(), err}
	case cut != nil && cut.expected >= 0:
		return &Unanswered{"RemoteProtocolError", fmt.Sprintf(
			"peer closed connection without sending complete message body (received %d bytes, expected %d)", cut.received, cut.expected), err}
	case cut != nil:
		return &Unanswered{"RemoteProtocolError", "peer closed connection without sending complete message body (incomplete chunked read)", err}
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), strings.Contains(err.Error(), "server closed idle connection"):
		return &Unanswered{"RemoteProtocolError", "Server disconnected without sending a response.", err}
	case strings.Contains(err.Error(), "malformed HTTP"):
		return &Unanswered{"RemoteProtocolError", "illegal status line", err}
	}
	return &Unanswered{"RemoteProtocolError", err.Error(), err}
}
