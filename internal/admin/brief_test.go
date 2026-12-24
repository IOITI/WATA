package admin

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agents "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/conversations"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/admin/queue"
	"github.com/IOITI/wata/internal/admin/routines"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A research task is told its family's record from the journal, the queue's next and what its routine's task before
// concluded.
func TestATasksBriefIsReadFromTheJournalTheQueueAndTheTaskBefore(t *testing.T) {
	root := t.TempDir()
	now := func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) }
	settings, err := agents.SettingsFrom(pyjson.Obj("max_task_usd", 20.0, "max_task_backtests", int64(6), "max_task_hours", int64(12)))
	if err != nil {
		t.Fatal(err)
	}
	agent := conversations.New(conversations.Config{Settings: settings, Store: store.New(root, slog.New(slog.DiscardHandler)),
		Redact: func(text string) string { return text }, Publish: func(string, *pyjson.Object) {}, Now: now,
		Log: slog.New(slog.DiscardHandler)})
	tasks := claudesTasks{agent: agent, queue: queue.New(root, now)}
	before, err := tasks.New(t.Context(), tools.NewTask{Goal: "Reach it.", Backtests: int64(1), Hours: int64(1), Via: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Done(before.Text("id"), tools.Ending{Conclusion: "Nothing held.", NextSteps: "The gap.", Via: "desk"}); err != nil {
		t.Fatal(err)
	}
	c := &console{}
	c.journal = experiments.Open(filepath.Join(root, "journal.jsonl"), filepath.Join(root, "lockbox.json"), now)
	c.queue = tasks.queue
	if _, err := c.journal.New(experiments.Opening{Title: "Open block", Hypothesis: "H", Family: "kernel"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.queue.Add(pyjson.Obj("title", "Gap fill", "hypothesis", "h", "family", "gaps"),
		queue.Filed{By: queue.Operator, Today: pytime.DateOf(now())}); err != nil {
		t.Fatal(err)
	}
	written := `[{"id":"r0a1b2c3d","runs":[{"conversation":"c-now"},{"conversation":"` + before.Text("id") + `"}]}]`
	if err := os.WriteFile(filepath.Join(root, "routines.json"), []byte(`{"routines":`+written+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := pyjson.Obj("id", "c-now", "task", pyjson.Obj("by", "routine:r0a1b2c3d", "hypothesis", pyjson.Obj("family", "kernel")))
	said, err := c.researchBrief(t.Context(), meta, &routines.Routines{Store: routines.NewStore(root, now)}, agent)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Its family, “kernel”: 0 trials, 0 kept of 1.",
		"The last task of this routine concluded: “Nothing held.” Its next steps: “The gap.”", "“Gap fill” (“gaps”, the operator)"} {
		if !strings.Contains(said, want) {
			t.Error("not said:", want, "\n"+said)
		}
	}
}
