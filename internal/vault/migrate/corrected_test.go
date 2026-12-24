package migrate

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// over reads the former places of a server whose .env holds these lines.
func over(variables map[string]string) *vault.Reader {
	return &vault.Reader{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Environment: func(name string) string { return variables[name] }}
}

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// Python never asks for it, and then says to delete the lines that alone hold it: the feed would have had no login left.
func TestThePurgeAsksForCapitalsLoginWhereItsLinesAre(t *testing.T) {
	lines := map[string]string{"CAPITAL_API_KEY": "a-key", "CAPITAL_IDENTIFIER": "someone@example.test", "CAPITAL_PASSWORD": "a made-up password"}
	if names := needed("live", over(lines)); !slices.Contains(names, vault.CapitalLogin) {
		t.Errorf("asked for: %q", names)
	}
	delete(lines, "CAPITAL_PASSWORD")
	if names := needed("live", over(lines)); slices.Contains(names, vault.CapitalLogin) {
		t.Errorf("asked for, on a server without its feed: %q", names)
	}
}

// Python makes the salt again for all to read, beside the token file it opens.
func TestASaltMadeAgainIsForItsOwnerAlone(t *testing.T) {
	folder := t.TempDir()
	if err := write(filepath.Join(folder, "token.json"), "a made-up secret", pyjson.Obj("refresh_token", "made-up")); err != nil {
		t.Fatal(err)
	}
	if state, err := os.Stat(filepath.Join(folder, ".key_salt")); err != nil || state.Mode().Perm() != 0o600 {
		t.Errorf("its mode is %v, %v", state.Mode(), err)
	}
}
