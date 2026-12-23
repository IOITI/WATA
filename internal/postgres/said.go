package postgres

import (
	"cmp"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/IOITI/wata/internal/logging"
)

// Words says a failure of the database as the recorders' lines do: its kind, ConnectionRefusedError, and its words,
// [Errno 111] Connection refused. A time that ran out has no words.
func Words(err error) (kind, words string) {
	if unopened := (*pgconn.ConnectError)(nil); !errors.As(err, &unopened) && lost(err) {
		return "ConnectionDoesNotExistError", "connection was closed in the middle of operation"
	}
	kind, words = logging.Words(err)
	return cmp.Or(kind, Kind(err)), words
}

// Said is a failure of the database in one text, as the recorders write it in their log and say it to Telegram:
// "ConnectionRefusedError: [Errno 111] Connection refused".
func Said(err error) string {
	kind, words := Words(err)
	switch {
	case words == "":
		return kind
	case strings.HasPrefix(words, kind): // of a kind that has no name here: its words are all there is
		return words
	}
	return kind + ": " + words
}

// lost says whether the connection went while the database was asked something.
func lost(err error) bool {
	for _, gone := range []error{io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, syscall.ECONNRESET, syscall.EPIPE} {
		if errors.Is(err, gone) {
			return true
		}
	}
	return false
}
