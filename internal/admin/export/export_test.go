package export

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func deref(text *string) string {
	if text == nil {
		return "(none)"
	}
	return *text
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	read, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return read.(*pyjson.Object)
}

func TestTheSettingsKeptAreThosePythonKept(t *testing.T) {
	reference.Each(t, "snapshot", func(c struct{ Config, Snapshot string }) error {
		config := object(t, c.Config)
		before := written(config)
		if got := written(snapshot(config)); got != c.Snapshot {
			at := 0
			for at < len(got) && at < len(c.Snapshot) && got[at] == c.Snapshot[at] {
				at++
			}
			return reference.Different("from the difference on", got[max(0, at-100):min(len(got), at+100)], c.Snapshot[max(0, at-100):min(len(c.Snapshot), at+100)])
		}
		if written(config) != before {
			t.Fatal("the configuration was changed")
		}
		return nil
	})
}

func TestTheSwitchAndTheDaysDueAreAsPythons(t *testing.T) {
	reference.Each(t, "status", func(c struct {
		Config, Saved, Refused, After, Kept *string
		Now, Status                         string
		Days                                map[string][]string
		Enabled                             *bool
		KeepDays                            *int64 `json:"keep_days"`
		Due, Left                           []string
	}) error {
		folder := t.TempDir()
		config := filepath.Join(folder, "config.json")
		if c.Config != nil {
			put(t, config, *c.Config)
		}
		settingsPath := filepath.Join(folder, "research", "settings.json")
		if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if c.Saved != nil {
			put(t, settingsPath, *c.Saved)
		}
		for name, files := range c.Days {
			for _, one := range files {
				put(t, filepath.Join(folder, "research", "days", name, one), string(make([]byte, len(one))))
			}
		}
		now, err := time.Parse(time.RFC3339, c.Now)
		if err != nil {
			t.Fatal(err)
		}
		export := &Export{Prices: folder, ConfigPath: config, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Now: func() time.Time { return now.UTC() }}
		said := deref(c.Config) + deref(c.Saved) + c.Now + fmt.Sprint(c.Days)
		if got := written(export.Status()); got != c.Status {
			return reference.Different(said, got, c.Status)
		}
		due := []string{}
		for _, day := range export.due(export.now()) {
			due = append(due, day.String())
		}
		if !slices.Equal(due, c.Due) {
			return reference.Different(said, due, c.Due)
		}
		after, err := export.Update(c.Enabled, c.KeepDays)
		switch {
		case err != nil && (c.Refused == nil || err.Error() != *c.Refused):
			return reference.Different(said, err.Error(), c.Refused)
		case err == nil && (c.After == nil || written(after) != *c.After):
			return reference.Different(said, written(after), c.After)
		}
		kept := c.Saved
		if found, err := os.ReadFile(settingsPath); err == nil {
			text := string(found)
			kept = &text
		}
		if deref(kept) != deref(c.Kept) {
			return reference.Different(said, deref(kept), deref(c.Kept))
		}
		export.prune(export.now())
		left := []string{}
		if entries, err := os.ReadDir(filepath.Join(folder, "research", "days")); err == nil {
			for _, entry := range entries {
				left = append(left, entry.Name())
			}
		}
		if !slices.Equal(left, c.Left) {
			return reference.Different(said+fmt.Sprint(c.KeepDays), left, c.Left)
		}
		return nil
	})
}
