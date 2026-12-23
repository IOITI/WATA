package experiments

import (
	"os"
	"path/filepath"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// LockBox is the days kept out of every run until a candidate's final check.
type LockBox struct {
	From  pytime.Date
	To    *pytime.Date // nil: every day after From
	SetAt any          // a text, or nil
	SetBy any          // a text, or nil
}

// Object is the lock box as it is answered.
func (b *LockBox) Object() *pyjson.Object {
	var to any
	if b.To != nil {
		to = b.To.String()
	}
	return pyjson.Obj("from", b.From.String(), "to", to, "set_at", b.SetAt, "set_by", b.SetBy)
}

// LockBox gives the days kept out, nil when there is no lock box (or its file cannot be read).
func (j *Journal) LockBox() *LockBox {
	found, err := jsonfile.Object(j.lockboxPath)
	if err != nil {
		return nil
	}
	day := func(value any) (pytime.Date, bool) {
		text, is := value.(string)
		if !is {
			return pytime.Date{}, false
		}
		parsed, err := pytime.ParseDate(text)
		return parsed, err == nil
	}
	first, ok := day(found.Get("from"))
	if !ok {
		return nil
	}
	box := &LockBox{From: first, SetAt: found.Get("set_at"), SetBy: found.Get("set_by")}
	if value := found.Get("to"); value != nil {
		last, ok := day(value)
		if !ok {
			return nil
		}
		box.To = &last
	}
	return box
}

// SetLockBox keeps the days from first to last (nil: every day after) out. onlyWider: the lock box may only grow (an
// agent's change), never give back a day it held.
func (j *Journal) SetLockBox(first pytime.Date, last *pytime.Date, setBy *string, onlyWider bool) (*LockBox, error) {
	if last != nil && last.Before(first) {
		return nil, refuse("The lock box ends before it starts")
	}
	if current := j.LockBox(); onlyWider && current != nil {
		keepsEnd := last == nil || current.To != nil && !last.Before(*current.To)
		if first.After(current.From) || !keepsEnd {
			ending := "every day after"
			if current.To != nil {
				ending = current.To.String()
			}
			return nil, refuse("The lock box holds %s to %s: it may only grow, the operator alone can move or open it",
				current.From, ending)
		}
	}
	var to any
	if last != nil {
		to = last.String()
	}
	record := pyjson.Obj("from", first.String(), "to", to, "set_at", j.stamp())
	if setBy != nil {
		record.Set("set_by", *setBy)
	}
	if err := os.MkdirAll(filepath.Dir(j.lockboxPath), 0o755); err != nil { //nolint:gosec // as Python makes it
		return nil, err
	}
	if err := jsonfile.Write(j.lockboxPath, record, pyjson.Style{}); err != nil {
		return nil, err
	}
	return j.LockBox(), nil
}

// ClearLockBox opens the lock box.
func (j *Journal) ClearLockBox() { _ = os.Remove(j.lockboxPath) }

// InLockBox says whether a period holds a day of the lock box.
func (j *Journal) InLockBox(first, last pytime.Date) bool {
	box := j.LockBox()
	return box != nil && !last.Before(box.From) && (box.To == nil || !first.After(*box.To))
}
