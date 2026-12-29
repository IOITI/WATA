package postgres_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

func digest(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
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
		"a token of Claude's": func(db *postgres.DB) error {
			if err := db.EnsureCredentialTables(t.Context()); err != nil {
				return err
			}
			return db.AddMCPToken(t.Context(), postgres.MCPToken{ID: "one", Name: "A Mac", Digest: digest("made up"), CreatedAt: time.Now(), EndsAt: time.Now()})
		},
	} {
		if err := write(postgrestest.New(t).Open(t, nil)); err != nil {
			t.Errorf("%s, before the tables: %v", name, err)
		}
	}
}

func TestACredentialIsReplacedAndTakenOff(t *testing.T) {
	db, rows := opened(t)
	ctx := t.Context()
	before, err := db.Credentials(ctx)
	checks, wrong := db.CredentialChecks(ctx)
	if err != nil || wrong != nil || len(before)+len(checks) != 0 {
		t.Errorf("before the tables: %v, %v, %v, %v", before, err, checks, wrong)
	}
	first := vault.Row{Name: vault.TelegramBot, Public: pyjson.Obj("chat_id", "42"), Sealed: pyjson.Obj("format", 1), Readers: []string{"telegram", "trader"}, Fingerprint: "…1234", SetBy: "10.0.0.1"}
	second := vault.Row{Name: vault.TelegramBot, Public: pyjson.Obj(), Sealed: pyjson.Obj("format", 2), Readers: []string{"admin"}}
	done(t, db.KeepCredential(ctx, first))
	adds := func(c vault.Row, want bool) {
		t.Helper()
		if added, err := db.AddCredential(ctx, c); err != nil || added != want {
			t.Errorf("%s is added: %t, and not %t (%v)", c.Name, added, want, err)
		}
	}
	adds(second, false)
	holds(t, rows, "credential", `{"name": "telegram.bot", "public": {"chat_id": "42"}, "sealed": {"format": 1}, "set_at": "now", "set_by": "10.0.0.1", "readers": ["telegram", "trader"], "fingerprint": "…1234"}`)
	write(t, rows, "UPDATE credential SET set_at = '2026-01-05T10:00:00Z'")
	done(t, db.KeepCredential(ctx, second))
	holds(t, rows, "credential", `{"name": "telegram.bot", "public": {}, "sealed": {"format": 2}, "set_at": "now", "readers": ["admin"]}`)
	adds(vault.Row{Name: vault.CapitalLogin, Public: pyjson.Obj("é", 1), Sealed: pyjson.Obj(), Readers: []string{"capital_feed"}, SetBy: "console"}, true)
	listed, err := db.Credentials(ctx)
	if err != nil || len(listed) != 2 || listed[0].Name != vault.CapitalLogin || listed[0].Public.Get("é") != int64(1) || listed[0].SetBy != "console" || listed[0].Sealed != nil ||
		listed[1].Name != vault.TelegramBot || listed[1].Readers[0] != "admin" || listed[1].Fingerprint != "" || time.Since(listed[1].SetAt).Abs() > time.Minute {
		t.Errorf("the credentials: %+v, %v", listed, err)
	}

	for _, name := range []string{vault.TelegramBot, vault.CapitalLogin} {
		done(t, db.RecordCheck(ctx, name, "trader", false, "Answered 401"), db.RecordCheck(ctx, name, "admin", true, ""))
		write(t, rows, "UPDATE credential_check SET checked_at = '2026-01-05T10:00:00Z' WHERE role = 'trader'")
		done(t, db.RecordCheck(ctx, name, "trader", true, "Answered 200"))
	}
	removes := func(want bool) {
		t.Helper()
		if removed, err := db.RemoveCredential(ctx, vault.TelegramBot); err != nil || removed != want {
			t.Errorf("a credential is taken off: %t, and not %t (%v)", removed, want, err)
		}
	}
	removes(true)
	removes(false)
	checks, err = db.CredentialChecks(ctx)
	gives(t, "the checks", checks, err, `[{"Name":"capital.login","Role":"admin","At":"now","OK":true,"Detail":""},{"Name":"capital.login","Role":"trader","At":"now","OK":true,"Detail":"Answered 200"}]`)
	if left, err := db.Credentials(ctx); err != nil || len(left) != 1 {
		t.Errorf("the credentials left: %+v, %v", left, err)
	}
}

func TestSaxosTokensAreRenewedOnlyOverThoseThatWereRead(t *testing.T) {
	db, rows := opened(t)
	ctx, ends := t.Context(), time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	for _, made := range []bool{false, true} {
		if made {
			done(t, db.CreateTables(ctx))
		}
		tokens, err := db.SaxoTokens(ctx, "live")
		gives(t, "the tokens there are not", tokens, err, `{"Sealed":null,"Generation":0}`)
		if login, there, err := db.SaxoLogin(ctx, "live"); err != nil || there {
			t.Errorf("a login there is not: %+v, %v", login, err)
		}
	}
	renews := func(over int64, sealed string, want bool) {
		t.Helper()
		renewed, err := db.RenewSaxoTokens(ctx, "live", over, postgres.RenewedTokens{Sealed: pyjson.Obj("sealed", sealed), AccessEndsAt: ends, RefreshEndsAt: ends.Add(time.Hour), By: "trader"})
		write(t, rows, "UPDATE saxo_token SET saved_at = now() - interval '2 hours' WHERE sealed->>'sealed' = 'first'")
		if err != nil || renewed != want {
			t.Errorf("tokens are renewed over %d: %t, and not %t (%v)", over, renewed, want, err)
		}
	}
	if written, err := db.RenewSaxoTokens(ctx, "live", 0, postgres.RenewedTokens{Sealed: pyjson.Obj(), AccessEndsAt: ends.Add(-time.Hour), RefreshEndsAt: ends.Add(-time.Minute), By: "position_monitor"}); err != nil || !written {
		t.Errorf("the first tokens: %t, %v", written, err)
	}
	write(t, rows, "UPDATE saxo_token SET saved_at = now() - interval '2 hours', generation = 0")
	renews(0, "first", true)
	renews(0, "by another that read none", false)
	renews(1, "second", true)
	tokens, err := db.SaxoTokens(ctx, "live")
	if err != nil || tokens.Generation != 2 || tokens.Sealed.Get("sealed") != "second" {
		t.Errorf("the tokens: %+v, %v", tokens, err)
	}
	const whole = `{"sealed": {"sealed": "second"}, "saved_at": "now", "saved_by": "trader", "generation": 2, "environment": "live", "access_expires_at": "2027-01-05T10:00:00Z", "refresh_expires_at": "2027-01-05T11:00:00Z"`
	holds(t, rows, "saxo_token", whole+`}`)

	// A login that lapsed is said once, then reminded of by one service, until tokens are there again.
	lapses := func(environment, refusal string, want bool) {
		t.Helper()
		if first, err := db.SaxoLoginLapsed(ctx, environment, refusal); err != nil || first != want {
			t.Errorf("the first to say that it lapsed: %t, and not %t (%v)", first, want, err)
		}
	}
	due := func(every time.Duration, want bool) {
		t.Helper()
		if is, err := db.SaxoReminderDue(ctx, "live", every); err != nil || is != want {
			t.Errorf("a reminder after %s is due: %t, and not %t (%v)", every, is, want, err)
		}
	}
	due(0, false)
	lapses("live", "invalid_grant", true)
	lapses("live", "", false)
	lapses("simulation", "", true) // which has no row yet
	write(t, rows, "UPDATE saxo_token SET needs_authorization_since = now() - interval '1 hour'")
	login, there, err := db.SaxoLogin(ctx, "live")
	if since := time.Since(login.LapsedSince); err != nil || !there || !login.HasToken || login.SavedBy != "trader" || !login.AccessEndsAt.Equal(ends) || !login.RefreshEndsAt.Equal(ends.Add(time.Hour)) ||
		login.Refusal != "invalid_grant" || since < 59*time.Minute || since > 61*time.Minute || time.Since(login.SavedAt).Abs() > time.Minute {
		t.Errorf("a login that lapsed: %+v, %v", login, err)
	}
	if login, there, err := db.SaxoLogin(ctx, "simulation"); err != nil || !there || login.HasToken {
		t.Errorf("a login that never was: %+v, %v", login, err)
	}
	due(2*time.Hour, false)
	due(time.Hour, true)
	due(time.Minute, false) // it was just reminded of
	done(t, db.NoteSaxoRefusal(ctx, "live", strings.Repeat("é", 501)))
	if kept := texts(t, rows, "SELECT last_refusal FROM saxo_token WHERE environment = 'live'"); kept[0] != strings.Repeat("é", 500) {
		t.Errorf("the refusal kept is %s", kept)
	}
	write(t, rows, "DELETE FROM saxo_token WHERE environment = 'simulation'")
	renews(2, "second", true)
	holds(t, rows, "saxo_token", strings.Replace(whole, `"generation": 2`, `"generation": 3`, 1)+`}`)
	due(0, false)
}

// The tokens of the file there was before are moved in once.
func TestSaxosTokensAreAddedOnlyWhereThereIsNone(t *testing.T) {
	db, rows := opened(t)
	ctx, ends := t.Context(), time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	adds := func(sealed string) {
		t.Helper()
		done(t, db.AddSaxoTokens(ctx, "live", postgres.RenewedTokens{Sealed: pyjson.Obj("sealed", sealed), AccessEndsAt: ends, RefreshEndsAt: ends.Add(time.Hour), By: sealed}))
	}
	adds("first")
	adds("second")
	holds(t, rows, "saxo_token", `{"sealed": {"sealed": "first"}, "saved_at": "now", "saved_by": "first", "generation": 1, "environment": "live", "access_expires_at": "2027-01-05T10:00:00Z", "refresh_expires_at": "2027-01-05T11:00:00Z"}`)
	_, err := db.SaxoLoginLapsed(ctx, "simulation", "")
	done(t, err)
	for environment, want := range map[string]bool{"live": true, "simulation": false, "another": false} {
		if kept, err := db.SaxoTokensKept(ctx, environment); err != nil || kept != want {
			t.Errorf("%s has tokens: %t, and not %t (%v)", environment, kept, want, err)
		}
	}
}

func TestALoginsLinkAndItsCodeServeOnce(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).CreateTables)
	ctx := t.Context()
	expects := func(environment, state string, lasts time.Duration) {
		t.Helper()
		done(t, db.ExpectSaxoLogin(ctx, environment, digest(state), time.Now().Add(lasts)))
	}
	comesBack := func(state, want string) {
		t.Helper()
		if environment, err := db.SaxoLoginExpected(ctx, digest(state)); err != nil || environment != want {
			t.Errorf("a login of %s is for %q, and not %q (%v)", state, environment, want, err)
		}
	}
	comesBack("a state", "")
	expects("live", "one before", time.Minute)
	expects("live", "a state", time.Minute)
	expects("simulation", "another", -time.Second)
	expects("simulation", "another", time.Minute)
	comesBack("another", "simulation")
	expects("simulation", "too old", -time.Second)
	comesBack("one before", "")
	comesBack("too old", "")
	comesBack("a state", "live")
	comesBack("a state", "")

	claims := func(environment, role, want string) {
		t.Helper()
		sealed, err := db.ClaimSaxoCode(ctx, environment, role)
		if err != nil || (sealed == nil) != (want == "") || sealed != nil && sealed.Get("code") != want {
			t.Errorf("%s takes %v, and not %q (%v)", role, sealed, want, err)
		}
	}
	claims("live", "trader", "") // a link was made, and no code came
	done(t, db.HandOverSaxoCode(ctx, "live", pyjson.Obj("code", "first"), "10.0.0.1"), db.HandOverSaxoCode(ctx, "live", pyjson.Obj("code", "second"), "10.0.0.2"))
	claims("simulation", "trader", "")
	claims("live", "trader", "second")
	claims("live", "position_monitor", "")
	holds(t, rows, "saxo_auth_code", `{"sealed": {"code": "second"}, "consumed_at": "now", "consumed_by": "trader", "environment": "live", "submitted_at": "now", "submitted_by": "10.0.0.2"}`,
		`{"environment": "simulation", "state_sha256": "`+digest("too old")+`", "state_expires_at": "now"}`)
	for ago, want := range map[string]string{"9 minutes 50 seconds": "third", "10 minutes 1 second": ""} { // Saxo's own ends within minutes
		done(t, db.HandOverSaxoCode(ctx, "live", pyjson.Obj("code", "third"), ""))
		write(t, rows, "UPDATE saxo_auth_code SET submitted_at = now() - $1::text::interval", ago)
		claims("live", "trader", want)
	}
}

func TestATokenOfClaudesIsKeptUsedAndRevoked(t *testing.T) {
	db, rows := opened(t, (*postgres.DB).EnsureCredentialTables, (*postgres.DB).EnsureCredentialTables)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 14, 10, 0, 0, time.UTC)
	token := func(id, name string, made time.Time, lasts time.Duration) postgres.MCPToken {
		return postgres.MCPToken{ID: id, Name: name, Digest: digest(id), CreatedAt: made, EndsAt: made.Add(lasts)}
	}
	revoked := token("c", "A Mac", at.Add(-time.Minute), time.Hour)
	revoked.RevokedAt = at
	done(t, db.AddMCPToken(ctx, token("a", "A Mac", at, time.Hour)), db.AddMCPToken(ctx, token("a", "Another", at, time.Hour)), db.AddMCPToken(ctx, token("b", "A Mac", at.Add(-time.Hour), time.Hour)),
		db.AddMCPToken(ctx, revoked), db.AddMCPToken(ctx, token("d", "A PC", at.Add(time.Minute), time.Hour)), db.UseMCPToken(ctx, "a", at.Add(time.Second)))
	if count, err := db.CountMCPTokens(ctx); err != nil || count != 4 {
		t.Errorf("%d tokens: %v", count, err)
	}
	reads := func(want string) []postgres.MCPToken {
		t.Helper()
		all, err := db.MCPTokens(ctx)
		order := ""
		for _, one := range all {
			order += one.ID
		}
		if err != nil || order != want {
			t.Errorf("the tokens: %+v, %v", all, err)
		}
		return all
	}
	reads("bcad")
	revokes := func(nameOrID string, later time.Duration, want string) {
		t.Helper()
		gone, err := db.RevokeMCPTokens(ctx, nameOrID, at.Add(later))
		ids := ""
		for _, one := range gone {
			ids += one.ID
			if one.Name == "" || one.CreatedAt.IsZero() || one.EndsAt.IsZero() || !one.RevokedAt.Equal(at.Add(later)) {
				t.Errorf("a token revoked: %+v", one)
			}
		}
		if err != nil || ids != want {
			t.Errorf("%s revokes %q, and not %q: %v", nameOrID, ids, want, err)
		}
	}
	revokes("A Mac", 0, "a") // b had just ended, and c was revoked
	revokes("A Mac", time.Second, "")
	revokes("d", time.Second, "d")
	revokes("nobody's", 0, "")
	if all := reads("bcad"); len(all) != 4 || all[2].Name != "A Mac" || all[2].Digest != digest("a") || !all[2].LastUsed.Equal(at.Add(time.Second)) || !all[2].RevokedAt.Equal(at) || !all[0].LastUsed.IsZero() {
		t.Errorf("the tokens: %+v", all)
	}
	if kept := texts(t, rows, "SELECT count(*)::text FROM mcp_token WHERE revoked_at IS NULL"); kept[0] != "1" {
		t.Errorf("%s tokens were never revoked", kept)
	}
}
