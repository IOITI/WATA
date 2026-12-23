// Package saxologin is WATA's login to Saxo as the console shows it, and as the operator renews it.
//
// The console reads neither the secrets of Saxo's apps nor its tokens: it reads what the row of the tokens says of them (when
// they were saved, when they end, since when the login lapsed), the keys of the apps, which are public, and it writes the
// code of a login, sealed for the services that log in to Saxo. One of them takes it within seconds.
//
// A login is asked with a link the console makes: its state is random, kept hashed for ten minutes and used once, checked
// when Saxo sends the browser back (Pages) or when the operator pastes the address. A code pasted alone has no state.
package saxologin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

// A link is good for so long.
const linkLasts = 10 * time.Minute

// longestCode is that of one Saxo gives, in characters.
const longestCode = 2048

// Login is WATA's to Saxo.
type Login struct {
	Config *config.Config
	// The rows are read through connections that cannot write, and written through the one that can.
	Rows, Writer *postgres.DB
	// Vault knows the public keys the code is sealed with, and the app that config.json still holds.
	Vault *vault.Reader
	// Variable reads the environment's variables: os.Getenv when nil.
	Variable func(name string) string
}

// Known is what the health and the events read of it: never a token.
func (l *Login) Known(ctx context.Context) (health.Login, error) {
	row, there, _, err := l.row(ctx)
	return health.Login{Stored: there, Token: row.HasToken, Expired: over(row.RefreshEndsAt, time.Minute)}, err
}

func (l *Login) row(ctx context.Context) (row postgres.SaxoLogin, there bool, environment string, err error) {
	at, err := saxo.EnvironmentOf(l.Config)
	if err != nil {
		return row, false, "", err
	}
	row, there, err = l.Rows.SaxoLogin(ctx, at.Name)
	return row, there, at.Name, err
}

// over says whether a token that ends at a moment is taken for ended, some time before it is.
func over(end time.Time, before time.Duration) bool {
	return end.IsZero() || pytime.Now().After(end.Add(-before))
}

// Status is its state for the accounts the services trade, and what the link to renew it needs.
func (l *Login) Status(ctx context.Context) (*pyjson.Object, error) {
	row, there, environment, err := l.row(ctx)
	if err != nil {
		return nil, err
	}
	redirect := login.Redirect(l.Config, l.Variable)
	apps, err := l.apps(ctx)
	if err != nil {
		return nil, err
	}
	where := "none" // the services may still read the token file of before, which the console does not
	if there {
		where = "database"
	}
	return pyjson.Obj(
		"has_token", row.HasToken, "saved_at", moment(row.SavedAt),
		"access_token_expires_at", moment(row.AccessEndsAt), "refresh_token_expires_at", moment(row.RefreshEndsAt),
		"access_token_expired", over(row.AccessEndsAt, 2*time.Minute), "refresh_token_expired", over(row.RefreshEndsAt, time.Minute),
		"needs_authorization_since", moment(row.LapsedSince), "last_refusal", orNull(row.Refusal),
		"environment", environment, "where", where, "saved_by", orNull(row.SavedBy), "redirect_url", orNull(redirect),
		"callback", strings.HasSuffix(strings.TrimRight(redirect, "/"), login.CallbackPath), "apps", apps,
		"authorization_url", nil, // made when it is asked, with a state of its own (Authorize)
	), nil
}

func moment(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return pytime.ISO(at.UTC())
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// apps are Saxo's applications that WATA may log in as, by the environment of each, with their public key alone.
func (l *Login) apps(ctx context.Context) (*pyjson.Object, error) {
	rows, err := l.Rows.Credentials(ctx)
	if err != nil {
		return nil, err
	}
	apps := &pyjson.Object{}
	for _, environment := range saxo.Environments {
		app := pyjson.Obj("set", false, "app_key", nil, "fingerprint", nil)
		for _, row := range rows {
			if row.Name == appName(environment) {
				app = pyjson.Obj("set", true, "app_key", row.Public.Get("app_key"), "fingerprint", orNull(row.Fingerprint))
			}
		}
		apps.Set(environment, app)
	}
	return apps, nil
}

func appName(environment string) string { return "saxo." + environment + ".app" }

// Authorize gives the address of Saxo's login page, for the accounts named, or for those the services trade.
func (l *Login) Authorize(ctx context.Context, named *string) (string, error) {
	environment, err := l.environment(named)
	if err != nil {
		return "", err
	}
	redirect := login.Redirect(l.Config, l.Variable)
	if redirect == "" {
		return "", refuse.NotPossiblef("No redirect address: SAXO_REDIRECT_URL in .env, or the app's in config.json")
	}
	key, err := l.appKey(ctx, environment.Name)
	if err != nil {
		return "", err
	}
	random := make([]byte, 24)
	rand.Read(random) //nolint:errcheck // it never fails
	state := base64.RawURLEncoding.EncodeToString(random)
	if err := l.Writer.ExpectSaxoLogin(ctx, environment.Name, digest(state), pytime.Now().Add(linkLasts)); err != nil {
		return "", err
	}
	var query strings.Builder
	for i, one := range [][2]string{{"response_type", "code"}, {"client_id", key}, {"redirect_uri", redirect}, {"state", state}} {
		if i > 0 {
			query.WriteByte('&')
		}
		query.WriteString(one[0] + "=" + url.QueryEscape(one[1]))
	}
	return environment.Authorize + "?" + query.String(), nil
}

func digest(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

func (l *Login) environment(named *string) (saxo.Environment, error) {
	if named == nil || *named == "" {
		return saxo.EnvironmentOf(l.Config)
	}
	environment, known := saxo.EnvironmentNamed(*named)
	if !known {
		return environment, refuse.Invalidf("Saxo's environments are %s", strings.Join(saxo.Environments, ", "))
	}
	return environment, nil
}

func (l *Login) appKey(ctx context.Context, environment string) (string, error) {
	apps, err := l.apps(ctx)
	if err != nil {
		return "", err
	}
	key := apps.In(environment).Get("app_key")
	if !pyjson.Truthy(key) {
		key = l.Vault.Former(appName(environment)).Get("app_key")
	}
	if !pyjson.Truthy(key) {
		return "", refuse.NotPossiblef("No Saxo %s app is set: set it in Configuration, Credentials", environment)
	}
	return pytext.Str(key), nil
}

// HandOver seals the code Saxo sent back for the services that log in to it, and says for which accounts. With a state, it
// says which, and must be one the console made, fresh and not used yet.
func (l *Login) HandOver(ctx context.Context, code string, state *string, by string) (string, error) {
	code = pytext.Strip(code)
	if code == "" || pytext.Len(code) > longestCode || strings.ContainsFunc(code, pytext.IsSpace) {
		return "", refuse.Invalidf("That is not a code of Saxo's")
	}
	environment, err := l.environment(nil)
	if state != nil {
		var expected string
		if expected, err = l.Writer.SaxoLoginExpected(ctx, digest(*state)); err != nil {
			return "", err
		}
		if expected == "" {
			return "", refuse.NotPossiblef("This login's link is unknown, used or older than ten minutes: authorise again")
		}
		environment, err = l.environment(&expected)
	}
	if err != nil {
		return "", err
	}
	_, missing, err := l.Vault.Keys.For(vault.SaxoReaders)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		return "", refuse.NotPossiblef("No public key for %s: the install script makes them", strings.Join(missing, ", "))
	}
	sealed, err := login.SealCode(environment.Name, code, l.Vault.Keys)
	if err != nil {
		return "", err
	}
	return environment.Name, l.Writer.HandOverSaxoCode(ctx, environment.Name, sealed, by)
}
