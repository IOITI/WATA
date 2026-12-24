package conversations

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/pyjson"
)

// A conversation opens with the memory's list, and a later request with what others changed since, never its own.
func TestWhatARequestIsToldOfTheMemory(t *testing.T) {
	a := tend(t)
	kept := memory.New(a.root, time.Now, func(text string) string { return text }, slog.New(slog.DiscardHandler))
	a.Memory = kept
	id := a.task(t)
	save := func(author memory.Author, name string) {
		t.Helper()
		if _, _, err := kept.Save(author, name, memory.Change{Kind: "lesson", Description: "R60 is 6 points", Body: "B."}); err != nil {
			t.Fatal(err)
		}
	}
	said := func(request int, starts string, holds, lacks []string) {
		t.Helper()
		text, seq, err := a.memorySaid(id, request)
		if err != nil || !strings.HasPrefix(text, starts) {
			t.Fatal(text, err)
		}
		for _, part := range holds {
			if !strings.Contains(text, part) {
				t.Error("missing", part, "in", text)
			}
		}
		for _, part := range lacks {
			if strings.Contains(text, part) {
				t.Error("said", part, "in", text)
			}
		}
		if _, err := a.Store.UpdateMeta(id, pyjson.Obj("memory_seq", seq)); err != nil {
			t.Fatal(err)
		}
	}
	operator := memory.Operator("10.8.0.2")
	save(operator, "answer-short")
	// Its first request since it has a memory, whichever it is.
	said(1, "Your memory, 1 entry", []string{"answer-short"}, nil)
	save(memory.Agent(id, nil), "own-note")
	save(operator, "range-ticks")
	if _, err := kept.SetPause(operator, true); err != nil {
		t.Fatal(err)
	}
	said(2, "Your memory changed since your last request:", []string{"the operator saved range-ticks", "paused"}, []string{"own-note"})
	if text, _, err := a.memorySaid(id, 3); err != nil || text != "" {
		t.Error(text, err)
	}
	said(0, "Your memory, 3 entries", []string{"own-note"}, nil)
}
