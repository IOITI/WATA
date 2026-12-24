package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Python's tasks begin in the order they are made; goroutines do not.
func TestLinesAreSaidInTheOrderTheyWereGiven(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lines Lines
		var written bytes.Buffer
		log := slog.New(slog.NewTextHandler(&written, nil))
		var said, want []string
		send := func(ctx context.Context, text string) error {
			said = append(said, text)
			switch text {
			case "2 fails":
				return errors.New("no answer")
			case "3 has a fault":
				panic("a fault")
			case "4 is never taken":
				<-ctx.Done()
				return ctx.Err()
			}
			time.Sleep(time.Millisecond)
			return nil
		}
		begun := time.Now()
		for n, what := range []string{"", "", " fails", " has a fault", " is never taken", "", ""} {
			want = append(want, fmt.Sprint(n, what))
			lines.Say(log, "Not said", 5*time.Second, fmt.Sprint(n, what), send)
		}
		if took := time.Since(begun); took != 0 {
			t.Error("they were waited for:", took)
		}
		lines.Wait()
		lines.Say(log, "Not said", 5*time.Second, "later", send)
		lines.Wait()
		if !slices.Equal(said, append(want, "later")) {
			t.Errorf("said %q", said)
		}
		if took := time.Since(begun); took != 5*time.Second+5*time.Millisecond {
			t.Error("said in", took)
		}
		for _, one := range []string{`level=WARN msg="Not said: no answer"`, `level=ERROR msg="Not said: a fault`, `level=WARN msg="Not said: context deadline exceeded"`} {
			if !strings.Contains(written.String(), one) {
				t.Errorf("not logged: %s, in %s", one, written.String())
			}
		}
	})
}
