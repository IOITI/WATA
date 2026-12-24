package daynotes_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

var (
	answered = regexp.MustCompile(`"id": "n[0-9a-f]{8}"`)
	kept     = regexp.MustCompile(`"id":"n[0-9a-f]{8}"`)
)

func text(value any) string {
	found, _ := value.(string)
	return found
}

func strings(value any) []string {
	list, is := value.([]any)
	if !is {
		return nil
	}
	found := []string{}
	for _, one := range list {
		found = append(found, text(one))
	}
	return found
}

func day(t *testing.T, value any) *pytime.Date {
	if value == nil {
		return nil
	}
	found, err := pytime.ParseDate(text(value))
	if err != nil {
		t.Fatal(err)
	}
	return &found
}

func said(value any, err error) string {
	if err != nil {
		return "refused: " + err.Error()
	}
	return answered.ReplaceAllString(string(pyjson.MustMarshal(value, pyjson.Style{})), `"id": "n"`)
}

func TestNotes(t *testing.T) {
	secrets := &logging.Secrets{}
	reference.Each(t, "notes", func(c struct{ Steps, File, Days string }) error {
		folder := t.TempDir()
		notes := daynotes.New(folder, secrets.Redact, func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) })
		path := filepath.Join(folder, "notes.jsonl")
		steps, err := pyjson.UnmarshalString(c.Steps)
		if err != nil {
			return err
		}
		for _, one := range steps.([]any) {
			step := one.(*pyjson.Object)
			var got string
			switch {
			case step.Has("add"):
				n := step.In("add")
				found, err := notes.Add(daynotes.Note{
					By: text(n.Get("by")), Day: *day(t, n.Get("day")), Window: text(n.Get("window")),
					Causes: strings(n.Get("causes")), Text: text(n.Get("text")), Runs: strings(n.Get("runs")),
					Experiment: text(n.Get("experiment")), Task: text(n.Get("task")),
				})
				got = said(found, err)
			case step.Has("line"):
				file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
				if err != nil {
					return err
				}
				_, _ = file.WriteString(text(step.Get("line")) + "\n")
				_ = file.Close()
				continue
			default:
				q := step.In("read")
				offset, _ := pyjson.Whole(q.Get("offset"))
				limit, _ := pyjson.Whole(q.Get("limit"))
				query := daynotes.Query{
					First: day(t, q.Get("first")), Last: day(t, q.Get("last")), Days: strings(q.Get("days")),
					Offset: int(offset), Limit: int(limit),
				}
				if q.Get("cause") != nil {
					query.Cause = new(text(q.Get("cause")))
				}
				found, err := notes.Read(query)
				got = said(found, err)
			}
			if want := text(step.Get("answer")); got != want {
				return reference.Different(string(pyjson.MustMarshal(step, pyjson.Style{}))[:200], got, want)
			}
		}
		content, _ := os.ReadFile(path)
		if got := kept.ReplaceAllString(string(content), `"id":"n"`); got != c.File {
			return reference.Different("the file", got, c.File)
		}
		ofDays, err := notes.OfDays([]string{"2026-11-03", "2026-11-04"})
		if err != nil {
			return err
		}
		counts := &pyjson.Object{}
		var days []string
		for d := range ofDays {
			days = append(days, d)
		}
		slices.Sort(days)
		for _, d := range days {
			counts.Set(d, len(ofDays[d]))
		}
		if got := string(pyjson.MustMarshal(counts, pyjson.Style{})); got != c.Days {
			return reference.Different("the days", got, c.Days)
		}
		return nil
	})
}
