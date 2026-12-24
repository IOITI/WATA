package tools

// How the tools' answers are made small enough to read: numbers to six significant digits but never fewer than three
// decimals (an index's price keeps its thousandths), long lists a page at a time, tables as CSV when they are meant for a
// file, and the lock box's days refused.

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	defaultPage = 50
	mostOfPage  = 500
	utcSecond   = "2006-01-02T15:04:05Z"
)

// compacted is the same data with every float to six significant digits, three decimals at least, a moment as a time of
// UTC and a day as its text. What it is given is left as it is.
func compacted(value any) any {
	switch value := value.(type) {
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil
		}
		if math.Abs(value) < 1000 {
			six, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'g', 6, 64), 64)
			return six
		}
		return pynum.Round(value, 3)
	case *float64:
		if value == nil {
			return nil
		}
		return compacted(*value)
	case *pyjson.Object:
		if value == nil {
			return nil
		}
		object := &pyjson.Object{}
		for key, item := range value.All() {
			object.Set(key, compacted(item))
		}
		return object
	case []any:
		return compactedList(value)
	case []*pyjson.Object:
		return compactedList(value)
	case []string:
		return compactedList(value)
	case time.Time:
		return value.UTC().Format(utcSecond)
	case pytime.Date:
		return value.String()
	}
	return value
}

func compactedList[T any](values []T) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = compacted(value)
	}
	return list
}

func compactedObject(value *pyjson.Object) *pyjson.Object { return compacted(value).(*pyjson.Object) }

// isoMoment is a moment of epoch seconds as a time of UTC, nil for none.
func isoMoment(epoch any) any {
	seconds, is := pyjson.Real(epoch)
	if !is {
		return nil
	}
	return time.Unix(int64(math.Floor(seconds)), 0).UTC().Format(utcSecond)
}

// pageOf is a page of a list, with where the next one starts (null: there is no more).
func pageOf[T any](items []T, offset, limit int64) (*pyjson.Object, error) {
	if offset < 0 || limit < 1 || limit > mostOfPage {
		return nil, refuse.NotPossiblef("A page starts at 0 or after and holds 1 to %d rows", mostOfPage)
	}
	total := int64(len(items))
	from := min(offset, total)
	chosen := items[from:min(total, from+limit)]
	var next any
	if following := offset + int64(len(chosen)); following < total {
		next = following
	}
	list := make([]any, len(chosen))
	for i, one := range chosen {
		list[i] = one
	}
	return pyjson.Obj("total", total, "offset", offset, "items", list, "next_offset", next), nil
}

// csvText is a table as CSV, its first line the columns, written as Python's writer writes it.
func csvText(columns []string, rows [][]any) string {
	var b strings.Builder
	line := func(cells []any) {
		for i, cell := range cells {
			if i > 0 {
				b.WriteByte(',')
			}
			text := ""
			if cell = compacted(cell); cell != nil {
				text = pytext.Str(cell)
			}
			switch {
			case strings.ContainsAny(text, ",\"\r\n"):
				b.WriteString(`"` + strings.ReplaceAll(text, `"`, `""`) + `"`)
			case text == "" && len(cells) == 1: // a line of one empty cell would read as no line
				b.WriteString(`""`)
			default:
				b.WriteString(text)
			}
		}
		b.WriteByte('\n')
	}
	header := make([]any, len(columns))
	for i, one := range columns {
		header[i] = one
	}
	line(header)
	for _, row := range rows {
		line(row)
	}
	return b.String()
}

// periodOf is the days asked for, the last the first when none is given.
func periodOf(first pytime.Date, last *pytime.Date, longest int) (pytime.Date, pytime.Date, error) {
	end := first
	if last != nil {
		end = *last
	}
	if end.Before(first) {
		return first, end, refuse.NotPossiblef("The period ends before it starts")
	}
	if end.Sub(first) >= longest {
		return first, end, refuse.NotPossiblef("A period of %d days at most here", longest)
	}
	return first, end, nil
}

// lockBox is what the tools need of the experiment journal to keep off the lock box.
type lockBox interface {
	InLockBox(first, last pytime.Date) bool
	LockBox() *experiments.LockBox
}

// refuseLockBox: the lock box's days are looked at only by a backtest asked for as a candidate's final check.
func refuseLockBox(journal lockBox, first, last pytime.Date) error {
	if !journal.InLockBox(first, last) {
		return nil
	}
	box := journal.LockBox()
	days := "from " + box.From.String() + " on"
	if box.To != nil {
		days = "from " + box.From.String() + " to " + box.To.String()
	}
	return refuse.NotPossiblef("The days %s are the lock box: they are looked at only by a backtest asked for as a "+
		"candidate's final check (backtest_start with lockbox_final)", days)
}
