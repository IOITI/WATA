package queue

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// A tired family's hypothesis goes after a younger one of the agent's; a conversation files a hypothesis once; a task
// that did not finish leaves its hypothesis waiting again.
func TestWhatTheQueueDoesOfAHypothesis(t *testing.T) {
	item := func(family, created string) *pyjson.Object {
		return pyjson.Obj("state", Waiting, "by", "agent", "family", family, "created_at", created)
	}
	ordered := Ordered([]*pyjson.Object{item("tired", "1"), item("fresh", "2")}, map[string]bool{"tired": true})
	if ordered[0].Get("family") != "fresh" {
		t.Error("the tired family first")
	}
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	q := New(t.TempDir(), func() time.Time { return now })
	add := func() *pyjson.Object {
		_, added, err := q.Add(pyjson.Obj("title", "T", "hypothesis", "H", "family", "f"),
			Filed{By: "agent", Conversation: "20261019-120000-abcdef", Today: pytime.DateOf(now)})
		if err != nil {
			t.Fatal(err)
		}
		return added
	}
	id := add().Text("id")
	if add().Text("id") != id || len(q.read()) != 1 {
		t.Error("filed twice")
	}
	if _, err := q.Take(id, "20261019-130000-abcdef"); err != nil {
		t.Fatal(err)
	}
	settled, err := q.Settle("20261019-130000-abcdef", Settled{})
	if err != nil || settled.Get("state") != Waiting || settled.Get("conversation") != nil || q.Next(nil) == nil {
		t.Error(settled, err)
	}
}
