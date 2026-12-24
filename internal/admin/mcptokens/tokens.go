// Package mcptokens keeps the tokens of Claude's MCP endpoint: their digests in PostgreSQL, never a token. The endpoint
// checks a token against what was last read, every few seconds: one revoked from a page counts at once, one revoked from
// the command line within seconds. A table that cannot be read lets no token in.
package mcptokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// DefaultDays is how long a token lasts unless said otherwise, MostDays the longest, MostValid how many are valid at
	// once.
	DefaultDays, MostDays, MostValid = 90, 365, 10

	refreshEvery = 5 * time.Second
	useEvery     = time.Minute // a token's last use is written at most so often

	// stamp is how a moment is written, in UTC.
	stamp = "2006-01-02T15:04:05Z"

	// The states of a token.
	Active, Revoked, Expired = "active", "revoked", "expired"
)

var (
	// The end of the line after a name or an id is taken with it, as Python's $ takes it.
	presentedForm = regexp.MustCompile(`^wata_mcp_([0-9a-f]{8})_([A-Za-z0-9_-]{43})\n?$`)
	nameForm      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}\n?$`)
	idForm        = regexp.MustCompile(`^[0-9a-f]{8}\n?$`)
	digestForm    = regexp.MustCompile(`^[0-9a-f]{64}\n?$`)
)

// Rows is where the tokens are kept.
type Rows interface {
	EnsureCredentialTables(ctx context.Context) error
	MCPTokens(ctx context.Context) ([]postgres.MCPToken, error)
	CountMCPTokens(ctx context.Context) (int64, error)
	AddMCPToken(ctx context.Context, t postgres.MCPToken) error
	UseMCPToken(ctx context.Context, id string, at time.Time) error
	RevokeMCPTokens(ctx context.Context, nameOrID string, at time.Time) ([]postgres.MCPToken, error)
}

// Store is the tokens as last read. It may be used by several goroutines.
type Store struct {
	rows   Rows
	former string // the file of before, "" for none
	log    *slog.Logger

	mu         sync.Mutex
	tokens     []postgres.MCPToken
	unreadable bool
	used       map[string]time.Time
	written    map[string]time.Time
	imported   bool
	ready      bool

	writing sync.WaitGroup
}

// New is a store that has read nothing yet: it knows no token until Refresh.
func New(rows Rows, former string, log *slog.Logger) *Store {
	return &Store{rows: rows, former: former, log: log, used: map[string]time.Time{}, written: map[string]time.Time{}}
}

// Refresh reads the tokens again. One failure is said once, and no token is valid until the table is read again.
func (s *Store) Refresh(ctx context.Context) {
	tokens, err := s.read(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil:
	case postgres.Kind(err) == "UndefinedTableError":
		tokens = nil
	default:
		if !s.unreadable {
			s.log.Error(fmt.Sprintf("The MCP tokens cannot be read (%s): no token is accepted", kindOf(err)))
		}
		s.tokens, s.unreadable = nil, true
		return
	}
	s.tokens, s.unreadable = tokens, false
	for _, t := range tokens {
		if _, known := s.used[t.ID]; !known && !t.LastUsed.IsZero() {
			s.used[t.ID] = t.LastUsed
		}
	}
}

func (s *Store) read(ctx context.Context) ([]postgres.MCPToken, error) {
	s.mu.Lock()
	ready, imported := s.ready, s.imported
	s.mu.Unlock()
	if !ready {
		if err := s.rows.EnsureCredentialTables(ctx); err != nil {
			return nil, err
		}
	}
	if !imported {
		if err := s.importFormer(ctx); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.ready = true
	s.mu.Unlock()
	return s.rows.MCPTokens(ctx)
}

// Keep reads the tokens again every few seconds, until ctx ends.
func (s *Store) Keep(ctx context.Context) {
	for {
		s.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(refreshEvery):
		}
	}
}

// importFormer writes the file of before into the table while that is empty, then puts it aside.
func (s *Store) importFormer(ctx context.Context) error {
	done := func() {
		s.mu.Lock()
		s.imported = true
		s.mu.Unlock()
	}
	if _, err := os.Stat(s.former); s.former == "" || errors.Is(err, fs.ErrNotExist) {
		done()
		return nil
	}
	count, err := s.rows.CountMCPTokens(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		done()
		return nil
	}
	content, err := os.ReadFile(s.former)
	if err != nil {
		return err
	}
	tokens, err := formerTokens(content)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if err := s.rows.AddMCPToken(ctx, t); err != nil {
			return err
		}
	}
	if err := os.Rename(s.former, s.former+".imported"); err != nil {
		return err
	}
	s.log.Info(fmt.Sprintf("%d MCP token(s) of %s moved into PostgreSQL", len(tokens), s.former))
	done()
	return nil
}

// badFile is a file of before that is not exactly what was written: it is refused whole.
type badFile string

func (b badFile) Error() string { return string(b) }

func kindOf(err error) string {
	var bad badFile
	if errors.As(err, &bad) {
		return "ValueError"
	}
	return postgres.Kind(err)
}

// formerTokens reads the file of before.
func formerTokens(content []byte) ([]postgres.MCPToken, error) {
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, badFile(err.Error())
	}
	record, _ := value.(*pyjson.Object)
	entries, listed := record.Get("tokens").([]any)
	if record == nil || !pyjson.Equal(record.Get("format"), 1) || !listed {
		return nil, badFile("not a token file of this version")
	}
	var tokens []postgres.MCPToken
	for _, one := range entries {
		entry, is := one.(*pyjson.Object)
		if !is {
			return nil, badFile("an entry is not an object")
		}
		text := func(key string, form *regexp.Regexp) (string, bool) {
			said, is := entry.Get(key).(string)
			return said, is && form.MatchString(said)
		}
		id, ok := text("id", idForm)
		if !ok || slices.ContainsFunc(tokens, func(t postgres.MCPToken) bool { return t.ID == id }) {
			return nil, badFile("an entry has no valid id, or shares it")
		}
		t := postgres.MCPToken{ID: id}
		if t.Name, ok = text("name", nameForm); !ok {
			return nil, badFile("entry " + id + " has no valid name")
		}
		if t.Digest, ok = text("sha256", digestForm); !ok {
			return nil, badFile("entry " + id + " has no valid digest")
		}
		moment := func(key string) (time.Time, bool) {
			said, _ := entry.Get(key).(string)
			at, err := time.Parse(stamp, said)
			return at, err == nil
		}
		if t.CreatedAt, ok = moment("created_at"); !ok {
			return nil, badFile("entry " + id + " has no valid created_at")
		}
		if t.EndsAt, ok = moment("expires_at"); !ok {
			return nil, badFile("entry " + id + " has no valid expires_at")
		}
		if entry.Get("revoked_at") != nil {
			if t.RevokedAt, ok = moment("revoked_at"); !ok {
				return nil, badFile("entry " + id + " has an invalid revoked_at")
			}
		}
		tokens = append(tokens, t)
	}
	return tokens, nil
}

// Readable says whether the table could be read the last time.
func (s *Store) Readable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.unreadable
}

func state(t postgres.MCPToken, now time.Time) string {
	switch {
	case !t.RevokedAt.IsZero():
		return Revoked
	case now.Before(t.EndsAt.Truncate(time.Second)):
		return Active
	}
	return Expired
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func written(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(stamp)
}

// Caller is who a token stands for.
type Caller struct {
	Name, ID, EndsAt string
}

// Verify gives the caller a presented token stands for. Nothing is said of why there is none. A token that opens has its
// last use written, in the background.
func (s *Store) Verify(ctx context.Context, presented string) (Caller, bool) {
	match := presentedForm.FindStringSubmatch(presented)
	if match == nil {
		return Caller{}, false
	}
	wanted, now := digest(presented), pytime.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.tokens, func(t postgres.MCPToken) bool { return t.ID == match[1] })
	if at < 0 {
		return Caller{}, false
	}
	t := s.tokens[at]
	if subtle.ConstantTimeCompare([]byte(t.Digest), []byte(wanted)) != 1 || state(t, now) != Active {
		return Caller{}, false
	}
	s.used[t.ID] = now
	if now.Sub(s.written[t.ID]) >= useEvery {
		s.written[t.ID] = now
		ctx := context.WithoutCancel(ctx)
		s.writing.Go(fault.Guarded(s.log, "Could not write a token's last use", func() {
			if err := s.rows.UseMCPToken(ctx, t.ID, now); err != nil {
				s.log.Debug(fmt.Sprintf("Could not write a token's last use: %v", err))
			}
		}))
	}
	return Caller{Name: t.Name, ID: t.ID, EndsAt: t.EndsAt.UTC().Format(stamp)}, true
}

// Close waits for what is being written.
func (s *Store) Close() { s.writing.Wait() }

// said is a token as it is shown: never its digest.
func said(t postgres.MCPToken) *pyjson.Object {
	return pyjson.Obj("id", t.ID, "name", t.Name, "created_at", written(t.CreatedAt), "expires_at", written(t.EndsAt),
		"revoked_at", written(t.RevokedAt))
}

// Entries are every token as the operator sees it: none while the table cannot be read.
func (s *Store) Entries() []*pyjson.Object {
	now := pytime.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := []*pyjson.Object{}
	for _, t := range s.tokens {
		entry := said(t)
		entry.Set("state", state(t, now))
		entry.Set("last_used_at", written(s.used[t.ID]))
		entries = append(entries, entry)
	}
	return entries
}

// Create makes a token for a name, valid so many days. It gives the token, which is shown once and kept nowhere, and its
// entry.
func (s *Store) Create(ctx context.Context, name string, days int) (string, *pyjson.Object, error) {
	if !nameForm.MatchString(name) {
		return "", nil, refuse.NotPossiblef("A token's name is 1 to 40 lowercase letters, digits or dashes, such as claude-mac")
	}
	if days < 1 || days > MostDays {
		return "", nil, refuse.NotPossiblef("A token lasts 1 to %d days", MostDays)
	}
	s.Refresh(ctx)
	now := pytime.Now()
	s.mu.Lock()
	tokens, unreadable := s.tokens, s.unreadable
	s.mu.Unlock()
	if unreadable {
		return "", nil, refuse.NotPossiblef("The tokens cannot be read now: try again in a moment")
	}
	valid := 0
	for _, t := range tokens {
		if state(t, now) != Active {
			continue
		}
		if t.Name == name {
			return "", nil, refuse.NotPossiblef("A token named %s is still valid: revoke it first", name)
		}
		valid++
	}
	if valid >= MostValid {
		return "", nil, refuse.NotPossiblef("%d tokens are valid already: revoke one first", MostValid)
	}
	id := ""
	for id == "" || slices.ContainsFunc(tokens, func(t postgres.MCPToken) bool { return t.ID == id }) {
		random := make([]byte, 4)
		rand.Read(random)
		id = hex.EncodeToString(random)
	}
	random := make([]byte, 32)
	rand.Read(random)
	token := "wata_mcp_" + id + "_" + base64.RawURLEncoding.EncodeToString(random)
	t := postgres.MCPToken{ID: id, Name: name, Digest: digest(token), CreatedAt: now, EndsAt: now.Add(time.Duration(days) * 24 * time.Hour)}
	if err := s.rows.AddMCPToken(ctx, t); err != nil {
		return "", nil, err
	}
	s.Refresh(ctx)
	return token, said(t), nil
}

// Revoke revokes the valid tokens of a name, or the one of an id, and gives their entries.
func (s *Store) Revoke(ctx context.Context, nameOrID string) ([]*pyjson.Object, error) {
	revoked, err := s.rows.RevokeMCPTokens(ctx, nameOrID, pytime.Now())
	if err != nil {
		return nil, err
	}
	if len(revoked) == 0 {
		return nil, refuse.NotPossiblef("No valid token is named %s or has that id", nameOrID)
	}
	s.Refresh(ctx)
	entries := make([]*pyjson.Object, len(revoked))
	for i, t := range revoked {
		entries[i] = said(t)
	}
	return entries, nil
}
