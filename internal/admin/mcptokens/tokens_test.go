package mcptokens

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
)

// kept is a table of tokens in memory.
type kept struct {
	tokens []postgres.MCPToken
	fails  error
	uses   int
}

func (k *kept) EnsureCredentialTables(context.Context) error { return k.fails }
func (k *kept) MCPTokens(context.Context) ([]postgres.MCPToken, error) {
	return slices.Clone(k.tokens), k.fails
}
func (k *kept) CountMCPTokens(context.Context) (int64, error) { return int64(len(k.tokens)), k.fails }
func (k *kept) AddMCPToken(_ context.Context, t postgres.MCPToken) error {
	k.tokens = append(k.tokens, t)
	return k.fails
}

func (k *kept) UseMCPToken(context.Context, string, time.Time) error { k.uses++; return nil }

func (k *kept) RevokeMCPTokens(_ context.Context, named string, at time.Time) (revoked []postgres.MCPToken, err error) {
	for i, t := range k.tokens {
		if (t.Name == named || t.ID == named) && t.RevokedAt.IsZero() && t.EndsAt.After(at) {
			k.tokens[i].RevokedAt = at
			revoked = append(revoked, k.tokens[i])
		}
	}
	return revoked, k.fails
}

func TestATokenOpensUntilItIsRevoked(t *testing.T) {
	rows := &kept{}
	store := New(rows, "", slog.New(slog.DiscardHandler))
	token, entry, err := store.Create(t.Context(), "claude-mac", 1)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		caller, ok := store.Verify(t.Context(), token)
		if !ok || caller.Name != "claude-mac" || caller.ID != entry.Get("id") {
			t.Fatalf("%v %v", caller, ok)
		}
	}
	store.Close()
	if rows.uses != 1 {
		t.Errorf("the last use was written %d times", rows.uses)
	}
	if _, ok := store.Verify(t.Context(), token[:len(token)-1]+"."); ok {
		t.Error("another token opens")
	}
	for _, wrongly := range []struct {
		name string
		days int
		said string
	}{
		{"claude-mac", 1, "A token named claude-mac is still valid: revoke it first"},
		{"Claude", 1, "A token's name is"},
		{"other", 366, "A token lasts 1 to 365 days"},
		{"other", 0, "A token lasts 1 to 365 days"},
	} {
		if _, _, err := store.Create(t.Context(), wrongly.name, wrongly.days); err == nil || !strings.HasPrefix(err.Error(), wrongly.said) {
			t.Errorf("%v: %v", wrongly, err)
		}
	}
	if _, err := store.Revoke(t.Context(), "claude-mac"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Verify(t.Context(), token); ok {
		t.Error("a revoked token opens")
	}
	if _, err := store.Revoke(t.Context(), "claude-mac"); err == nil {
		t.Error("revoked twice")
	}
	if got := store.Entries(); len(got) != 1 || got[0].Get("state") != Revoked || got[0].Get("last_used_at") == nil {
		t.Errorf("%v", got)
	}
}

func TestNoMoreThanTenAreValid(t *testing.T) {
	store := New(&kept{}, "", slog.New(slog.DiscardHandler))
	for i := range MostValid {
		if _, _, err := store.Create(t.Context(), "n"+string(rune('a'+i)), 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.Create(t.Context(), "one-more", 1); err == nil || err.Error() != "10 tokens are valid already: revoke one first" {
		t.Error(err)
	}
}

func TestTheFileOfBeforeIsMovedInOnceAndRefusedWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp_tokens.json")
	entry := `{"id":"0123abcd","name":"claude","sha256":"` + strings.Repeat("a", 64) + `","created_at":"2026-01-02T03:04:05Z","expires_at":"2126-01-02T03:04:05Z","revoked_at":null}`
	for _, bad := range []string{
		"{", "[]", `{"format":2,"tokens":[]}`, `{"format":1}`, `{"format":1,"tokens":[1]}`,
		`{"format":1,"tokens":[` + entry + `,` + entry + `]}`,
		`{"format":1,"tokens":[` + strings.Replace(entry, "claude", "Claude", 1) + `]}`,
		`{"format":1,"tokens":[` + strings.Replace(entry, "aaaa", "aaa", 1) + `]}`,
		`{"format":1,"tokens":[` + strings.Replace(entry, "2026-01-02T03", "yesterday", 1) + `]}`,
		`{"format":1,"tokens":[` + strings.Replace(entry, "null", `"never"`, 1) + `]}`,
	} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		rows := &kept{}
		store := New(rows, path, slog.New(slog.DiscardHandler))
		store.Refresh(t.Context())
		if store.Readable() || len(rows.tokens) != 0 {
			t.Errorf("%s was taken", bad)
		}
	}
	if err := os.WriteFile(path, []byte(`{"format":1,"tokens":[`+entry+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := &kept{}
	store := New(rows, path, slog.New(slog.DiscardHandler))
	store.Refresh(t.Context())
	if _, err := os.Stat(path + ".imported"); err != nil || len(rows.tokens) != 1 || !store.Readable() {
		t.Errorf("%v %v", err, rows.tokens)
	}
}

func TestTheLongestATokenLasts(t *testing.T) {
	store := New(&kept{}, "", slog.New(slog.DiscardHandler))
	if _, _, err := store.Create(t.Context(), "a-year", MostDays); err != nil {
		t.Error(err)
	}
}

// Once the table holds a token, the file of before is never read, and stays where it is.
func TestTheFileOfBeforeIsLeftOnceTheTableHoldsAToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp_tokens.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := &kept{tokens: []postgres.MCPToken{{ID: "0123abcd", Name: "claude"}}}
	var said bytes.Buffer
	store := New(rows, path, slog.New(slog.NewTextHandler(&said, nil)))
	store.Refresh(t.Context())
	if _, err := os.Stat(path); err != nil || !store.Readable() || said.Len() != 0 {
		t.Errorf("%v %q", err, said.String())
	}
}

func TestTheTableIsMadeBeforeItIsFirstRead(t *testing.T) {
	store := New(&kept{fails: errors.New("no database")}, "", slog.New(slog.DiscardHandler))
	store.Refresh(t.Context())
	if store.Readable() {
		t.Error("read")
	}
}
