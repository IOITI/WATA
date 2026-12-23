// Package credentials shows the credentials sealed in PostgreSQL and changes them: what each is, whether it is set, when and
// by whom, its last four characters, and what the services that used it last saw. What the operator enters is sealed with
// the public keys of the services that read it, and is never read back: the console opens only those it reads itself.
package credentials

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// openedOnDemand are those the console opens when it uses them, never at its start: a change of them asks no restart of it.
var openedOnDemand = []string{vault.WebhookToken, vault.InternalToken, vault.AnthropicAPI, vault.LuxAlgoOAuth}

// elsewhere are those whose place of before is in the environment of another container, which the console never has.
var elsewhere = []string{vault.CapitalLogin, vault.HeartbeatURL}

// Vault is the credentials as the console has them.
type Vault struct {
	// The rows are read through connections that cannot write, and written through the one that can.
	Rows, Writer *postgres.DB
	// Reader opens what the console reads itself.
	Reader *vault.Reader
	// Feed is the Capital.com feed's state, where its login is said, nil without one.
	Feed func(ctx context.Context) (*pyjson.Object, error)

	seen struct { // whether a Telegram bot is set, which the pages ask often
		sync.Mutex
		at  time.Time
		set bool
	}
}

// Listed is what the page shows of each.
func (v *Vault) Listed(ctx context.Context) (*pyjson.Object, error) {
	rows, err := v.Rows.Credentials(ctx)
	if err != nil {
		return nil, err
	}
	all, err := v.Rows.CredentialChecks(ctx)
	if err != nil {
		return nil, err
	}
	checks := map[string][]*pyjson.Object{}
	for _, one := range all {
		checks[one.Name] = append(checks[one.Name], pyjson.Obj(
			"name", one.Name, "role", one.Role, "checked_at", one.At, "ok", one.OK, "detail", orNull(one.Detail),
		))
	}
	if login := v.feedsLogin(ctx); login != nil {
		checks[vault.CapitalLogin] = []*pyjson.Object{login}
	}
	items := make([]*pyjson.Object, len(vault.Catalog))
	for i, credential := range vault.Catalog {
		at := slices.IndexFunc(rows, func(row vault.Row) bool { return row.Name == credential.Name })
		var row vault.Row
		if at >= 0 {
			row = rows[at]
		}
		parts := make([]*pyjson.Object, len(credential.Parts))
		for i, part := range credential.Parts {
			parts[i] = pyjson.Obj("key", part.Key, "label", part.Label, "secret", part.Secret, "expected", part.Expected)
		}
		public, checked := row.Public, checks[credential.Name]
		if public == nil {
			public = &pyjson.Object{}
		}
		if checked == nil {
			checked = []*pyjson.Object{}
		}
		var setAt, grace any
		if at >= 0 {
			setAt = row.SetAt
		}
		if kept := vault.Grace(credential.Name); kept > 0 {
			grace = int(kept / time.Second)
		}
		items[i] = pyjson.Obj(
			"name", credential.Name, "label", credential.Label, "readers", credential.Readers, "parts", parts, "generated", credential.Generated,
			"signed_in", credential.SignedIn, "old_place", credential.OldPlace, "where", v.where(credential.Name, at >= 0), "public", public,
			"fingerprint", orNull(row.Fingerprint), "set_at", setAt, "set_by", orNull(row.SetBy), "checks", checked, "grace_seconds", grace,
		)
	}
	return pyjson.Obj("keys", orNull(v.missingKeys()), "items", items), nil
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// where says where a credential is: in the database, still at its place of before, nowhere, or unknown from here.
func (v *Vault) where(name string, inTheDatabase bool) string {
	switch {
	case inTheDatabase:
		return string(vault.FromDatabase)
	case slices.Contains(elsewhere, name):
		return "unknown"
	case v.Reader.Former(name) != nil:
		return string(vault.FromFormerPlace)
	}
	return string(vault.Missing)
}

// feedsLogin is what the Capital.com feed says of its login, in its own state.
func (v *Vault) feedsLogin(ctx context.Context) *pyjson.Object {
	if v.Feed == nil {
		return nil
	}
	state, err := v.Feed(ctx)
	if err != nil || state.Len() == 0 {
		return nil
	}
	named, _ := state.Get("state").(string)
	detail, _ := state.Get("detail").(string)
	return pyjson.Obj(
		"role", "capital_feed", "checked_at", state.Get("updated_at"), "ok", !slices.Contains([]string{"no_credentials", "login_refused", "error"}, named),
		"detail", strings.TrimRight(named+": "+detail, ": "),
	)
}

// missingKeys says why nothing can be sealed or opened here, "" when all can: the keys are made by the install.
func (v *Vault) missingKeys() string {
	found, missing, err := v.Reader.Keys.For(vault.Roles)
	switch {
	case err != nil:
		return err.Error()
	case len(found) == 0:
		return "No key here: credentials are sealed with the services' keys, which the install script makes on the server " +
			"(python -m src.vault keygen)"
	case len(missing) > 0:
		return "No key for " + strings.Join(missing, ", ") + ": the install script makes them (python -m src.vault keygen)"
	}
	return ""
}

func known(name string) (vault.Credential, error) {
	credential, is := vault.Named(name)
	if !is {
		return credential, refuse.Invalidf("%s is not one of WATA's credentials", name)
	}
	return credential, nil
}

// put seals a value and writes it.
func (v *Vault) put(ctx context.Context, name string, value *pyjson.Object, by string) error {
	if why := v.missingKeys(); why != "" {
		return refuse.NotPossiblef("%s", why)
	}
	row, err := vault.SealRow(name, value, by, v.Reader.Keys)
	if err != nil {
		return refuse.NotPossiblef("%s", err)
	}
	return v.Writer.KeepCredential(ctx, row)
}

// RestartedBy are the services that apply a change of a credential at their next start.
func (v *Vault) RestartedBy(credential vault.Credential) []string {
	return slices.DeleteFunc(slices.Clone(credential.Readers), func(role string) bool {
		return role == v.Reader.Role && slices.Contains(openedOnDemand, credential.Name)
	})
}

// Change is what a credential became.
type Change struct {
	Credential  vault.Credential
	Fingerprint string
	Services    []string // which apply it at their next start
	Kept        any      // for how many seconds the token before is still taken, nil without one
}

// Set checks what the operator entered and seals it.
func (v *Vault) Set(ctx context.Context, name string, parts *pyjson.Object, by string) (*Change, error) {
	credential, err := known(name)
	switch {
	case err != nil:
		return nil, err
	case credential.Generated:
		return nil, refuse.Invalidf("%s is made by WATA: rotate it", credential.Label)
	case credential.SignedIn:
		return nil, refuse.Invalidf("%s is kept by signing in from its page, never typed", credential.Label)
	}
	return v.keep(ctx, credential, parts, by)
}

// KeepSignIn seals what a sign-in gave: its tokens, renewed ones too.
func (v *Vault) KeepSignIn(ctx context.Context, name string, parts *pyjson.Object, by string) (*Change, error) {
	credential, err := known(name)
	switch {
	case err != nil:
		return nil, err
	case !credential.SignedIn:
		return nil, refuse.Invalidf("%s is not kept by signing in", credential.Label)
	}
	return v.keep(ctx, credential, parts, by)
}

func (v *Vault) keep(ctx context.Context, credential vault.Credential, parts *pyjson.Object, by string) (*Change, error) {
	value, err := vault.Check(credential.Name, parts)
	if err != nil {
		return nil, refuse.Invalidf("%s", err)
	}
	if err := v.put(ctx, credential.Name, value, by); err != nil {
		return nil, err
	}
	return &Change{Credential: credential, Fingerprint: vault.Fingerprint(credential.Name, value), Services: v.RestartedBy(credential)}, nil
}

// Rotate makes a new token, the one before still taken for a while.
func (v *Vault) Rotate(ctx context.Context, name, by string) (*Change, error) {
	credential, err := known(name)
	if err != nil {
		return nil, err
	}
	if !credential.Generated {
		return nil, refuse.Invalidf("%s is entered, not made: replace it", credential.Label)
	}
	current, err := v.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	value := vault.Rotated(current, time.Now())
	if err := v.put(ctx, name, value, by); err != nil {
		return nil, err
	}
	change := &Change{Credential: credential, Fingerprint: vault.Fingerprint(name, value), Services: v.RestartedBy(credential)}
	if current.Len() > 0 {
		change.Kept = int(vault.Grace(name) / time.Second)
	}
	return change, nil
}

// Remove takes a credential off.
func (v *Vault) Remove(ctx context.Context, name string) (*Change, error) {
	credential, err := known(name)
	if err != nil {
		return nil, err
	}
	removed, err := v.Writer.RemoveCredential(ctx, name)
	if err != nil {
		return nil, err
	}
	if !removed {
		return nil, refuse.NotPossiblef("%s has no row to remove", credential.Label)
	}
	return &Change{Credential: credential, Services: v.RestartedBy(credential)}, nil
}

// Open gives a credential that the console reads itself, as it is now; nil when it has none.
func (v *Vault) Open(ctx context.Context, name string) (*pyjson.Object, error) {
	credential, err := known(name)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(credential.Readers, v.Reader.Role) {
		return nil, refuse.NotPossiblef("The admin does not read %s", credential.Label)
	}
	value, err := v.Reader.Open(ctx, name)
	if closed := (*vault.Closed)(nil); errors.As(err, &closed) {
		return nil, refuse.NotPossiblef("%s cannot be opened by the admin: %s", credential.Label, closed)
	}
	return value, err
}

// seenFor is how long what was seen of the Telegram bot stands.
const seenFor = time.Minute

// TelegramSet says whether WATA has a Telegram bot, and so whether something can be said there; known is false when the
// credentials cannot be read.
func (v *Vault) TelegramSet(ctx context.Context) (set, known bool) {
	v.seen.Lock()
	defer v.seen.Unlock()
	if !v.seen.at.IsZero() && time.Since(v.seen.at) < seenFor {
		return v.seen.set, true
	}
	rows, err := v.Rows.Credentials(ctx)
	if err != nil {
		return false, false
	}
	set = slices.ContainsFunc(rows, func(row vault.Row) bool { return row.Name == vault.TelegramBot }) || v.Reader.Former(vault.TelegramBot) != nil
	v.seen.at, v.seen.set = time.Now(), set
	return set, true
}
