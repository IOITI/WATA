package vault

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The web server's two tokens, webhook.token, which TradingView's alerts carry, and internal.token, the Bearer of the other
// services: made by WATA, and rotated.

// graces are how long the token before a rotation is still accepted: TradingView's alerts are changed by hand, one by
// one, and the services that send the internal token are restarted in a few minutes.
var graces = map[string]time.Duration{WebhookToken: time.Hour, InternalToken: 15 * time.Minute}

// Grace is how long the token before a rotation is still accepted; 0 for what is no token.
func Grace(name string) time.Duration { return graces[name] }

// NewToken makes a token: 256 bits, in the 43 characters URLs and headers carry as they are.
func NewToken() string {
	drawn := make([]byte, 32)
	rand.Read(drawn) // never fails: the program ends if the system has no randomness
	return base64.RawURLEncoding.EncodeToString(drawn)
}

// Rotated is a token's value with a new token, the current one kept as the one before.
func Rotated(current *pyjson.Object, now time.Time) *pyjson.Object {
	return pyjson.Obj("token", NewToken(), "previous", current.Get("token"), "rotated_at", pytime.ISO(now.UTC()))
}

// Accepted are the tokens the web server takes at a moment: the current one, and the one before for a while after a
// rotation.
func Accepted(name string, value *pyjson.Object, now time.Time) []string {
	current, _ := value.Get("token").(string)
	if current == "" {
		return nil
	}
	tokens := []string{current}
	previous, _ := value.Get("previous").(string)
	rotated, _ := value.Get("rotated_at").(string)
	if previous != "" && rotated != "" {
		at, aware, err := pytime.Parse(rotated)
		if since := now.Sub(at); err == nil && aware && since >= 0 && since < graces[name] {
			tokens = append(tokens, previous)
		}
	}
	return tokens
}

// WebTokens are the two tokens as a service holds them. A token is never made up: a service that has none refuses, or is
// refused, and says so.
type WebTokens struct {
	read *Credentials
	file func() string
}

// WebTokens gives them: those the service read at its start, or, for one it could not read, the token of the file of
// before, which both were until v0.43.0. The file is read once, when it is first needed.
func (r *Reader) WebTokens(read *Credentials) *WebTokens {
	return &WebTokens{read, sync.OnceValue(r.tokenFile)}
}

func (w *WebTokens) value(name string) *pyjson.Object {
	if value := w.read.Value(name); value != nil || w.read.Source(name) == FromDatabase {
		return value
	}
	if token := w.file(); token != "" {
		return pyjson.Obj("token", token)
	}
	return nil
}

// Accepted are the tokens the web server takes for one of the two, at a moment.
func (w *WebTokens) Accepted(name string, now time.Time) []string {
	return Accepted(name, w.value(name), now)
}

// Why a service has no token to send, or to show.
var (
	errNoInternalToken = errors.New("No internal token: set it from the admin's Credentials (or, on a server not moved to PostgreSQL, run watawebtoken --new)")
	errNoWebhookToken  = errors.New("No TradingView webhook token: set it from the admin's Credentials")
)

// Internal is the token the services send with what they ask of the web server.
func (w *WebTokens) Internal() (string, error) { return w.current(InternalToken, errNoInternalToken) }

// Webhook is the token TradingView's alerts are sent with.
func (w *WebTokens) Webhook() (string, error) { return w.current(WebhookToken, errNoWebhookToken) }

func (w *WebTokens) current(name string, none error) (string, error) {
	token, _ := w.value(name).Get("token").(string)
	if token == "" {
		return "", none
	}
	return token, nil
}
