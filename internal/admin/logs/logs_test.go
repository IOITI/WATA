package logs

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func written(t *testing.T, folder Folder, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(string(folder), file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(string(folder), file, file+".log"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

func TestTheLastEntriesOfALogAreRead(t *testing.T) {
	folder := Folder(t.TempDir())
	reference.Each(t, "entries", func(c struct {
		Content, Level, Words, Entries string
		Lines                          int
		Keys                           []string
	}) error {
		written(t, folder, "wata-admin", c.Content)
		found, err := folder.Read("wata-admin", Asked{c.Lines, c.Level, c.Words}, &logging.Secrets{})
		if err != nil {
			return err
		}
		if got := text(found.Get("entries")); got != c.Entries {
			return reference.Different(fmt.Sprintf("%q %d %s %s", c.Content, c.Lines, c.Level, c.Words), got, c.Entries)
		}
		keys := []string{}
		for key := range found.Keys() {
			keys = append(keys, key)
		}
		if !reflect.DeepEqual(keys, c.Keys) {
			return reference.Different("its keys", fmt.Sprint(keys), fmt.Sprint(c.Keys))
		}
		return nil
	})
}

func TestALogThatIsLongOrNotThere(t *testing.T) {
	folder := Folder(t.TempDir())
	none, err := folder.Read("wata-admin", Asked{Lines: 5}, &logging.Secrets{})
	if err != nil || text(none) != `{"service": "wata-admin", "exists": false, "modified_at": null, "entries": []}` {
		t.Errorf("read %s, %v", text(none), err)
	}
	if which, _, err := folder.Last("wata-admin", "x"); which != -1 || err != nil {
		t.Errorf("a mark of a log that is not there: %d, %v", which, err)
	}
	long := []byte("2026-11-26 14:30:00,123 - INFO - src - the first\n")
	for len(long) < tail+100 {
		long = append(long, "2026-11-26 14:30:01,123 - INFO - src - a line of a log that is long\n"...)
	}
	written(t, folder, "wata-admin", string(long))
	found, err := folder.Read("wata-admin", Asked{Lines: MostLines}, &logging.Secrets{})
	if err != nil {
		t.Fatal(err)
	}
	entries := found.Get("entries").([]*pyjson.Object)
	if len(entries) != MostLines || entries[0].Get("message") != "a line of a log that is long" {
		t.Errorf("read %d entries, the first %s", len(entries), text(entries[0]))
	}
	if which, _, _ := folder.Last("wata-admin", "the first"); which != -1 {
		t.Error("the beginning of a long file was read")
	}
}

func TestTheLastMarkOfAServicesLife(t *testing.T) {
	folder := Folder(t.TempDir())
	reference.Each(t, "last", func(c struct {
		Content, At string
		Texts       []string
		Which       int
	}) error {
		written(t, folder, "wata-trader-async", c.Content)
		which, at, err := folder.Last("wata-trader-async", c.Texts...)
		if got, want := fmt.Sprint(which, " ", at, " ", err), fmt.Sprint(c.Which, " ", c.At, " <nil>"); got != want {
			return reference.Different(c.Content, got, want)
		}
		return nil
	})
}

func TestTheTradesTimingsAreRead(t *testing.T) {
	today, _ := pytime.ParseDate("2026-11-26")
	reference.Each(t, "timings", func(c struct {
		Files map[string]string
		Days  int
		Found string
	}) error {
		folder := t.TempDir()
		for name, content := range c.Files {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
				return err
			}
		}
		found, err := Folder(folder).Timings(today, c.Days)
		if err != nil {
			return err
		}
		if got := text(found); got != c.Found {
			return reference.Different(fmt.Sprint(c.Files, c.Days), got, c.Found)
		}
		return nil
	})
	if none, err := Folder("nowhere").Timings(today, 3); err != nil || none.Get("summary").(*pyjson.Object).Get("trade_count") != 0 {
		t.Errorf("without a folder: %v, %v", none, err)
	}
}

func TestAPagesFailureIsSaidOnOneEntry(t *testing.T) {
	reference.Each(t, "failures", func(c struct {
		Failure Failure
		Said    string
	}) error {
		if got := c.Failure.said(); got != c.Said {
			return reference.Different(fmt.Sprint(c.Failure), got, c.Said)
		}
		return nil
	})
}

// kept is a log's handler that keeps its lines.
type kept struct{ lines *[]string }

func (k kept) Enabled(context.Context, slog.Level) bool { return true }
func (k kept) WithAttrs([]slog.Attr) slog.Handler       { return k }
func (k kept) WithGroup(string) slog.Handler            { return k }
func (k kept) Handle(_ context.Context, said slog.Record) error {
	*k.lines = append(*k.lines, said.Message)
	return nil
}

func TestALoopOfFailuresIsCutShort(t *testing.T) {
	reference.Each(t, "failing", func(c struct {
		Moments []int
		Lines   []string
	}) error {
		var lines []string
		synctest.Test(t, func(*testing.T) {
			failures, start := Failures{Log: slog.New(kept{&lines})}, time.Now()
			for i, moment := range c.Moments {
				time.Sleep(time.Until(start.Add(time.Duration(moment) * time.Millisecond)))
				failures.Record(&Failure{Source: "route", Path: fmt.Sprint("/", i+1), Name: "Error"})
			}
		})
		if !reflect.DeepEqual(lines, c.Lines) {
			return reference.Different(fmt.Sprint(c.Moments), fmt.Sprint(lines), fmt.Sprint(c.Lines))
		}
		return nil
	})
}

func TestOnlyTheServicesLogsAreKnown(t *testing.T) {
	if !Known("wata-api") || Known("../secrets") || Known("") {
		t.Error("another file is taken for a service's log")
	}
}
