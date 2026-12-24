package dayindicator

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// A day of a paper run is drawn from what the rule's signals and its history say it ran, and a Pine run's from the copies it
// kept, each as its pin says.
func TestTheDayOfARunIsDrawnFromWhatItRan(t *testing.T) {
	reference.Each(t, "parts", func(c struct {
		Files                     map[string]string
		Day, Parts, Refused, Said string
	}) error {
		root := t.TempDir()
		for name, content := range c.Files {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				return err
			}
		}
		folder := filepath.Join(root, "ta")
		scripts := pine.NewScripts(folder)
		source := Source{Scripts: scripts, Rules: pine.NewRules(scripts), History: rulehistory.New(folder, slog.New(slog.DiscardHandler))}
		day, err := pytime.ParseDate(c.Day)
		if err != nil {
			return err
		}
		found, err := source.Run(filepath.Join(root, "run"), day)
		if c.Refused != "" {
			kind := map[string]refuse.Kind{"InvalidRequest": refuse.Invalid, "NotPossible": refuse.NotPossible}[c.Refused]
			if err == nil || !refuse.Is(err, kind) || err.Error() != c.Said {
				got := "drawn"
				if err != nil {
					got = err.Error()
				}
				return reference.Different("refused", got, c.Refused+": "+c.Said)
			}
			return nil
		}
		if err != nil {
			return reference.Different("drawn", err.Error(), c.Parts)
		}
		var script any
		if found.Script != nil {
			script = found.Script
		}
		var chart any
		if found.Chart != nil {
			chart = found.Chart
		}
		got := string(pyjson.MustMarshal(pyjson.Obj(
			"kind", found.Kind, "script", script, "libraries", found.Libraries, "inputs", found.Inputs, "inputs_version", found.InputsVersion,
			"alerts", found.Alerts, "chart", chart, "begin", found.Begin, "end", found.End, "history_days", found.HistoryDays,
			"restart_time", found.RestartTime, "exact", found.Exact, "notes", found.Notes,
		), pyjson.Style{SortKeys: true, Unicode: true}))
		if got != c.Parts {
			return reference.Different("the parts", got, c.Parts)
		}
		return nil
	})
}
