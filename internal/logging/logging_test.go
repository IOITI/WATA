package logging

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestALineIsCleanedAsPythonCleansIt(t *testing.T) {
	type question struct {
		Values map[string]string `json:"values"`
		Text   string            `json:"text"`
		Want   string            `json:"want"`
	}
	reference.Each(t, "redacted", func(c question) error {
		var secrets Secrets
		for name, value := range c.Values {
			secrets.Register(name, value)
		}
		if got := secrets.Redact(c.Text); got != c.Want {
			return reference.Different(c.Text, got, c.Want)
		}
		return nil
	})
}

func TestAValueReplacedOrTakenAwayIsNoSecretAnyMore(t *testing.T) {
	var secrets Secrets
	secrets.Register("saxo.access_token", "first-token-1")
	secrets.Register("saxo.refresh_token", "first-token-1-and-more")
	if got := secrets.Redact("first-token-1-and-more, first-token-1"); got != "***, ***" {
		t.Errorf("the longest first: %s", got)
	}
	secrets.Register("saxo.access_token", "second-token-2")
	secrets.Register("saxo.refresh_token", "")
	if got := secrets.Redact("first-token-1, second-token-2"); got != "first-token-1, ***" {
		t.Errorf("a token renewed: %s", got)
	}
}

func TestTheFilesTurnAsPythonsDo(t *testing.T) {
	type question struct {
		Largest int64               `json:"largest"`
		Kept    int                 `json:"kept"`
		Lines   []string            `json:"lines"`
		Held    map[string][]string `json:"held"`
	}
	reference.Each(t, "files", func(c question) error {
		path := filepath.Join(t.TempDir(), "a.log")
		out, err := openFile(path, c.Largest, c.Kept)
		if err != nil {
			return err
		}
		for _, line := range c.Lines {
			if _, err := out.Write([]byte(line + "\n")); err != nil {
				return err
			}
		}
		if err := out.Close(); err != nil {
			return err
		}
		held := map[string][]string{}
		names, err := filepath.Glob(path + "*")
		if err != nil {
			return err
		}
		for _, name := range names {
			content, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			var first []string
			for line := range strings.Lines(string(content)) {
				first = append(first, line[:3])
			}
			held[strings.TrimPrefix(name, path)] = first
		}
		if len(held) != len(c.Held) {
			return reference.Different("the files", held, c.Held)
		}
		for name, lines := range c.Held {
			if !slices.Equal(held[name], lines) {
				return reference.Different("the file a.log"+name, held[name], lines)
			}
		}
		return nil
	})
}

func TestAFileFoundIsGoneOnWith(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	for range 2 {
		out, err := openFile(path, 20, 3)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte("0123456789\n")); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{path, path + ".1"} {
		if content, err := os.ReadFile(name); err != nil || string(content) != "0123456789\n" {
			t.Errorf("%s holds %q (%v)", name, content, err)
		}
	}
}

// settings is a configuration with only what a log reads.
func settings(t *testing.T, folder string) *config.Config {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("logging.persistant.log_path", folder)
	c.Lay("logging.level", "info")
	c.Lay("webserver.app_secret", "the-app-secret-of-a-test")
	c.Lay("postgresql", pyjson.Obj("dsn", "postgresql://wata:Made%2Dup-1234@postgres:5432/wata"))
	return c
}

func TestAServicesLogIsWrittenAsPythonWritesIt(t *testing.T) {
	folder := t.TempDir()
	l, err := Open(settings(t, folder), "wata-trader")
	if err != nil {
		t.Fatal(err)
	}
	trader := Named(l.Logger, "src.trader")
	trader.Debug("nobody reads this")
	trader.Info("Trader startup complete")
	trader.Warn("the-app-secret-of-a-test and Made-up-1234 and ?token=abc")
	trader.Error("Traceback (most recent call last):\n  token=abc")
	trader.Log(context.Background(), LevelCritical, "stopping", "why", "a reason", slog.Group("order", "id", 5))
	trader.WithGroup("saxo").With("uic", 4910).Info("asked", "header", "Bearer abcdefgh")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join(folder, "wata-trader", "wata-trader.log"))
	if err != nil {
		t.Fatal(err)
	}
	moment := regexp.MustCompile(`(?m)^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - `)
	want := strings.Join([]string{
		"INFO - root - -------------------------------- Started wata-trader application",
		"INFO - src.trader - Trader startup complete",
		"WARNING - src.trader - *** and *** and ?token=***",
		"ERROR - src.trader - Traceback (most recent call last):",
		"  token=***",
		"CRITICAL - src.trader - stopping why=a reason order=[id=5]",
		"INFO - src.trader - asked saxo.uic=4910 saxo.header=Bearer ***",
	}, "\n") + "\n"
	if got := moment.ReplaceAllString(string(content), ""); got != want {
		t.Errorf("the log holds\n%s\nand not\n%s", got, want)
	}
}

func TestTheFormatOfALineIsTheConfigurations(t *testing.T) {
	var out bytes.Buffer
	h, err := newHandler(&out, &Secrets{}, "%(levelname)s %% [%(name)s] %(message)s (%(asctime)s)", slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 23, 10, 11, 12, 345_999_999, time.Local)
	if err := h.Handle(context.Background(), slog.NewRecord(at, slog.LevelDebug, "a line", 0)); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "DEBUG % [root] a line (2026-12-23 10:11:12,345)\n"; got != want {
		t.Errorf("%q, and not %q", got, want)
	}
	if _, err := newHandler(&out, &Secrets{}, "%(process)d %(thread)s", slog.LevelDebug); err == nil {
		t.Error("a field WATA does not write is taken")
	}
}
