package vault

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// lines keeps what a logger is told, as "LEVEL name message".
type lines struct {
	mutex sync.Mutex
	said  *[]string
	name  string
}

func (l *lines) Enabled(context.Context, slog.Level) bool { return true }
func (l *lines) WithGroup(string) slog.Handler            { return l }
func (l *lines) WithAttrs(given []slog.Attr) slog.Handler {
	return &lines{said: l.said, name: given[0].Value.String()}
}

func (l *lines) Handle(_ context.Context, r slog.Record) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	level := map[slog.Level]string{slog.LevelWarn: "WARNING"}[r.Level]
	if level == "" {
		level = r.Level.String()
	}
	*l.said = append(*l.said, strings.TrimSpace(level+" "+l.name+" "+r.Message))
	return nil
}

func reader(t *testing.T, role string) (*Reader, *[]string) {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	said := &[]string{}
	return &Reader{Role: role, Config: c, Secrets: &logging.Secrets{}, Log: slog.New(&lines{said: said})}, said
}

func TestAServiceReadsItsCredentialsAsPythonDoes(t *testing.T) {
	type question struct {
		Role        string            `json:"role"`
		Private     string            `json:"private"`
		Rows        map[string]string `json:"rows"`
		Changes     string            `json:"changes"`
		Environment map[string]string `json:"environment"`
		Files       map[string]string `json:"files"`
		Said        []string          `json:"said"`
		Values      map[string]string `json:"values"`
		Sources     map[string]Source `json:"sources"`
		Telegram    string            `json:"telegram"`
	}
	reference.Each(t, "loaded", func(c question) error {
		folder := t.TempDir()
		r, said := reader(t, c.Role)
		r.Keys = pythonsKey(t, folder, c.Private)
		r.Environment = func(name string) string { return c.Environment[name] }
		r.Rows = func(_ context.Context, names []string) (map[string]*pyjson.Object, error) {
			rows := map[string]*pyjson.Object{}
			for _, name := range names {
				if text, is := c.Rows[name]; is {
					rows[name] = parsed(t, text).(*pyjson.Object)
				}
			}
			return rows, nil
		}
		for path, value := range parsed(t, c.Changes).(*pyjson.Object).All() {
			r.Config.Lay(path, value)
		}
		r.Config.Lay("webserver.persistant.token_path", filepath.Join(folder, "token"))
		if token, is := c.Files["token"]; is {
			if err := os.WriteFile(filepath.Join(folder, "token"), []byte(token), 0o600); err != nil {
				return err
			}
		}
		if text, is := c.Files["salt"]; is {
			salt, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(folder, ".webserver_key_salt"), salt, 0o600); err != nil {
				return err
			}
		}

		found, err := r.Read(t.Context())
		if err != nil {
			return err
		}
		asked := fmt.Sprintf("the %s: rows of %d, %s, %v", c.Role, len(c.Rows), c.Changes, c.Files)
		for name, want := range c.Values {
			got := "null"
			if value := found.Value(name); value != nil {
				got = said1(t, value)
			}
			if got != want || found.Source(name) != c.Sources[name] {
				return reference.Different(asked+": "+name, []any{got, found.Source(name)}, []any{want, c.Sources[name]})
			}
		}
		if !slices.Equal(*said, c.Said) {
			return reference.Different(asked+": the log", strings.Join(*said, "\n"), strings.Join(c.Said, "\n"))
		}
		bot := []any{r.Config.Value("telegram.bot_token"), r.Config.Value("telegram.chat_id")}
		if text, err := pyjson.Marshal(bot, pyjson.Style{}); err != nil || string(text) != c.Telegram {
			return reference.Different(asked+": the configuration", string(text), c.Telegram)
		}
		for name := range c.Values {
			credential, _ := Named(name)
			for _, p := range credential.Parts {
				secret, _ := found.Value(name).Get(p.Key).(string)
				if p.Secret && len(secret) >= 16 && strings.Contains(r.Secrets.Redact("= "+secret), secret) {
					return reference.Different(asked+": "+name, "its "+p.Key+" shows in the logs", "hidden")
				}
			}
		}
		return nil
	})
}

func said1(t *testing.T, value any) string { return said(t, value, pyjson.Style{SortKeys: true}) }

// A token rotated is accepted a while beside the new one: neither shows in the logs, read at the start or as it is used.
func TestATokenAndTheOneBeforeItShowInNoLog(t *testing.T) {
	key := newKey(t)
	now := time.Now()
	value := Rotated(Rotated(nil, now), now)
	envelope, err := Seal(InternalToken, value, map[string]*ecdh.PublicKey{"trader": key.PublicKey()})
	if err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func(*Reader) error{
		"at the start":  func(r *Reader) error { _, err := r.Read(t.Context(), InternalToken); return err },
		"as it is used": func(r *Reader) error { _, err := r.Open(t.Context(), InternalToken); return err },
	} {
		r, _ := reader(t, "trader")
		r.Keys = keysFolder(t, key, nil)
		r.Rows = func(context.Context, []string) (map[string]*pyjson.Object, error) {
			return map[string]*pyjson.Object{InternalToken: envelope}, nil
		}
		if err := read(r); err != nil {
			t.Fatal(name, err)
		}
		for _, part := range []string{"token", "previous"} {
			secret := value.Get(part).(string)
			if strings.Contains(r.Secrets.Redact("was "+secret), secret) {
				t.Errorf("read %s, its %s shows", name, part)
			}
		}
	}
}

// A row that cannot be opened stands in the way of the place of before, which may hold an older value: it is an error of its
// own, unlike a row that is not there or a database that does not answer.
func TestACredentialIsOpenedFromItsRowAlone(t *testing.T) {
	key := newKey(t)
	r, _ := reader(t, "admin")
	r.Keys = keysFolder(t, key, nil)
	r.Config.Lay("telegram.bot_token", "111:the-one-of-before")
	r.Config.Lay("telegram.chat_id", "7")
	rows, down := map[string]*pyjson.Object{}, error(nil)
	r.Rows = func(context.Context, []string) (map[string]*pyjson.Object, error) { return rows, down }

	value, err := r.Open(t.Context(), TelegramBot)
	if err != nil || value.Get("token") != "111:the-one-of-before" {
		t.Error("without a row:", value, err)
	}
	another := newKey(t)
	envelope, err := Seal(TelegramBot, pyjson.Obj("token", "222:the-new-one", "chat_id", "7"),
		map[string]*ecdh.PublicKey{"admin": another.PublicKey()})
	if err != nil {
		t.Fatal(err)
	}
	rows[TelegramBot] = envelope
	var closed *Closed
	if value, err := r.Open(t.Context(), TelegramBot); value != nil || !errors.As(err, &closed) || !errors.Is(err, ErrUnreadable) {
		t.Error("a row sealed for another key:", value, err)
	}
	down = errors.New("the database is away")
	if value, err := r.Open(t.Context(), TelegramBot); value != nil || !errors.Is(err, down) || errors.As(err, &closed) {
		t.Error("without a database:", value, err)
	}
}

func TestAServiceReadsOnlyWhatIsAskedOfIt(t *testing.T) {
	r, _ := reader(t, "admin")
	var asked []string
	r.Rows = func(_ context.Context, names []string) (map[string]*pyjson.Object, error) {
		asked = names
		return nil, nil
	}
	r.Environment = func(string) string { return "" }
	found, err := r.Read(t.Context(), InternalToken, SaxoLiveApp)
	if err != nil || !slices.Equal(asked, []string{InternalToken}) || found.Source(InternalToken) != Missing || found.Source(SaxoLiveApp) != "" {
		t.Errorf("asked %v, found %v, %v", asked, found, err)
	}
	r.Role, asked = "service_control", nil
	if _, err := r.Read(t.Context()); err != nil || asked != nil {
		t.Errorf("a service that reads none asked %v (%v)", asked, err)
	}
	var none *Credentials
	if none.Value(TelegramBot) != nil || none.Source(TelegramBot) != "" {
		t.Error("no credentials hold some")
	}
}

func TestADatabaseThatCannotBeReadIsWaitedFor(t *testing.T) {
	down := errors.New("connection refused")
	synctest.Test(t, func(t *testing.T) {
		r, said := reader(t, "heartbeat")
		r.Role = "position_monitor"
		r.Environment = func(string) string { return "" }
		start, tries := time.Now(), 0
		r.Rows = func(context.Context, []string) (map[string]*pyjson.Object, error) {
			if tries++; tries < 8 {
				return nil, down
			}
			return nil, nil
		}
		if found := r.ReadWaiting(t.Context(), 0); found.Source(TelegramBot) != Missing {
			t.Errorf("found %v", found)
		}
		if waited := time.Since(start); waited != (2+5+10+20+30+30+30)*time.Second {
			t.Errorf("waited %v", waited)
		}
		if want := "WARNING src.vault.loader PostgreSQL cannot be read for the credentials (connection refused): trying again in 2 s"; (*said)[0] != want {
			t.Errorf("said %q", (*said)[0])
		}
	})
	synctest.Test(t, func(t *testing.T) {
		r, said := reader(t, "scheduler")
		r.Rows = func(context.Context, []string) (map[string]*pyjson.Object, error) { return nil, down }
		start := time.Now()
		if found := r.ReadWaiting(t.Context(), 2*time.Minute); found.Source(InternalToken) != "" {
			t.Errorf("found %v", found)
		}
		if waited := time.Since(start); waited != (2+5+10+20+30+30)*time.Second {
			t.Errorf("waited %v", waited)
		}
		if want := "ERROR src.vault.loader PostgreSQL could not be read for the credentials (connection refused): going on without them"; (*said)[len(*said)-1] != want {
			t.Errorf("said %q", (*said)[len(*said)-1])
		}
		if _, err := r.Read(t.Context()); !errors.Is(err, ErrUnavailable) || !errors.Is(err, down) {
			t.Errorf("one try: %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		r, _ := reader(t, "scheduler")
		r.Rows = func(context.Context, []string) (map[string]*pyjson.Object, error) { return nil, down }
		ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
		defer stop()
		start := time.Now()
		r.ReadWaiting(ctx, 0)
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("stopped after %v", waited)
		}
	})
}

func TestACheckIsWrittenWhenItChangesAndEveryTenMinutesOtherwise(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var written bytes.Buffer
		said := &[]string{}
		checks := &Checks{Log: slog.New(&lines{said: said}), Write: func(ctx context.Context, name string, ok bool, detail string) error {
			if detail == "slow" {
				<-ctx.Done()
				return ctx.Err()
			}
			fmt.Fprintln(&written, name, ok, detail)
			return nil
		}}
		report := func(ok bool, detail string, after time.Duration) {
			checks.Report(HeartbeatURL, ok, detail)
			time.Sleep(after)
			synctest.Wait()
		}
		report(true, "", time.Minute)
		report(true, "", 8*time.Minute)
		report(false, "refused", time.Second)
		report(false, "refused", 10*time.Minute)
		report(false, "refused", time.Second)
		report(false, "slow", 11*time.Second)
		if want := "heartbeat.url true \nheartbeat.url false refused\nheartbeat.url false refused\n"; written.String() != want {
			t.Errorf("written:\n%s", &written)
		}
		if want := []string{"DEBUG src.vault.loader Could not write the check of heartbeat.url: context deadline exceeded"}; !slices.Equal(*said, want) {
			t.Errorf("said %q", *said)
		}
	})
}
