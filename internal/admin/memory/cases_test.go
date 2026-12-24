package memory

import (
	"log/slog"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

func aStore(t *testing.T) *Store {
	return New(t.TempDir(), time.Now, func(text string) string { return text }, slog.New(slog.DiscardHandler))
}

func finding(review any, revision any) Change {
	return Change{Kind: "finding", Description: "d", Body: "b", Revision: revision, SetReview: review != nil, Review: review}
}

// The days a conclusion came from never confirm it, and a change without a review keeps the one it had.
func TestAFindingsReviewIsPartOfItsVersion(t *testing.T) {
	s := aStore(t)
	for status, held := range map[string]bool{"holds": false, "weakening": false, "too_few_days": true, "doubtful": true} {
		_, _, err := s.Save(Agent("c", nil), "none-after-"+status[:3], finding(pyjson.Obj("status", status, "new_days", 0), nil))
		if held != (err == nil) {
			t.Errorf("%s with no day after: %v", status, err)
		}
	}
	for days, held := range map[int]bool{-1: false, 1: true, mostNewDays: true, mostNewDays + 1: false} {
		review := pyjson.Obj("status", "holds", "new_days", days)
		_, err := checkedReview(review, "finding", "2026-12-24")
		if held != (err == nil) {
			t.Errorf("%d days: %v", days, err)
		}
	}
	first, _, err := s.Save(Agent("c", nil), "kept", finding(pyjson.Obj("status", "holds", "new_days", 3), nil))
	if err != nil {
		t.Fatal(err)
	}
	changed := finding(nil, first.Get("revision"))
	changed.Body = "more"
	second, _, err := s.Save(Claude("mac"), "kept", changed)
	if err != nil || second.In("review").Text("status") != "holds" {
		t.Error("after a change without one:", second.Get("review"), err)
	}
}

func TestALockedEntryIsTheOperatorsAlone(t *testing.T) {
	s := aStore(t)
	me, note := Operator("10.0.0.1"), Change{Kind: "lesson", Description: "d", Body: "b"}
	if _, _, err := s.Save(me, "mine", note); err != nil {
		t.Fatal(err)
	}
	locked, err := s.SetLock(me, "mine", true)
	if err != nil {
		t.Fatal(err)
	}
	note.Body, note.Revision = "other", locked.Get("revision")
	for who, author := range map[string]Author{"the agent": Agent("c", nil), "Claude": Claude("mac")} {
		if _, _, err := s.Save(author, "mine", note); !refuse.Is(err, refuse.NotPossible) {
			t.Error(who, "changed it:", err)
		}
	}
	if _, err := s.Forget(Agent("c", nil), "mine", locked.Get("revision"), ""); !refuse.Is(err, refuse.NotPossible) {
		t.Error("forgotten by the agent:", err)
	}
	if _, _, err := s.Save(me, "mine", note); err != nil {
		t.Error("the operator's change:", err)
	}
}

func TestAnEntryIsNotRenamedOverAnother(t *testing.T) {
	s := aStore(t)
	me, note := Operator("10.0.0.1"), Change{Kind: "lesson", Description: "d", Body: "b"}
	for _, name := range []string{"one", "two"} {
		if _, _, err := s.Save(me, name, note); err != nil {
			t.Fatal(err)
		}
	}
	taken := "two"
	note.NewName, note.Revision = &taken, int64(1)
	if _, _, err := s.Save(me, "one", note); !refuse.Is(err, refuse.NotPossible) {
		t.Error("renamed over another:", err)
	}
	if kept, err := s.Entries(""); err != nil || len(kept) != 2 {
		t.Error("entries:", len(kept), err)
	}
}

func TestOldHistoryIsPrunedAndTheEntriesStay(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	s := New(t.TempDir(), func() time.Time { return now }, func(text string) string { return text },
		slog.New(slog.DiscardHandler))
	me, note := Operator("10.0.0.1"), Change{Kind: "lesson", Description: "d", Body: "b"}
	if _, _, err := s.Save(me, "old", note); err != nil {
		t.Fatal(err)
	}
	now = now.Add(40 * 24 * time.Hour)
	if _, _, err := s.Save(me, "new", note); err != nil {
		t.Fatal(err)
	}
	removed, err := s.Prune(30)
	history, readErr := s.History(nil)
	kept, entriesErr := s.Entries("")
	if err != nil || readErr != nil || entriesErr != nil || removed != 1 || len(history) != 1 || len(kept) != 2 {
		t.Error(removed, len(history), len(kept), err, readErr, entriesErr)
	}
}
