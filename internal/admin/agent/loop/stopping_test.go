package loop

import (
	"bytes"
	"context"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
)

// Python cancels the request at the await: nothing of its opening is written, and it is made again at the next start.
func TestAnOpeningCutByAStopIsNotKept(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	run := aRun(t, &answers{}, &scripted{}, &bytes.Buffer{})
	run.Opening = &Opening{
		Prompt: "Why?", Attached: []*pyjson.Object{pyjson.Obj("kind", "day", "id", "2026-12-22")},
		Shared: func(context.Context, Session, *pyjson.Object, int) (string, []Picture, error) {
			stop()
			return "(not read: stopped)", nil, nil
		},
	}
	_ = run.open(ctx, nil)
	lines, err := run.Store.Read(run.Conversation, store.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 0 {
		t.Errorf("%d message(s) were kept", len(lines))
	}
}
