package migrate

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
)

// made is a made-up server in a folder: its configuration with the credentials at their former places.
func made(t *testing.T) (*server, string, *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	content, err := os.ReadFile("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	content = bytes.ReplaceAll(content, []byte("/tmp/token.json"), []byte(filepath.Join(root, "tokens", "token.json")))
	path := filepath.Join(root, "config.json")
	if err := os.WriteFile(path, content, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "tokens"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	said := &bytes.Buffer{}
	return &server{config: c, out: said, log: logging.OnTerminal(io.Discard, "%(message)s")}, root, said
}

func TestTheTokenFileIsWrittenAndReadBackWithItsApp(t *testing.T) {
	s, root, _ := made(t)
	path := filepath.Join(root, "tokens", "token.json")
	salt := filepath.Join(root, "tokens", ".key_salt")
	if err := write(path, "a made-up secret", pyjson.Obj("refresh_token", "made-up")); err != nil {
		t.Fatal(err)
	}
	if state, err := os.Stat(path); err != nil || state.Mode().Perm() != 0o600 || exists(path+".tmp") {
		t.Fatal(state, err)
	}
	tokens, err := s.tokensOfFile(path, salt, "a made-up secret")
	if err != nil || tokens.Get("refresh_token") != "made-up" {
		t.Fatal(tokens, err)
	}
	if tokens, err := s.tokensOfFile(path, salt, "another secret"); tokens != nil || err != nil {
		t.Error(tokens, err)
	}
	if tokens, err := s.tokensOfFile(path+".gone", salt, "a made-up secret"); tokens != nil || err != nil {
		t.Error(tokens, err)
	}
	if _, err := s.tokensOfFile(path, salt+".gone", "a made-up secret"); err == nil {
		t.Error("read without its salt")
	}
}

func TestTheSaltMissingIsMadeForTheOwnerAlone(t *testing.T) {
	s, root, _ := made(t)
	folder := filepath.Join(root, "tokens")
	if err := s.fileReady(folder); err != nil {
		t.Fatal(err)
	}
	salt := filepath.Join(folder, ".key_salt")
	before, _ := os.ReadFile(salt)
	if state, _ := os.Stat(salt); len(before) != 16 || state.Mode().Perm() != 0o600 {
		t.Fatal(state.Mode(), len(before))
	}
	if err := s.fileReady(folder); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(salt); !bytes.Equal(before, after) {
		t.Error("the salt was replaced")
	}
}

func TestAPurgeThatWouldLeaveAFileNobodyTakesIsRefused(t *testing.T) {
	s, _, _ := made(t)
	if why, err := refusal(s.config.Path); why != "" || err != nil {
		t.Fatal(why, err)
	}
	before, _ := os.ReadFile(s.config.Path)
	without := bytes.Replace(before, []byte(`"logging"`), []byte(`"elsewhere"`), 1)
	if err := os.WriteFile(s.config.Path, without, 0o640); err != nil {
		t.Fatal(err)
	}
	if why, err := refusal(s.config.Path); why == "" || err != nil {
		t.Error(why, err)
	}
	if after, _ := os.ReadFile(s.config.Path); !bytes.Equal(without, after) {
		t.Error("asking wrote the file")
	}
}

func TestTheFormerPlacesAreClearedAndSaid(t *testing.T) {
	s, root, said := made(t)
	backup := filepath.Join(root, "config.json.bak-1")
	untouched := filepath.Join(root, "config.json.bak-2")
	candidate := filepath.Join(root, ".config.candidate-1.json")
	imported := filepath.Join(root, "tokens", "token.json.imported")
	content, _ := os.ReadFile(s.config.Path)
	for path, text := range map[string][]byte{backup: content, untouched: []byte(`{"a":1}`), candidate: content, imported: nil} {
		if err := os.WriteFile(path, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.clear(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{candidate, imported} {
		if exists(path) {
			t.Error(path, "is still there")
		}
	}
	for path, mode := range map[string]os.FileMode{s.config.Path: 0o640, backup: 0o600} {
		after, _ := os.ReadFile(path)
		if state, _ := os.Stat(path); state.Mode().Perm() != mode || strings.Contains(string(after), "test_secret") {
			t.Error(path, state.Mode())
		}
	}
	if after, _ := os.ReadFile(untouched); string(after) != `{"a":1}` {
		t.Errorf("a file with no credential was written again: %s", after)
	}
	lines := strings.Split(strings.TrimSuffix(said.String(), "\n"), "\n")
	want := []string{
		"  config.json: the credentials' old places taken out",
		"  config.json.bak-1: the credentials' old places taken out",
		"  .config.candidate-1.json: removed (a save that never finished)",
	}
	if !slices.Equal(lines[:3], want) || !strings.Contains(lines[3], "token.json.imported") {
		t.Errorf("%q", lines)
	}
}

func TestAnEmptyTokenFileHoldsNothing(t *testing.T) {
	s, root, _ := made(t)
	path, salt := filepath.Join(root, "tokens", "token.json"), filepath.Join(root, "tokens", ".key_salt")
	for _, made := range []string{path, salt} {
		if err := os.WriteFile(made, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if tokens, err := s.tokensOfFile(path, salt, "a made-up secret"); tokens != nil || err != nil {
		t.Error(tokens, err)
	}
}

func TestTheLockAnotherHoldsIsWaitedFor(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".token_refresh.lock")
	ran := 0
	err := locked(t.Context(), path, func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 3*lookAgain)
		defer cancel()
		return locked(ctx, path, func() error { ran++; return nil })
	})
	if !errors.Is(err, context.DeadlineExceeded) || ran != 0 {
		t.Fatal(err, ran)
	}
	if err := locked(t.Context(), path, func() error { ran++; return nil }); err != nil || ran != 1 {
		t.Error(err, ran)
	}
}
