package admin

import (
	"log/slog"
	"testing"
	"time"

	agents "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Concluding says which of the next hypotheses the research queue took: those filed under the task are queued, the others
// (a full queue takes none) are not.
func TestAConclusionSaysWhichHypothesesTheQueueTook(t *testing.T) {
	root := t.TempDir()
	now := func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) }
	settings, err := agents.SettingsFrom(pyjson.Obj("max_task_usd", 20.0, "max_task_backtests", int64(6), "max_task_hours", int64(12)))
	if err != nil {
		t.Fatal(err)
	}
	agent := conversations.New(conversations.Config{
		Settings: settings,
		Store:    store.New(root, slog.New(slog.DiscardHandler)),
		Redact:   func(text string) string { return text },
		Publish:  func(string, *pyjson.Object) {},
		Now:      now, Log: slog.New(slog.DiscardHandler),
	})
	waiting := queue.New(root, now)
	// What the routines do once a task ends, the queue having room for the first alone.
	agent.OnTaskEnded(func(id string, _ *pyjson.Object) error {
		_, _, err := waiting.Add(pyjson.Obj("title", "First", "hypothesis", "H", "family", "stops"),
			queue.Filed{By: "claude", Conversation: id, Today: pytime.DateOf(now())})
		return err
	})
	tasks := claudesTasks{agent: agent, queue: waiting}
	made, err := tasks.New(t.Context(), tools.NewTask{Goal: "Reach it.", Backtests: int64(1), Hours: int64(1), Via: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	hypothesis := func(title string) any {
		return pyjson.Obj("title", title, "hypothesis", "It holds on later days", "family", "stops")
	}
	done, err := tasks.Done(made.Text("id"), tools.Ending{Conclusion: "Not yet.", Via: "desk",
		NextHypotheses: []any{hypothesis("First"), hypothesis("Second")}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(pyjson.MustMarshal([]any{done.Get("queued"), done.Get("not_queued")}, pyjson.Style{})); got != `[["First"], ["Second"]]` {
		t.Error(got)
	}
}
