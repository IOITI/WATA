package datapages

import (
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

// With the database away, the providers are still listed, their state unknown, and the assets say which are missing.
func TestThePagesWhileTheDatabaseIsDown(t *testing.T) {
	folder := t.TempDir()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	content := []byte(strings.ReplaceAll(string(example), `"/app/`, `"`+folder+`/`))
	path := filepath.Join(folder, "config.json")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	db, err := postgres.Open("postgresql://wata@127.0.0.1:9/wata", postgres.Options{Max: 1}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	p := &Pages{Zone: time.UTC, Config: c, Prices: folder, History: providers.NewHistory(folder),
		Editor: &editor.Editor{Path: path, Log: log}, DB: db}

	for name, read := range map[string]func() (*pyjson.Object, error){
		"saxo":    func() (*pyjson.Object, error) { return p.saxoProvider(t.Context()) },
		"capital": func() (*pyjson.Object, error) { return p.capitalProvider(t.Context()) },
	} {
		said, err := read()
		if err != nil {
			t.Fatal(name, err)
		}
		if said.Get("status") != "unknown" || said.Get("detail") != noDatabase || said.Get("assets") != nil {
			t.Error(name, said.Get("status"), said.Get("detail"), said.Get("assets"))
		}
	}
	listed, err := p.assets(httptest.NewRequestWithContext(t.Context(), "GET", "/api/data/assets", nil), &struct {
		Seen string `query:"seen" default:"all"`
	}{Seen: "all"})
	if err != nil {
		t.Fatal(err)
	}
	said, _ := listed.(*pyjson.Object).Get("saxo_error").(string)
	if !strings.HasPrefix(said, noDatabase+":") {
		t.Error(said)
	}
}
