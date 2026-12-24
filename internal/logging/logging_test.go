package logging

import (
	"bytes"
	"context"
	"fmt"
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

func TestALineIsWrittenEvenWhenTheFilesCannotTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	out, err := openFile(path, 40, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	content := func(name string) string {
		read, err := os.ReadFile(path + name)
		if err != nil {
			return ""
		}
		return string(read)
	}
	for i, older := range []string{"the one before\n", "the one before that\n"} {
		if err := os.WriteFile(fmt.Sprintf("%s.%d", path, i+1), []byte(older), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Nothing can take the name of a folder that holds something.
	if err := os.MkdirAll(path+".3/held", 0o755); err != nil {
		t.Fatal(err)
	}
	failures := 0
	for i := range 6 {
		line := fmt.Sprintf("line %d of nineteen\n", i)
		n, err := out.Write([]byte(line))
		if n != len(line) {
			t.Fatalf("line %d: %d bytes written (%v)", i, n, err)
		}
		if err != nil {
			failures++
		}
	}
	if got := strings.Count(content(""), "\n"); got != 6 {
		t.Errorf("%d lines of 6 are in the file", got)
	}
	if failures != 2 {
		t.Errorf("tried and said %d times, and not once each time the file grew by its size", failures)
	}
	if content(".1") != "the one before\n" || content(".2") != "the one before that\n" {
		t.Errorf("the files kept moved: %q, %q", content(".1"), content(".2"))
	}

	if err := os.RemoveAll(path + ".3"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := out.Write([]byte(fmt.Sprintf("line %d, afterwards\n", i))); err != nil {
			t.Error(err)
		}
	}
	if content(".2") != "the one before\n" || content(".3") != "the one before that\n" || strings.Count(content(".1")+content(""), "\n") != 8 {
		t.Errorf("once they can turn again: %q, %q, %q, %q", content(""), content(".1"), content(".2"), content(".3"))
	}
}

func TestAFileThatCannotBeOpenedIsTriedAgainAtTheNextLine(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "log")
	out, err := openFile(filepath.Join(folder, "a.log"), 20, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	write := func(line string) error {
		_, err := out.Write([]byte(line))
		return err
	}
	if err := write("0123456789\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder, folder+"-away"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := write("0123456789\n"); err == nil {
			t.Error("a line is written in a folder that is not there")
		}
	}
	if err := os.Rename(folder+"-away", folder); err != nil {
		t.Fatal(err)
	}
	if err := write("written again\n"); err != nil {
		t.Error(err)
	}
	if content, err := os.ReadFile(filepath.Join(folder, "a.log")); err != nil || !strings.HasSuffix(string(content), "written again\n") {
		t.Errorf("the file holds %q (%v)", content, err)
	}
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

func TestAProgramWithoutAConfigurationHasItsLogToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wata-service-control", "wata-service-control.log")
	l, err := OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Secrets.Register("service_control.token", "the-token-of-a-test-0123456789ab")
	Named(l.Logger, "src.service_control.app").Info("Restart of trader1 asked with the-token-of-a-test-0123456789ab")
	l.Debug("nobody reads this")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - INFO - src.service_control.app - Restart of trader1 asked with \*\*\*\n$`).Match(content) {
		t.Errorf("the log holds %q", content)
	}
	if _, err := OpenAt(filepath.Join(path, "a.log")); err == nil || !strings.HasPrefix(err.Error(), "the log "+path) {
		t.Errorf("a log in what is no folder: %v", err)
	}
}

func TestWhatIsForDockerIsNotInTheFile(t *testing.T) {
	folder := t.TempDir()
	l, err := Open(settings(t, folder), "wata-api")
	if err != nil {
		t.Fatal(err)
	}
	said := saidOnStderr(t, func() {
		l.ForDocker().Error("A request could not be answered", "error", "the-app-secret-of-a-test")
		l.ForDocker().Debug("nobody reads this")
	})
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - ERROR - root - A request could not be answered error=\*\*\*\n$`).MatchString(said) {
		t.Errorf("Docker is told %q", said)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(filepath.Join(folder, "wata-api", "wata-api.log")); err != nil || strings.Count(string(content), "\n") != 1 {
		t.Errorf("the log holds %q (%v)", content, err)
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
	for format, named := range map[string]string{
		"%(message)s %(thread)s": "%(thread)s", "%(levelname)-8s %(message)s": "%(levelname)-8s", "%(lineno)d": "%(lineno)d", "100% %(message)s": "%",
		"%(asctime)s %(message)": "%(message)",
	} {
		c := settings(t, t.TempDir())
		c.Lay("logging.format", format)
		if err := Check(c); err == nil || !strings.HasSuffix(err.Error(), "and not "+named) {
			t.Errorf("%s: %v", format, err)
		}
		if _, err := Open(c, "wata-trader"); err == nil {
			t.Errorf("%s: a log is opened, whose lines would show it", format)
		}
	}
	if err := Check(settings(t, t.TempDir())); err != nil {
		t.Errorf("WATA's own format: %v", err)
	}
}

func TestThePasswordOfTheDatabaseIsKeptOutWhateverItHolds(t *testing.T) {
	for written, meant := range map[string]string{
		"Made^up|1234": "Made^up|1234", "100%sure-1234": "100%sure-1234", "motdepassé-1234": "motdepassé-1234", "a{b}c d-1234": "a{b}c d-1234",
		"Made%2Dup%5E1234": "Made-up^1234", "p@ss-word-1234": "p@ss-word-1234", "a:b:c-1234": "a:b:c-1234",
	} {
		c := settings(t, t.TempDir())
		c.Lay("postgresql.dsn", "postgresql://wata:"+written+"@postgres:5432/wata?application_name=a@b")
		l, err := Open(c, "wata-trader")
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{written, meant} {
			if got := l.Secrets.Redact("said: " + text + "."); got != "said: ***." {
				t.Errorf("the password written %s: %s", written, got)
			}
		}
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	}
	for _, none := range []string{"", "postgresql://postgres:5432/wata", "postgresql://wata@postgres/wata", "postgresql://h/wata?user=a:b@c", "nothing"} {
		if got := passwordIn(none); got != "" {
			t.Errorf("%s holds the password %q", none, got)
		}
	}
}

func TestWhatCannotBeWrittenIsSaidWhereDockerKeepsIt(t *testing.T) {
	l, err := Open(settings(t, t.TempDir()), "wata-trader")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	said := saidOnStderr(t, func() { l.Info("sold, with token=abcdefgh") })
	if !strings.Contains(said, "already closed") || !strings.HasSuffix(said, "INFO - root - sold, with token=***\n") {
		t.Errorf("said %q", said)
	}
}

// saidOnStderr is what goes there meanwhile, which Docker keeps.
func saidOnStderr(t *testing.T, meanwhile func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stderr")
	stderr, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func(was *os.File) { os.Stderr = was }(os.Stderr)
	os.Stderr = stderr
	meanwhile()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestACommandSaysOnTheTerminalWhatIsWrongAlone(t *testing.T) {
	var out strings.Builder
	log := OnTerminal(&out, "%(levelname)s %(name)s: %(message)s", "src.saxo_openapi")
	log.Secrets.Register("saxo.account_key", "Zq3xKey9AccountT0")
	log.Info("Asked.")
	Named(log.Logger, "src.trade.async_services").Warn("No instruments found. {'AccountKey': 'Zq3xKey9AccountT0'}")
	Named(log.Logger, "src.saxo_openapi").Error("Silent.")
	Named(log.Logger, "src.saxo_openapi.async_client").Error("Silent too.")
	Named(log.Logger, "src.saxo_openapi_too").Error("Another one.")
	want := "WARNING src.trade.async_services: No instruments found. {'AccountKey': '***'}\nERROR src.saxo_openapi_too: Another one.\n"
	if out.String() != want {
		t.Errorf("%q, want %q", out.String(), want)
	}
}
