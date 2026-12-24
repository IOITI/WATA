package teller

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

type nothingAsked struct{ Agent }

func (nothingAsked) WaitingQuestions(context.Context) ([]*pyjson.Object, error) {
	return []*pyjson.Object{pyjson.Obj("conversation", "c1", "asked_at", "2026-12-23T10:00:00Z", "title", "A", "question", "B?")}, nil
}

// Python cancels the teller at the admin's stop: a message cut then has not failed to be said.
func TestAMessageCutByTheStopIsNotSaidToHaveFailed(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	said := &bytes.Buffer{}
	sent := 0
	teller := New(t.TempDir(), func(ctx context.Context, _ string) error {
		sent++
		stop()
		return ctx.Err()
	}, time.Now, func(text string) string { return text }, slog.New(slog.NewTextHandler(said, nil)))
	teller.Read(nothingAsked{})
	if _, err := teller.Add(Note{Kind: Line, Text: "a line"}); err != nil {
		t.Fatal(err)
	}
	_, _ = teller.TellDue(ctx) // the question is cut
	_, _ = teller.tellNotes(ctx)
	if sent != 2 {
		t.Fatalf("%d messages were tried", sent)
	}
	if strings.Contains(said.String(), "could not be said") {
		t.Error(said.String())
	}
	if len(teller.Notes()) != 1 {
		t.Error("the note is not kept for the next start")
	}
}
