package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// Python handles Docker's stop only once the engine is built: one told to stop while it starts ends without a word.
func TestAStopWhileItStartsIsNoStartupError(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	said := &bytes.Buffer{}
	if err := over(ctx, slog.New(slog.NewTextHandler(said, nil)), nil, errors.New("context canceled")); err != nil {
		t.Error(err)
	}
	if strings.Contains(said.String(), "Unhandled startup error") {
		t.Error(said.String())
	}
}
