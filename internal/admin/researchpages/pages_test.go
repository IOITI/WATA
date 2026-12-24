package researchpages

import (
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// The lock box is the operator's to move and to clear; a day without a start, or an end before it, is refused.
func TestTheOperatorsLockBox(t *testing.T) {
	folder := t.TempDir()
	p := &Pages{Journal: experiments.Open(filepath.Join(folder, "experiments.jsonl"), filepath.Join(folder, "lockbox.json"), nil)}
	day := func(text string) *pytime.Date {
		d, err := pytime.ParseDate(text)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	put := func(start, end *pytime.Date) (*pyjson.Object, error) {
		var in lockboxAsked
		in.Body.Start, in.Body.End = start, end
		said, err := p.lockbox(nil, &in)
		if err != nil {
			return nil, err
		}
		return said.(*pyjson.Object).In("lockbox"), nil
	}
	moved, err := put(day("2026-10-16"), nil)
	if err != nil || moved.Text("from") != "2026-10-16" || moved.Get("to") != nil || moved.Text("set_by") != "operator" {
		t.Fatal(moved, err)
	}
	for said, asked := range map[string][2]*pytime.Date{
		"A lock box starts on a day":         {nil, day("2026-10-16")},
		"The lock box ends before it starts": {day("2026-10-16"), day("2026-10-15")},
	} {
		if _, err := put(asked[0], asked[1]); err == nil || err.Error() != said {
			t.Error(said, err)
		}
	}
	if p.Journal.LockBox() == nil {
		t.Error("cleared by a refusal")
	}
	if cleared, err := put(nil, nil); err != nil || cleared != nil || p.Journal.LockBox() != nil {
		t.Error(cleared, err)
	}
}
