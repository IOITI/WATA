package saxo

import (
	"bytes"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pytext"
)

// errNotTaken is that of a request its connection did not take, whose other end said goodbye: another one may.
var errNotTaken = errors.New("the connection takes no more requests")

// lost is what became of a request whose answer did not begin. first says that it was the line's first.
func (l *line) lost(ctx context.Context, err error, first bool) error {
	if stopped := ctx.Err(); stopped != nil {
		return stopped // whoever asked no longer waits
	}
	switch {
	case l.givenUp():
		return &ask.Unanswered{Kind: "ReadTimeout", Cause: err}
	case notTaken.MatchString(err.Error()) && !first:
		return errNotTaken
	case isReset(err):
		return &ask.Unanswered{Kind: "ReadError", Cause: err}
	}
	if words := onStream(err); words != "" {
		return &ask.Unanswered{Kind: "RemoteProtocolError", Words: words, Cause: err}
	}
	if isOver(err) {
		if l.shared {
			return &ask.Unanswered{Kind: "RemoteProtocolError", Words: "Server disconnected", Cause: err}
		}
		return &ask.Unanswered{Kind: "RemoteProtocolError", Words: "Server disconnected without sending a response.", Cause: err}
	}
	return &ask.Unanswered{Kind: "RemoteProtocolError", Words: err.Error(), Cause: err}
}

// cut is what became of an answer that stopped after some bytes of its body.
func (l *line) cut(ctx context.Context, err error, response *http.Response, received int) error {
	if stopped := ctx.Err(); stopped != nil {
		return stopped
	}
	switch {
	case l.givenUp():
		return &ask.Unanswered{Kind: "ReadTimeout", Cause: err}
	case isReset(err):
		return &ask.Unanswered{Kind: "ReadError", Cause: err}
	}
	words := onStream(err)
	switch {
	case words != "":
	case !isOver(err):
		words = err.Error()
	case l.shared && l.http.Err() != nil:
		words = "Server disconnected"
	case l.shared:
		_ = l.http.Close() // a server that does not keep to HTTP/2 is left, as httpx did
		words = fmt.Sprintf("InvalidBodyLengthError: Expected %d bytes, received %d", response.ContentLength, received)
		return &ask.Unanswered{Kind: "LocalProtocolError", Words: words, Cause: err}
	case response.ContentLength >= 0:
		words = fmt.Sprintf("peer closed connection without sending complete message body (received %d bytes, expected %d)",
			received, response.ContentLength)
	default:
		words = "peer closed connection without sending complete message body (incomplete chunked read)"
	}
	return &ask.Unanswered{Kind: "RemoteProtocolError", Words: words, Cause: err}
}

// unreached is why Saxo could not be reached.
func unreached(err error) *ask.Unanswered {
	if name := (*net.DNSError)(nil); errors.As(err, &name) {
		// In the words of the C library Python asks.
		if name.IsNotFound {
			return &ask.Unanswered{Kind: "ConnectError", Words: "[Errno -2] Name or service not known", Cause: err}
		}
		return &ask.Unanswered{Kind: "ConnectError", Words: "[Errno -3] Temporary failure in name resolution", Cause: err}
	}
	if isTimeout(err) {
		return &ask.Unanswered{Kind: "ConnectTimeout", Cause: err}
	}
	if dial := (*net.OpError)(nil); errors.As(err, &dial) && dial.Op == "dial" {
		return &ask.Unanswered{Kind: "ConnectError", Words: "All connection attempts failed", Cause: err}
	}
	if isOver(err) || isReset(err) {
		return &ask.Unanswered{Kind: "ConnectError", Cause: err}
	}
	return &ask.Unanswered{Kind: "ConnectError", Words: err.Error(), Cause: err} // the certificate, most likely
}

func isTimeout(err error) bool {
	waited := net.Error(nil)
	return errors.As(err, &waited) && waited.Timeout()
}

func isReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// isOver says whether the connection was closed.
func isOver(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || closed.MatchString(err.Error())
}

// What the library says without a name of its own.
var (
	closed   = regexp.MustCompile(`server closed idle connection|client conn could not be established|malformed MIME header`) // half a head
	notTaken = regexp.MustCompile(`client conn not usable$|received Server's graceful shutdown GOAWAY$`)
	goodbye  = regexp.MustCompile(`LastStreamID=(\d+), ErrCode=(\w+), debug=(".*")$`)
	welcome  = regexp.MustCompile(`received (?:GOAWAY from server ErrCode:(\w+)|Server's graceful shutdown GOAWAY)$`)
)

// streamReset is a stream of an HTTP/2 connection that the server ended. The library's own error is not exported; it fills
// in any struct that has its fields.
type streamReset struct {
	StreamID uint32
	Code     uint32
	Cause    error
}

func (s streamReset) Error() string {
	return fmt.Sprintf("<StreamReset stream_id:%d, error_code:%d, remote_reset:True>", s.StreamID, s.Code)
}

// The errors of HTTP/2 (RFC 9113, 7), each at its number.
var http2Errors = []string{
	"NO_ERROR", "PROTOCOL_ERROR", "INTERNAL_ERROR", "FLOW_CONTROL_ERROR", "SETTINGS_TIMEOUT", "STREAM_CLOSED", "FRAME_SIZE_ERROR",
	"REFUSED_STREAM", "CANCEL", "COMPRESSION_ERROR", "CONNECT_ERROR", "ENHANCE_YOUR_CALM", "INADEQUATE_SECURITY", "HTTP_1_1_REQUIRED",
}

// onStream is how an HTTP/2 server ended a request, or the connection with a goodbye: "" when it did neither.
func onStream(err error) string {
	if reset := (streamReset{}); errors.As(err, &reset) {
		return reset.Error()
	}
	if said := goodbye.FindStringSubmatch(err.Error()); said != nil {
		why, _ := strconv.Unquote(said[3])
		return terminated(said[2], said[1], why)
	}
	if said := welcome.FindStringSubmatch(err.Error()); said != nil { // it took none
		return terminated(cmp.Or(said[1], "NO_ERROR"), "0", "")
	}
	return ""
}

// terminated is a server's goodbye: with an error, the last stream it took, and maybe why.
func terminated(code, last, why string) string {
	data := "None"
	if why != "" {
		data = fmt.Sprintf("%x", why[:min(len(why), 20)])
	}
	return fmt.Sprintf("<ConnectionTerminated error_code:%d, last_stream_id:%s, additional_data:%s>", slices.Index(http2Errors, code), last, data)
}

// gzipMark begins what gzip wrote.
const gzipMark = "\x1f\x8b"

// Decoded takes the encodings away from the body of an answer: gzip and deflate, the two WATA asks for. One it does not know is
// left. Its error is an ask.Unanswered.
func Decoded(headers http.Header, body []byte) ([]byte, error) {
	encodings := strings.Split(strings.Join(headers.Values("Content-Encoding"), ","), ",")
	for _, encoding := range slices.Backward(encodings) {
		if len(body) == 0 {
			break
		}
		plain := io.Reader(nil)
		err := error(nil)
		switch strings.ToLower(strings.TrimSpace(encoding)) {
		case "gzip":
			unzipped := (*gzip.Reader)(nil)
			if !strings.HasPrefix(gzipMark, string(body[:min(len(body), len(gzipMark))])) {
				err = gzip.ErrHeader // which it looks for in ten bytes alone
			} else if unzipped, err = gzip.NewReader(bytes.NewReader(body)); err == nil {
				unzipped.Multistream(false)
				plain = unzipped
			}
		case "deflate":
			if plain, err = zlib.NewReader(bytes.NewReader(body)); err != nil {
				plain, err = flate.NewReader(bytes.NewReader(body)), nil // some servers leave zlib's own head out
			}
		default:
			continue
		}
		read := []byte(nil)
		if err == nil {
			read, err = io.ReadAll(plain)
		}
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) { // cut short, it is taken as it is
			return nil, &ask.Unanswered{Kind: "DecodingError", Words: "Error -3 while decompressing data: " + zlibWords(err), Cause: err}
		}
		body = read
	}
	return body, nil
}

func zlibWords(err error) string {
	switch {
	case errors.Is(err, gzip.ErrHeader), errors.Is(err, zlib.ErrHeader):
		return "incorrect header check"
	case errors.Is(err, gzip.ErrChecksum), errors.Is(err, zlib.ErrChecksum):
		return "incorrect data check"
	}
	return err.Error()
}

// versionOf is the version of HTTP an answer came in, as httpx says it.
func versionOf(response *http.Response) string {
	if response.ProtoMajor == 2 {
		return "HTTP/2"
	}
	return response.Proto
}

// reasonOf is HTTP's words for a status: those of the answer, or the usual ones where HTTP/2 sends none.
func reasonOf(response *http.Response) string {
	if response.ProtoMajor == 2 {
		return phrase(response.StatusCode)
	}
	_, reason, _ := strings.Cut(response.Status, " ")
	return strings.Map(func(r rune) rune {
		if r >= 0x80 {
			return -1
		}
		return r
	}, reason)
}

// phrase is what a status is called: http.StatusText, but for the one httpx writes otherwise.
func phrase(status int) string {
	if status == http.StatusRequestURITooLong {
		return "Request-URI Too Long"
	}
	return http.StatusText(status)
}

// text is an answer's body as a text: in the encoding it says it is in, UTF-8 otherwise, what is none replaced.
func (a *answer) text() string {
	_, parameters, _ := mime.ParseMediaType(a.headers.Get("Content-Type"))
	switch strings.ToLower(parameters["charset"]) {
	case "iso-8859-1", "latin-1", "latin1":
		runes := make([]rune, len(a.body))
		for i, c := range a.body {
			runes[i] = rune(c)
		}
		return string(runes)
	}
	return pytext.Decode(a.body)
}
