package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/IOITI/wata/internal/postgres"
)

func TestAFailureIsSaidWithItsKindAndItsWords(t *testing.T) {
	const gone = "ConnectionDoesNotExistError: connection was closed in the middle of operation"
	for _, c := range []struct {
		err  error
		want string
	}{
		{&pgconn.PgError{Code: "57P03", Message: "the database system is starting up"}, "CannotConnectNowError: the database system is starting up"},
		{&pgconn.PgError{Code: "22012", Message: "division by zero"}, "division by zero"},
		{fmt.Errorf("asked: %w", context.DeadlineExceeded), "TimeoutError"},
		{&net.DNSError{Name: "postgres", IsNotFound: true}, "gaierror: [Errno -2] Name or service not known"},
		{fmt.Errorf("asked: %w", io.ErrUnexpectedEOF), gone},
		{&net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, gone},
		{errors.New("something else"), "something else"},
	} {
		// The words of a refusal are those the database's methods give.
		if refused := (*pgconn.PgError)(nil); errors.As(c.err, &refused) {
			c.err = said{refused}
		}
		if got := postgres.Said(c.err); got != c.want {
			t.Errorf("%v is said %q, wanted %q", c.err, got, c.want)
		}
	}
}

// said is a refusal as the package's methods give it, its words alone.
type said struct{ *pgconn.PgError }

func (s said) Error() string { return s.Message }
func (s said) Unwrap() error { return s.PgError }

func TestADatabaseThatIsNotThereIsSaid(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := taken.Addr().String()
	taken.Close()
	db, err := postgres.Open("postgresql://wata:made-up@"+nobody+"/wata", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got := postgres.Said(db.Ping(t.Context()))
	if !strings.HasPrefix(got, "ConnectionRefusedError: [Errno ") || !strings.HasSuffix(got, "] Connection refused") {
		t.Errorf("said %q", got)
	}
}
