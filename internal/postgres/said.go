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

// Said is a failure of the database as the recorders write it in their log and say it to Telegram, its kind and its words:
// "ConnectionRefusedError: [Errno 111] Connection refused". A time that ran out has its kind alone.
func Said(err error) string {
	kind, words := logging.Words(err)
	if unopened := (*pgconn.ConnectError)(nil); !errors.As(err, &unopened) && lost(err) {
		kind, words = "ConnectionDoesNotExistError", "connection was closed in the middle of operation"
	}
	kind = cmp.Or(kind, Kind(err))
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
