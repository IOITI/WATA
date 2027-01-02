package forward

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
)

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// inPython is a text of the Go in the words of the Python's answers.
func inPython(text string) string { return reference.Spaced(reference.Uncounted(text)) }

func TestPythonSaysTheSameOfACheck(t *testing.T) {
	reference.Each(t, "said", func(c struct{ Entry, Judgement, Ended, Said string }) error {
		entry := read(t, c.Entry).(*pyjson.Object)
		judgement, _ := read(t, c.Judgement).(*pyjson.Object)
		if got := inPython(SaidLine(entry, judgement, c.Ended)); got != c.Said {
			return reference.Different(c.Entry+" "+c.Judgement+" "+c.Ended, got, c.Said)
		}
		return nil
	})
}

func TestPythonDrawsTheSamePath(t *testing.T) {
	reference.Each(t, "results", func(c struct{ Trades, Results, Path, Day, Next string }) error {
		trades := []*pyjson.Object{}
		for _, one := range read(t, c.Trades).([]any) {
			trades = append(trades, one.(*pyjson.Object))
		}
		results, path, err := Results(trades)
		if err != nil {
			return err
		}
		if results == nil {
			results = []float64{}
		}
		if path == nil {
			path = []any{}
		}
		for _, pair := range [][2]string{{written(results), written(read(t, c.Results))}, {written(path), written(read(t, c.Path))}} {
			if pair[0] != pair[1] {
				return reference.Different(c.Trades, pair[0], pair[1])
			}
		}
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		if got := nextWeekday(day).String(); got != c.Next {
			return reference.Different(c.Day, got, c.Next)
		}
		return nil
	})
}

func TestPythonAsksTheSameChecksTonight(t *testing.T) {
	reference.Each(t, "due", func(c struct {
		Now, Config, Box, States, Checks string
		Due                              []string
	}) error {
		folder := t.TempDir()
		write := func(name, content string) {
			path := filepath.Join(folder, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("config.json", c.Config)
		write("_research/forward/checks.json", c.Checks)
		if c.Box != "null" {
			write("_research/lockbox.json", c.Box)
		}
		for run, state := range read(t, c.States).(*pyjson.Object).All() {
			write("runs/"+run+"/status.json", written(pyjson.Obj("state", state)))
			write("runs/"+run+"/request.json", "{}")
		}
		now, err := time.Parse(time.RFC3339, c.Now)
		if err != nil {
			return err
		}
		config := filepath.Join(folder, "config.json")
		checks := &Checks{
			Runs:    backtests.New(backtests.Options{Folder: folder, Config: config, Log: slog.New(slog.DiscardHandler)}),
			Journal: experiments.Server(folder), ConfigPath: config, Log: slog.New(slog.DiscardHandler),
		}
		found, err := checks.due(now)
		if err != nil {
			return err
		}
		ids := []string{}
		for _, entry := range found {
			ids = append(ids, entry.Text("id"))
		}
		if !slices.Equal(ids, c.Due) {
			return reference.Different(c.Now+" "+c.Box+" "+c.States+" "+c.Checks, ids, c.Due)
		}
		return nil
	})
}
