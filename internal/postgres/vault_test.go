package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/vault"
)

// sealing is Go and Python writing the credentials and Saxo's login, with keys Go made. The tables are made by the first
// that writes one.
type sealing struct {
	*beside
	root   string // the server's folder of keys
	short  string // one where a service has none
	states []string
}

func TestTheCredentialsTablesBesidePython(t *testing.T) {
	s := &sealing{root: t.TempDir(), short: t.TempDir()}
	if made, err := vault.MakeKeys(s.root, vault.Roles); err != nil || !slices.Equal(made, vault.Roles) {
		t.Fatal(made, err)
	}
	if _, err := vault.MakeKeys(s.short, []string{"web_server", "telegram"}); err != nil {
		t.Fatal(err)
	}
	none := func(*postgres.DB, context.Context) error { return nil }
	setBeside(t, postgrestest.New, none, func(b *beside) {
		s.beside, b.opened = b, s.openRow
		s.readCredentials()
		s.readLogin()
	}, func(b *beside) {
		of := func(call func(environment string)) func() { return func() { call(s.environment()) } }
		remind, handOver, claim := of(s.remind), of(s.handOver), of(s.claim)
		oneOf(b,
			s.keepCredential, s.keepCredential, s.removeCredential, s.recordCheck, s.readCredentials, s.readCredentials,
			s.renewTokens, s.renewTokens, s.renewTokens, s.lapse, s.lapse, remind, remind, s.refuse, s.readLogin, s.readLogin,
			s.expect, s.expect, s.useState, handOver, handOver, claim, claim, claim, s.later, s.later, s.later,
		)()
	})
}

func TestWhoeverWritesFirstMakesTheVaultsTables(t *testing.T) {
	root := t.TempDir()
	if _, err := vault.MakeKeys(root, vault.Roles); err != nil {
		t.Fatal(err)
	}
	row, err := vault.SealRow(vault.WebhookToken, pyjson.Obj("token", vault.NewToken()), "console", vault.Keys{Folder: root})
	if err != nil {
		t.Fatal(err)
	}
	for name, write := range map[string]func(*postgres.DB) error{
		"a credential":       func(db *postgres.DB) error { return db.KeepCredential(t.Context(), row) },
		"a credential, once": func(db *postgres.DB) error { _, err := db.AddCredential(t.Context(), row); return err },
		"a login expected": func(db *postgres.DB) error {
			return db.ExpectSaxoLogin(t.Context(), "live", digest("a state"), time.Now())
		},
		"a login's code, given": func(db *postgres.DB) error { return db.HandOverSaxoCode(t.Context(), "live", row.Sealed, "") },
	} {
		if err := write(postgrestest.New(t).Open(t, nil)); err != nil {
			t.Errorf("%s, before the tables: %v", name, err)
		}
	}
}

// made says whether the tables are.
func (s *sealing) made() bool {
	return len(texts(s.t, s.rows[0], "SELECT 'made' WHERE to_regclass('saxo_token') IS NOT NULL")) > 0
}

// open gives what is sealed under a name, as each of its readers opens it.
func (s *sealing) open(name string, sealed any) any {
	envelope, is := sealed.(*pyjson.Object)
	if !is {
		return sealed
	}
	opened := pyjson.Obj()
	for _, role := range vault.ReadersOf(envelope) {
		private, err := s.container(role).Private()
		if err != nil {
			s.t.Fatal(err)
		}
		value, err := vault.Open(name, envelope, role, private)
		if err != nil {
			s.t.Fatal(err)
		}
		opened.Set(role, value)
	}
	return opened
}

func (s *sealing) openRow(table, row string) string {
	kept := object(s.t, row)
	name, _ := kept.Get("name").(string)
	environment, _ := kept.Get("environment").(string)
	switch table {
	case "saxo_token":
		name = "saxo." + environment + ".tokens"
	case "saxo_auth_code":
		name = "saxo." + environment + ".code"
	}
	return string(pyjson.MustMarshal(kept.Set("sealed", s.open(name, kept.Get("sealed"))), pyjson.Style{Unicode: true}))
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	read, is := value.(*pyjson.Object)
	if !is {
		t.Fatalf("no object: %s", text)
	}
	return read
}

// container is the folder of keys a service's container is given.
func (s *sealing) container(role string) vault.Keys {
	folder := filepath.Join(s.root, "containers", role)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		s.t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(s.root, role), filepath.Join(folder, "own"))
	_ = os.Symlink(filepath.Join(s.root, "public"), filepath.Join(folder, "public"))
	return vault.Keys{Folder: folder}
}

func (s *sealing) credential() (name string, value *pyjson.Object) {
	c := oneOf(s.beside, vault.Catalog...)
	value = pyjson.Obj()
	for _, part := range c.Parts {
		value.Set(part.Key, oneOf(s.beside, "a made-up one, 1234", "é 5678 made up", "short"))
	}
	if c.Name == vault.HeartbeatURL {
		value.Set("url", "https://Watch.example/abc?x=1")
	}
	return c.Name, value
}

func (s *sealing) keepCredential() {
	name, value := s.credential()
	keys, by, missing := vault.Keys{Folder: s.root}, oneOf(s.beside, "10.0.0.1", "console", ""), s.IntN(3) == 0
	if s.IntN(5) == 0 {
		keys.Folder = s.short
	}
	python := s.asked("src.vault.writer:put", name, value, postgrestest.By{Object: pyjson.Obj("by", null(by), "keys_dir", keys.Folder, "only_if_missing", missing)})
	python.refused = strings.ReplaceAll(python.refused, "python -m src.vault keygen", "watactl vault keygen") // the Go's own command
	row, err := vault.SealRow(name, value, by, keys)
	written := err == nil
	if err == nil && missing {
		written, err = s.db.AddCredential(s.t.Context(), row)
	} else if err == nil {
		err = s.db.KeepCredential(s.t.Context(), row)
	}
	s.same("a credential kept", s.gave(written, err), python)
}

func (s *sealing) removeCredential() {
	name, _ := s.credential()
	removed, err := s.db.RemoveCredential(s.t.Context(), name)
	s.same("a credential removed", s.gave(removed, err), s.asked("src.vault.store:remove", name))
}

func (s *sealing) recordCheck() {
	name, _ := s.credential()
	role, ok, detail := oneOf(s.beside, vault.Roles...), s.IntN(2) == 0, oneOf(s.beside, "", "Answered 200", strings.Repeat("é", 501))
	s.same("a check", s.done(s.db.RecordCheck(s.t.Context(), name, role, ok, detail)), s.asked("src.vault.store:record_check", name, role, ok, null(detail)))
}

func (s *sealing) readCredentials() {
	ctx := s.t.Context()
	listed, err := s.db.Credentials(ctx)
	rows := []any{}
	for _, c := range listed {
		readers := []any{}
		for _, one := range c.Readers {
			readers = append(readers, one)
		}
		rows = append(rows, pyjson.Obj("name", c.Name, "public", c.Public, "readers", readers, "fingerprint", null(c.Fingerprint), "set_at", c.SetAt, "set_by", null(c.SetBy)))
	}
	s.same("the credentials", s.gave(rows, err), s.asked("src.vault.store:listed"))

	checks, err := s.db.CredentialChecks(ctx)
	seen := []any{}
	for _, c := range checks {
		seen = append(seen, pyjson.Obj("name", c.Name, "role", c.Role, "checked_at", c.At, "ok", c.OK, "detail", null(c.Detail)))
	}
	s.same("the checks", s.gave(seen, err), s.asked("src.vault.store:checks"))

	names := []string{vault.TelegramBot, vault.WebhookToken, vault.SaxoLiveApp, "no.such"}
	sealed, err := s.db.SealedCredentials(ctx, names)
	ours, theirs := pyjson.Obj(), pyjson.Obj()
	read, asked := s.python.Ask("src.vault.store:read", names)
	if err != nil || asked != nil {
		s.t.Fatal(err, asked)
	}
	for _, name := range names {
		if envelope := sealed[name]; envelope != nil {
			ours.Set(name, s.open(name, envelope))
		}
		if row, is := read.(*pyjson.Object).Get(name).(*pyjson.Object); is {
			theirs.Set(name, s.open(name, row.Get("sealed")))
		}
	}
	s.same("the envelopes", s.gave(ours, nil), s.gave(theirs, nil))
}

const adminSaxo = "src.admin.saxo:AdminSaxo."

func (s *sealing) environment() string { return oneOf(s.beside, "live", "live", "simulation") }

// login makes a call of the token store of a service that logs in to Saxo.
func (s *sealing) login(method, environment, role string, arguments ...any) answer {
	return s.asked("src.saxo_authen.token_store:DbTokenStore."+method, append([]any{postgrestest.Of{Object: pyjson.Obj(
		"environment", environment, "role", role, "folder", s.root, "keys_dir", s.container(role).Folder)}}, arguments...)...)
}

// admin is what the admin's side of Saxo's login is made of.
func (s *sealing) admin(environment string) postgrestest.Of {
	return postgrestest.Of{Object: pyjson.Obj("keys_dir", s.root, "settings", pyjson.Obj("saxo_auth.env", environment, "authentication.saxo.app_config_object",
		pyjson.Obj("AppKey", "a1b2", "AppSecret", "c3d4", "RedirectUrls", []any{"https://admin.example/api/saxo/callback"})))}
}

func (s *sealing) seal(name string, value *pyjson.Object) *pyjson.Object {
	readers, missing, err := vault.Keys{Folder: s.root}.For(vault.SaxoReaders)
	if err != nil || len(missing) > 0 {
		s.t.Fatal(missing, err)
	}
	envelope, err := vault.Seal(name, value, readers)
	if err != nil {
		s.t.Fatal(err)
	}
	return envelope
}

func (s *sealing) renewTokens() {
	ctx, environment := s.t.Context(), s.environment()
	held, err := s.db.SaxoTokens(ctx, environment)
	if err != nil {
		s.t.Fatal(err)
	}
	over := max(0, held.Generation+int64(oneOf(s.beside, 0, 0, 0, 1, -1)))
	saved, by := pytime.Now().Truncate(time.Second), oneOf(s.beside, "trader", "watchlist_manager (spool)")
	data := pyjson.Obj("access_token", s.id("access"), "refresh_token", s.id("refresh"), "date_saved", pytime.ISO(saved))
	tokens := postgres.RenewedTokens{By: by}
	if s.IntN(4) > 0 {
		data.Set("expires_in", 1200)
		tokens.AccessEndsAt = saved.Add(20 * time.Minute)
	}
	if s.IntN(4) > 0 {
		data.Set("refresh_token_expires_in", 2400)
		tokens.RefreshEndsAt = saved.Add(40 * time.Minute)
	}
	tokens.Sealed = s.seal("saxo."+environment+".tokens", data)
	before := s.generation(environment)
	written, err := s.db.RenewSaxoTokens(ctx, environment, over, tokens)
	if err != nil && s.made() {
		s.t.Error(err)
	}
	// It never fails, nor says whether it wrote the row: what it cannot write is kept in a file for later.
	if python := s.login("save", environment, "trader", data, over, by); python.refused != "" {
		s.t.Error(python)
	}
	s.same("the tokens renewed", s.gave(written, nil), s.gave(s.generation(environment) != before, nil))
	s.readTokens(environment)
}

// generation is that of the Python's row, 0 without one.
func (s *sealing) generation(environment string) int64 {
	if row, is := s.row(environment).(*pyjson.Object); is {
		return row.Get("generation").(int64)
	}
	return 0
}

func (s *sealing) row(environment string) any {
	row, err := s.python.Ask("src.saxo_authen.token_store:DbTokenStore._row", postgrestest.Of{Object: pyjson.Obj(
		"environment", environment, "role", "trader", "folder", s.root, "keys_dir", s.root)})
	if err != nil {
		s.t.Fatal(err)
	}
	return row
}

func (s *sealing) readTokens(environment string) {
	name := "saxo." + environment + ".tokens"
	tokens, err := s.db.SaxoTokens(s.t.Context(), environment)
	ours, theirs := pyjson.Obj("sealed", nil, "generation", tokens.Generation), pyjson.Obj("sealed", nil, "generation", 0)
	if tokens.Sealed != nil {
		ours.Set("sealed", s.open(name, tokens.Sealed))
	}
	if row, is := s.row(environment).(*pyjson.Object); is {
		theirs.Set("generation", row.Get("generation"))
		if sealed, is := row.Get("sealed").(string); is {
			theirs.Set("sealed", s.open(name, object(s.t, sealed)))
		}
	}
	s.same("the tokens", s.gave(ours, err), s.gave(theirs, nil))
}

func (s *sealing) readLogin() {
	environment := s.environment()
	login, there, err := s.db.SaxoLogin(s.t.Context(), environment)
	var row any
	if there {
		row = pyjson.Obj("has_token", login.HasToken, "saved_at", login.SavedAt, "access_expires_at", login.AccessEndsAt, "refresh_expires_at", login.RefreshEndsAt,
			"needs_authorization_since", login.LapsedSince, "last_refusal", null(login.Refusal), "saved_by", null(login.SavedBy))
	}
	s.same("the login", s.gave(row, err), s.asked(adminSaxo+"_token_row", s.admin(environment), environment))
	s.readTokens(environment)
}

func (s *sealing) lapse() {
	environment, refusal := s.environment(), oneOf(s.beside, "", "Saxo said no: é", "invalid_grant")
	first, err := s.db.SaxoLoginLapsed(s.t.Context(), environment, refusal)
	s.sameOrRefused("a login lapsed", s.gave(first, err), s.login("needs_authorization", environment, "trader", null(refusal)))
}

func (s *sealing) remind(environment string) {
	every := oneOf(s.beside, 0, 60, 1800)
	due, err := s.db.SaxoReminderDue(s.t.Context(), environment, time.Duration(every)*time.Second)
	s.sameOrRefused("a reminder", s.gave(due, err), s.login("reminder_due", environment, "trader", every))
}

func (s *sealing) refuse() {
	environment, refusal := s.environment(), oneOf(s.beside, "Saxo refused", strings.Repeat("é", 501))
	// The Python says nothing of a failure to write it.
	_ = s.db.NoteSaxoRefusal(s.t.Context(), environment, refusal)
	s.same("a refusal", s.done(nil), s.login("note_refusal", environment, "trader", refusal))
}

func digest(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

func (s *sealing) expect() {
	environment := s.environment()
	link, err := s.python.Ask(adminSaxo+"authorize", s.admin(environment), environment)
	if err != nil {
		s.t.Fatal(err)
	}
	address, err := url.Parse(link.(string))
	if err != nil {
		s.t.Fatal(err)
	}
	state := address.Query().Get("state")
	s.states = append(s.states, state)
	s.same("a login expected", s.done(s.db.ExpectSaxoLogin(s.t.Context(), environment, digest(state), time.Now().Add(10*time.Minute))), s.done(nil))
}

func (s *sealing) useState() {
	state := "unknown"
	if len(s.states) > 0 && s.IntN(4) > 0 {
		state = s.states[max(0, len(s.states)-1-s.IntN(3))]
	}
	environment, err := s.db.SaxoLoginExpected(s.t.Context(), digest(state))
	s.sameOrRefused("a login that comes back", s.gave(null(environment), err), s.asked(adminSaxo+"_state_environment", s.admin("live"), state))
}

func (s *sealing) handOver(environment string) {
	code, by := s.id("code")[5:]+"-made-up", oneOf(s.beside, "10.0.0.1", "")
	sealed := s.seal("saxo."+environment+".code", pyjson.Obj("code", code))
	python := s.asked(adminSaxo+"hand_over", s.admin(environment), code, postgrestest.By{Object: pyjson.Obj("environment", environment, "by", null(by))})
	s.same("a code handed over", s.gave(environment, s.db.HandOverSaxoCode(s.t.Context(), environment, sealed, by)), python)
}

func (s *sealing) claim(environment string) {
	role := oneOf(s.beside, vault.SaxoReaders...)
	envelope, err := s.db.ClaimSaxoCode(s.t.Context(), environment, role)
	var value any
	if envelope != nil {
		private, unread := s.container(role).Private()
		if unread != nil {
			s.t.Fatal(unread)
		}
		if value, err = vault.Open("saxo."+environment+".code", envelope, role, private); err != nil {
			s.t.Fatal(err)
		}
	}
	s.sameOrRefused("a code claimed", s.gave(value, err), s.login("claim_code", environment, role))
}

// later makes a moment of the login an older one, on both sides, at the edge of what still counts or long gone, and asks for
// what rests on it. Once in a while it makes the credentials those of another version, or leaves half of a login, which no
// call does.
func (s *sealing) later() {
	environment := s.environment()
	if !s.made() {
		return
	}
	aged := func(table, column string, ago time.Duration) {
		s.both("UPDATE "+table+" SET "+column+" = $1 WHERE environment = $2 AND "+column+" IS NOT NULL", time.Now().Add(-ago).Truncate(time.Second), environment)
	}
	ago := oneOf(s.beside, 0, time.Minute, 30*time.Minute, 24*time.Hour) + oneOf(s.beside, -time.Minute, 5*time.Second)
	switch s.IntN(7) {
	case 0:
		s.both("UPDATE credential SET readers = '{trader}', set_at = '2026-01-05T10:00:00Z'")
		s.readCredentials()
	case 1:
		s.both("UPDATE saxo_token SET needs_authorization_since = NULL, reminded_at = '2026-01-05T10:00:00Z' WHERE environment = $1", environment)
		s.remind(environment)
	case 2:
		s.handOver(environment)
		s.both("UPDATE saxo_auth_code SET sealed = NULL WHERE environment = $1", environment)
		s.claim(environment)
	case 3:
		s.handOver(environment)
		aged("saxo_auth_code", "submitted_at", oneOf(s.beside, 9*time.Minute, 10*time.Minute+5*time.Second))
		s.claim(environment)
	case 4:
		aged("saxo_auth_code", "state_expires_at", ago)
		s.useState()
	case 5:
		aged("saxo_token", "needs_authorization_since", ago)
		s.remind(environment)
	default:
		aged("saxo_token", "reminded_at", ago)
		s.remind(environment)
	}
}
