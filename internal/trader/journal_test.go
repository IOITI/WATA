package trader

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

// A database that fails, or does not answer, is said in the log and holds nothing: its row is given up after 5 s.
func TestAJournalRowThatCannotBeWrittenIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		said := &bytes.Buffer{}
		var waited time.Duration
		journal := newJournal(func(ctx context.Context, d postgres.Decision) error {
			if d.SignalUUID == "broken" {
				return errors.New("no table")
			}
			from := time.Now()
			<-ctx.Done()
			waited = time.Since(from)
			return ctx.Err()
		}, slog.New(slog.NewTextHandler(said, nil)))
		journal.record(pyjson.Obj("signal_uuid", "broken"), executed, "", "", "")
		journal.wait()
		journal.record(pyjson.Obj("signal_uuid", "slow"), executed, "", "", "")
		time.Sleep(time.Minute)
		synctest.Wait()
		if waited != 5*time.Second {
			t.Errorf("a row is waited for %s", waited)
		}
		for _, id := range []string{"broken", "slow"} {
			if !strings.Contains(said.String(), "Could not journal the outcome of signal "+id+": ") {
				t.Error(said)
			}
		}
	})
}
