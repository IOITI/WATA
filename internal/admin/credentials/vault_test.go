package credentials

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// console is the admin's vault over a database of its own, with every service's keys when made says so.
func console(t *testing.T, made bool) *Vault {
	t.Helper()
	db := postgrestest.New(t).Open(t, nil)
	if err := db.CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	keys := t.TempDir()
	if made {
		if _, err := vault.MakeKeys(keys, vault.Roles); err != nil {
			t.Fatal(err)
		}
	}
	c, err := config.Load("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	reader := &vault.Reader{
		Role: "admin", Keys: vault.Keys{Folder: filepath.Clean(keys)}, Config: c, Secrets: &logging.Secrets{}, Log: slog.New(slog.DiscardHandler),
		Environment: func(string) string { return "" },
		Rows:        func(context.Context, []string) (map[string]*pyjson.Object, error) { return nil, nil },
	}
	return &Vault{Rows: db, Writer: db, Reader: reader}
}

func refused(t *testing.T, err error, words string) {
	t.Helper()
	if err == nil || !strings.HasPrefix(err.Error(), words) {
		t.Errorf("refused %v, want %q", err, words)
	}
}

func TestWhatIsSignedInIsNeverTypedNorTheOtherWayRound(t *testing.T) {
	v := console(t, true)
	tokens := pyjson.Obj("client_id", "client-1", "redirect_uri", "https://wata.example/api/luxalgo/callback",
		"access_token", "access-token-1", "refresh_token", "refresh-token-1", "expires_at", "1790000000", "account", "a@example.org")
	_, err := v.Set(t.Context(), vault.LuxAlgoOAuth, tokens, "someone")
	refused(t, err, "LuxAlgo account is kept by signing in from its page, never typed")
	_, err = v.KeepSignIn(t.Context(), vault.AnthropicAPI, pyjson.Obj("key", "sk-ant-of-the-tests-0123456789"), "someone")
	refused(t, err, "Claude API key is not kept by signing in")
	if rows, err := v.Rows.Credentials(t.Context()); err != nil || len(rows) != 0 {
		t.Errorf("written all the same: %d rows, %v", len(rows), err)
	}
	if _, err := v.KeepSignIn(t.Context(), vault.LuxAlgoOAuth, tokens, "someone"); err != nil {
		t.Error("a sign-in is not kept:", err)
	}
}

func TestTheAdminOpensOnlyWhatItReads(t *testing.T) {
	_, err := console(t, true).Open(t.Context(), vault.CapitalLogin)
	refused(t, err, "The admin does not read ")
}

func TestWithoutTheKeysTheListSaysWhy(t *testing.T) {
	listed, err := console(t, false).Listed(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if why, _ := listed.Get("keys").(string); !strings.HasPrefix(why, "No key here:") {
		t.Errorf("keys: %v", listed.Get("keys"))
	}
	some := console(t, false)
	if _, err := vault.MakeKeys(some.Reader.Keys.Folder, vault.Roles[1:]); err != nil {
		t.Fatal(err)
	}
	_, err = some.Set(t.Context(), vault.AnthropicAPI, pyjson.Obj("key", "sk-ant-of-the-tests-0123456789"), "someone")
	if listed, _ := some.Listed(t.Context()); listed.Get("keys") != "No key for "+vault.Roles[0]+": the install script makes them (python -m src.vault keygen)" {
		t.Errorf("keys: %v (%v)", listed.Get("keys"), err)
	}
	refused(t, err, "No key for "+vault.Roles[0])
}

// The pages ask often whether there is a bot: what was seen stands for a minute.
func TestWhetherThereIsABotIsNotReadAtEveryAsk(t *testing.T) {
	v := console(t, true)
	asked := func(want bool) {
		t.Helper()
		if set, known := v.TelegramSet(t.Context()); set != want || !known {
			t.Errorf("set %v, known %v", set, known)
		}
	}
	asked(false)
	bot := pyjson.Obj("token", "123456789:AAabcdefghijklmnopqrstuvwxyz0123456", "chat_id", "7")
	if _, err := v.Set(t.Context(), vault.TelegramBot, bot, "someone"); err != nil {
		t.Fatal(err)
	}
	asked(false)
	v.seen.at = v.seen.at.Add(-seenFor)
	asked(true)
}
