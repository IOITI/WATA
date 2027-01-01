package releases

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*pyjson.Object)
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// answer is what a function of Python's gave, or what it raised.
func answer(value any, err error) *pyjson.Object {
	var crash *deploy.Crash
	switch {
	case errors.As(err, &crash):
		return pyjson.Obj("error", crash.Kind+": "+crash.Said)
	case refuse.Is(err, refuse.NotPossible):
		return pyjson.Obj("error", "ReleaseRefused: "+err.Error())
	case err != nil:
		return pyjson.Obj("error", err.Error())
	}
	return pyjson.Obj("want", value)
}

func orNone(found *pyjson.Object) any {
	if found == nil {
		return nil
	}
	return found
}

func TestTheMessagesAreTheConsoles(t *testing.T) {
	reference.Each(t, "messages", func(c struct {
		Apply   string `json:"apply"`
		Said    string `json:"said"`
		Cleanup string `json:"cleanup"`
		Cleaned string `json:"cleaned"`
	}) error {
		if got := outcome(object(t, c.Apply)); got != c.Said {
			return reference.Different(c.Apply, got, c.Said)
		}
		if got := cleanup(object(t, c.Cleanup)); got != c.Cleaned {
			return reference.Different(c.Cleanup, got, c.Cleaned)
		}
		return nil
	})
}

func TestWhatTheConsoleMakesOfAStatus(t *testing.T) {
	reference.Each(t, "releases", func(c struct {
		Now        reference.Float   `json:"now"`
		Status     string            `json:"status"`
		Requests   map[string]string `json:"requests"`
		Config     string            `json:"config"`
		Announced  *string           `json:"announced"`
		Containers *[]string         `json:"containers"`
		Force      bool              `json:"force"`
		Asked      string            `json:"asked"`
		Made       string            `json:"made"`
		News       string            `json:"news"`
		After      *string           `json:"after"`
	}) error {
		folder := t.TempDir()
		now := pytime.FromTimestamp(float64(c.Now), time.UTC)
		r := &Releases{
			StatusFile: filepath.Join(folder, "status.json"), Folder: folder, ConfigPath: filepath.Join(folder, "config.json"),
			Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
		}
		files := map[string]string{"status.json": c.Status, "config.json": c.Config}
		for name, text := range c.Requests {
			files["requests/"+name] = text
		}
		if c.Announced != nil {
			files["announced.json"] = *c.Announced
		}
		for name, text := range files {
			if err := errors.Join(os.MkdirAll(filepath.Join(folder, "requests"), 0o755), os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600)); err != nil {
				return err
			}
		}

		var asked *pyjson.Object
		var err error
		if by := object(t, c.Asked).In("want").Text("asked_by"); c.Containers != nil {
			asked, err = r.Ask(*c.Containers, c.Force, by)
		} else {
			asked, err = r.AskCleanup(by)
		}
		got := answer(orNone(asked), err)
		if id := asked.Text("id"); err == nil {
			path := filepath.Join(folder, "requests", id+".json")
			text, err := os.ReadFile(path)
			if err := errors.Join(err, os.Remove(path)); err != nil {
				return err
			}
			asked.Delete("id")
			if len(id) != 32 {
				t.Errorf("a request is named %q", id)
			}
			got.Set("written", strings.ReplaceAll(string(text), id, "<id>"))
		}
		if written(got) != c.Asked {
			return reference.Different("what is asked of "+c.Status, written(got), c.Asked)
		}

		status := object(t, c.Status)
		made := pyjson.Obj(
			"summary", answer(orNone(r.Summary()), nil), "applying", answer(orNone(r.Applying(status)), nil),
			"waiting", answer(slices.Collect(Waiting(status).Keys()), nil), "cleanup", answer(orNone(r.CleanupWaiting(status)), nil))
		if written(made) != c.Made {
			return reference.Different("what waits by "+c.Status, written(made), c.Made)
		}

		messages := []string{}
		r.Publish = func(string, *pyjson.Object) {}
		r.Notify = func(_ context.Context, text string) error { messages = append(messages, text); return nil }
		if err := r.look(t.Context()); err != nil {
			return err
		}
		if got := written(answer(messages, nil)); got != c.News {
			return reference.Different("the news of "+c.Status, got, c.News)
		}
		after, err := os.ReadFile(filepath.Join(folder, "announced.json"))
		if c.After == nil {
			if !os.IsNotExist(err) {
				return reference.Different("what is remembered", string(after), "nothing")
			}
			return nil
		}
		if string(after) != *c.After {
			return reference.Different("what is remembered of "+c.Status, string(after), *c.After)
		}
		return nil
	}, reference.Renamed{Was: "watadeploy status on the server says what runs", Is: "watastatus on the server says what runs"})
}
