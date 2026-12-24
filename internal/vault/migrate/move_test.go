package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

func TestEachCredentialIsMovedOnceAndThePurgeWaitsForThemAll(t *testing.T) {
	ctx := t.Context()
	s, root, said := made(t)
	bot := "123456789:AAabcdefghijklmnopqrstuvwxyz0123456"
	s.config.Lay("telegram.bot_token", bot)
	s.config.Lay("telegram.chat_id", "7")
	s.config.Lay("authentication.saxo.app_config_object.AppKey", strings.Repeat("a1", 16))
	s.config.Lay("authentication.saxo.app_config_object.AppSecret", strings.Repeat("b2", 16))
	tokenFile := filepath.Join(root, "tokens", "token.json")
	if err := write(tokenFile, strings.Repeat("b2", 16), pyjson.Obj("refresh_token", "made-up-refresh")); err != nil {
		t.Fatal(err)
	}
	db := postgrestest.New(t).Open(t, nil)
	if err := db.CreateTables(ctx); err != nil {
		t.Fatal(err)
	}
	keys := vault.Keys{Folder: filepath.Join(root, "keys")}
	if _, err := vault.MakeKeys(keys.Folder, vault.Roles); err != nil {
		t.Fatal(err)
	}
	former := &vault.Reader{
		Config: s.config, Secrets: s.log.Secrets, Log: s.log.Logger,
		Environment: func(name string) string { return map[string]string{"WATA_HEARTBEAT_URL": "http://not-https/x"}[name] },
	}
	before, _ := os.ReadFile(s.config.Path)
	if err := s.purge(ctx, db, former); err == nil || !strings.Contains(said.String(), "not in PostgreSQL yet") {
		t.Fatal("purged before anything was moved:", err, said)
	}
	if after, _ := os.ReadFile(s.config.Path); string(after) != string(before) || !exists(tokenFile) {
		t.Fatal("a refused purge changed something")
	}
	move := func(dry bool) map[string]*pyjson.Object {
		t.Helper()
		said.Reset()
		if err := s.credentials(ctx, db, former, keys, dry); err != nil {
			t.Fatal(err)
		}
		if err := s.saxoTokens(ctx, db, keys, dry); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(said.String(), bot) || strings.Contains(said.String(), "not-https") {
			t.Error("a value is printed:", said)
		}
		rows, err := db.SealedCredentials(ctx, []string{vault.TelegramBot, vault.InternalToken, vault.HeartbeatURL, "saxo.live.app"})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := move(true); len(rows) != 0 || !exists(tokenFile) || !strings.Contains(said.String(), "would be moved in from") {
		t.Fatal("a dry run wrote:", len(rows), said)
	}
	rows := move(false)
	if len(rows) != 3 || rows[vault.HeartbeatURL] != nil || !strings.Contains(said.String(), "heartbeat.url: found at") {
		t.Fatal("moved:", len(rows), said)
	}
	if kept, err := db.SaxoTokensKept(ctx, "live"); err != nil || !kept || exists(tokenFile) || !exists(tokenFile+".imported") {
		t.Fatal("Saxo's tokens:", kept, err, said)
	}
	again := move(false)
	for name, row := range rows {
		if !pyjson.Equal(again[name], row) {
			t.Error(name, "was sealed again")
		}
	}
	// Rows for all that is needed, but a file the services would refuse: nothing of it is touched.
	webhook, err := vault.SealRow(vault.WebhookToken, pyjson.Obj("token", strings.Repeat("w", 40)), "test", keys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddCredential(ctx, webhook); err != nil {
		t.Fatal(err)
	}
	refused := []byte(`{"telegram": {"bot_token": "kept"}}`)
	if err := os.WriteFile(s.config.Path, refused, 0o640); err != nil {
		t.Fatal(err)
	}
	said.Reset()
	err = s.purge(ctx, db, former)
	if after, _ := os.ReadFile(s.config.Path); err == nil || !strings.Contains(said.String(), "would be refused") || string(after) != string(refused) {
		t.Error("a file nobody takes was purged:", err, said)
	}
}
