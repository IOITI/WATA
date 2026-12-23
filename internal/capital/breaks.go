package capital

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"

	"github.com/coder/websocket"

	"github.com/IOITI/wata/internal/pytext"
)

// Why the stream was cut is said in the words of the library WATA's Python had, websockets: they are what the log, the
// console and Telegram have always said.

// unopened is why the stream could not be opened: the answer is the server's, when it gave one.
func unopened(err error, connected bool, answer *http.Response) error {
	elsewhere := redirect("")
	switch {
	case errors.As(err, &elsewhere):
		return elsewhere
	case errors.Is(err, websocket.ErrBadStatus):
		return fmt.Errorf("server rejected WebSocket connection: HTTP %d", answer.StatusCode)
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("timed out during opening handshake")
	case answer != nil:
		return err // it is not a WebSocket's
	case connected:
		return errors.New("did not receive a valid HTTP response")
	}
	if name := (*net.DNSError)(nil); errors.As(err, &name) {
		// In the words of the C library.
		if name.IsNotFound {
			return errors.New("[Errno -2] Name or service not known")
		}
		return errors.New("[Errno -3] Temporary failure in name resolution")
	}
	if _, text := pytext.OSError(err); text != "" {
		return errors.New(text)
	}
	return err // the certificate, most likely
}

// notThere is what a connection is closed with whose other end no longer answers.
const notThere = "keepalive ping timeout"

// closing is how a connection of the stream ended, by its other end or because that end was gone.
func closing(err error, gone bool) error {
	last := websocket.CloseError{}
	switch {
	case gone: // whatever it says after all
		return errors.New("sent " + frame(websocket.StatusInternalError, notThere) + "; no close frame received")
	case errors.As(err, &last): // it is answered with the same
		said := frame(last.Code, last.Reason)
		return errors.New("received " + said + "; then sent " + said)
	case errors.Is(err, websocket.ErrMessageTooBig):
		return errors.New("sent " + frame(websocket.StatusMessageTooBig, "") + "; no close frame received")
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ETIMEDOUT):
		return errors.New("no close frame received or sent")
	}
	return err
}

// frame says what a connection was closed with.
func frame(code websocket.StatusCode, reason string) string {
	said := fmt.Sprintf("%d (%s)", int(code), meaning(code))
	if reason != "" {
		said += " " + reason
	}
	return said
}

// meaning is what a code stands for.
func meaning(code websocket.StatusCode) string {
	switch {
	case code >= 4000:
		return "private use"
	case code >= 3000:
		return "registered"
	}
	switch code {
	case websocket.StatusNormalClosure:
		return "OK"
	case websocket.StatusGoingAway:
		return "going away"
	case websocket.StatusProtocolError:
		return "protocol error"
	case websocket.StatusUnsupportedData:
		return "unsupported data"
	case websocket.StatusNoStatusRcvd:
		return "no status received [internal]"
	case websocket.StatusInvalidFramePayloadData:
		return "invalid frame payload data"
	case websocket.StatusPolicyViolation:
		return "policy violation"
	case websocket.StatusMessageTooBig:
		return "message too big"
	case websocket.StatusMandatoryExtension:
		return "mandatory extension"
	case websocket.StatusInternalError:
		return "internal error"
	case websocket.StatusServiceRestart:
		return "service restart"
	case websocket.StatusTryAgainLater:
		return "try again later"
	case websocket.StatusBadGateway:
		return "bad gateway"
	}
	return "unknown"
}
