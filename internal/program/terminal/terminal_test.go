package terminal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func typed(t *testing.T, text string) *os.File {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { read.Close(); write.Close() })
	if _, err := write.WriteString(text); err != nil {
		t.Fatal(err)
	}
	write.Close()
	return read
}

func TestEachSecretIsALineAndNothingOfItIsWritten(t *testing.T) {
	var wrong bytes.Buffer
	ask := &Asker{In: typed(t, "a made-up one \n\nlast"), Wrong: &wrong}
	for _, want := range []string{"a made-up one ", "", "last"} {
		if got, err := ask.Secret(t.Context()); got != want || err != nil {
			t.Errorf("%q, %v: %q was typed", got, err, want)
		}
	}
	if _, err := ask.Secret(t.Context()); !errors.Is(err, ErrEnd) {
		t.Errorf("at the end: %v", err)
	}
	if said := wrong.String(); !strings.Contains(said, "Password input may be echoed") || strings.Contains(said, "made-up") {
		t.Errorf("said %q", said)
	}
}

func TestAnInterruptionEndsTheWait(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer write.Close()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var wrong bytes.Buffer
	if _, err := (&Asker{In: read, Wrong: &wrong}).Secret(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}
