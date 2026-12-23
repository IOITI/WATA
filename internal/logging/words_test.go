package logging

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
)

func TestAnErrorIsSaidInPythonsWords(t *testing.T) {
	for _, c := range []struct {
		err        error
		kind, text string
	}{
		{fmt.Errorf("asking: %w", context.DeadlineExceeded), "TimeoutError", ""},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}, "gaierror", "[Errno -2] Name or service not known"},
		{&net.DNSError{Err: "server misbehaving", IsTemporary: true}, "gaierror", "[Errno -3] Temporary failure in name resolution"},
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EPIPE)}, "BrokenPipeError", "[Errno 32] Broken pipe"},
		{errors.New("no word of Python's"), "", "no word of Python's"},
	} {
		if kind, text := Words(c.err); kind != c.kind || text != c.text {
			t.Errorf("%v is said %q %q, wanted %q %q", c.err, kind, text, c.kind, c.text)
		}
	}
}
