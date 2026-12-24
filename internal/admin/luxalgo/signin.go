package luxalgo

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/IOITI/wata/internal/admin/credentials"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/vault"
)

// LuxAlgo's authorisation server, checked against its metadata before a sign-in begins. They are no settings: whoever
// could change them would be given the account's tokens.
const (
	Issuer    = "https://app.luxalgo.com/api/auth"
	metadata  = Issuer + "/.well-known/oauth-authorization-server"
	authorize = Issuer + "/oauth2/authorize"
	token     = Issuer + "/oauth2/token"
	register  = Issuer + "/oauth2/register"
	revoke    = Issuer + "/oauth2/revoke"
)

const (
	// The scopes LuxAlgo's MCP server names: offline_access for a token that renews.
	scopes = "openid profile email offline_access"
	// CallbackPath is where LuxAlgo sends the browser back.
	CallbackPath = "/api/luxalgo/callback"
	stateLasts   = 600.0 // seconds a sign-in that was begun is waited for
	renewBefore  = 120   // seconds before a token lapses
	httpWaits    = 15 * time.Second
)

// Vault is where the sign-in is kept: sealed for the admin alone.
type Vault interface {
	Open(ctx context.Context, name string) (*pyjson.Object, error)
	KeepSignIn(ctx context.Context, name string, parts *pyjson.Object, by string) (*credentials.Change, error)
	Remove(ctx context.Context, name string) (*credentials.Change, error)
}

// SignIn is the admin's sign-in to a LuxAlgo account: OAuth 2.1 with PKCE, the admin a public client that registers
// itself.
type SignIn struct {
	vault Vault
	http  *ask.Client
	now   func() float64

	mu sync.Mutex
	// What a return needs, by its state's digest; and by return address, the client LuxAlgo registered for it.
	pending map[string]pendingSignIn
	clients map[string]string
	refused *string // why LuxAlgo would not renew the sign-in, until signed in again

	renewing sync.Mutex
}

type pendingSignIn struct {
	verifier, redirect, client string
	at                         float64
}

// NewSignIn is a sign-in kept in the vault.
func NewSignIn(vault Vault) *SignIn {
	return &SignIn{
		vault: vault, http: ask.New(httpWaits, time.Minute),
		now:     func() float64 { return float64(time.Now().UnixNano()) / 1e9 },
		pending: map[string]pendingSignIn{}, clients: map[string]string{},
	}
}

func digest(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func random(bytes int) string {
	made := make([]byte, bytes)
	rand.Read(made) //nolint:errcheck // it never fails
	return base64.RawURLEncoding.EncodeToString(made)
}

// form writes pairs as a query or a form's body, in their order.
func form(pairs ...string) string {
	var written strings.Builder
	for i := 0; i < len(pairs); i += 2 {
		if i > 0 {
			written.WriteByte('&')
		}
		written.WriteString(url.QueryEscape(pairs[i]) + "=" + url.QueryEscape(pairs[i+1]))
	}
	return written.String()
}

// send asks the authorisation server, and gives what it answered.
func (s *SignIn) send(ctx context.Context, method, address, kind, body string) (*pyjson.Object, error) {
	headers := map[string]string{"Accept": "*/*"}
	if kind != "" {
		headers["Content-Type"] = kind
	}
	answer, err := s.http.Do(ctx, ask.Request{Method: method, URL: standingIn(address), Headers: headers, Body: []byte(body)})
	if err != nil {
		if silent := (*ask.Unanswered)(nil); errors.As(err, &silent) {
			return nil, refuse.NotPossiblef("LuxAlgo could not be reached: %s", silent.Kind)
		}
		return nil, err
	}
	var said any = pyjson.Obj()
	if len(answer.Body) > 0 {
		if value, err := answer.Read(); err == nil {
			said = value
		}
	}
	object, is := said.(*pyjson.Object)
	if !is {
		return nil, errors.New("LuxAlgo's answer is no object")
	}
	if answer.Status >= 400 {
		why := "HTTP " + strconv.Itoa(answer.Status)
		for _, key := range []string{"error_description", "error"} {
			if value := object.Get(key); pyjson.Truthy(value) {
				why = pytext.Str(value)
				break
			}
		}
		return nil, refuse.NotPossiblef("LuxAlgo refused: %s", pytext.Head(why, 200))
	}
	return object, nil
}

func (s *SignIn) checkServer(ctx context.Context) error {
	said, err := s.send(ctx, http.MethodGet, metadata, "", "")
	if err != nil {
		return err
	}
	var changed []string
	for _, one := range [][2]string{{"issuer", Issuer}, {"authorization_endpoint", authorize},
		{"token_endpoint", token}, {"registration_endpoint", register}} {
		if said.Get(one[0]) != one[1] {
			changed = append(changed, one[0])
		}
	}
	methods, _ := said.Get("code_challenge_methods_supported").([]any)
	proven := false
	for _, method := range methods {
		proven = proven || method == "S256"
	}
	if len(changed) > 0 || !proven {
		if len(changed) == 0 {
			changed = []string{"PKCE"}
		}
		return refuse.NotPossiblef("LuxAlgo's sign-in is not where WATA expects it (%s): nothing was sent",
			strings.Join(changed, ", "))
	}
	return nil
}

func (s *SignIn) registered(ctx context.Context, redirect string) (string, error) {
	s.mu.Lock()
	client, is := s.clients[redirect]
	s.mu.Unlock()
	if is {
		return client, nil
	}
	body, err := pyjson.Marshal(pyjson.Obj("client_name", "WATA admin", "redirect_uris", []any{redirect},
		"grant_types", []any{"authorization_code", "refresh_token"}, "response_types", []any{"code"},
		"token_endpoint_auth_method", "none", "scope", scopes), pyjson.Style{Compact: true, Unicode: true})
	if err != nil {
		return "", err
	}
	said, err := s.send(ctx, http.MethodPost, register, "application/json", string(body))
	if err != nil {
		return "", err
	}
	if !pyjson.Truthy(said.Get("client_id")) {
		return "", refuse.NotPossiblef("LuxAlgo did not register the admin")
	}
	client = pytext.Str(said.Get("client_id"))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[redirect] = client
	return client, nil
}

// prune forgets the sign-ins begun too long ago. It is called with the lock held.
func (s *SignIn) prune() {
	oldest := s.now() - stateLasts
	for state, one := range s.pending {
		if one.at < oldest {
			delete(s.pending, state)
		}
	}
}

// anOrigin says whether text is the address of a page's site: a scheme and a host, with no path. As Python's, it takes
// a line's end after one.
func anOrigin(text string) bool {
	rest, is := strings.CutPrefix(text, "http://")
	if !is {
		rest, is = strings.CutPrefix(text, "https://")
	}
	rest = strings.TrimSuffix(rest, "\n")
	return is && rest != "" && !strings.ContainsFunc(rest, func(r rune) bool {
		return pytext.IsSpace(r) || r == '/' || r == '?' || r == '#'
	})
}

// Begin gives where to send the operator: LuxAlgo's sign-in, coming back to this admin's own address.
func (s *SignIn) Begin(ctx context.Context, origin string) (string, error) {
	if !anOrigin(origin) {
		return "", refuse.Invalidf("A sign-in is begun from the admin's own page")
	}
	redirect := origin + CallbackPath
	if err := s.checkServer(ctx); err != nil {
		return "", err
	}
	client, err := s.registered(ctx, redirect)
	if err != nil {
		return "", err
	}
	verifier, state := random(48), random(24)
	s.mu.Lock()
	s.prune()
	s.pending[digest(state)] = pendingSignIn{verifier, redirect, client, s.now()}
	s.mu.Unlock()
	return standingIn(authorize) + "?" + form("response_type", "code", "client_id", client, "redirect_uri", redirect,
		"scope", scopes, "state", state, "code_challenge", challenge(verifier), "code_challenge_method", "S256",
		"resource", Address, "prompt", "consent"), nil
}

// Finish exchanges the code LuxAlgo gave back for the account's tokens, seals them, and says who is signed in. A nil
// issuer is a return that names none.
func (s *SignIn) Finish(ctx context.Context, code, state, by string, issuer *string) (*pyjson.Object, error) {
	s.mu.Lock()
	s.prune()
	pending, is := s.pending[digest(state)]
	delete(s.pending, digest(state))
	s.mu.Unlock()
	switch {
	case !is:
		return nil, refuse.Invalidf("This sign-in is unknown, used, or older than 10 minutes: sign in again")
	case issuer != nil && *issuer != Issuer:
		return nil, refuse.Invalidf("This sign-in came back from another server than LuxAlgo's: nothing was kept")
	case pytext.Len(code) < 8 || pytext.Len(code) > 2048:
		return nil, refuse.Invalidf("LuxAlgo gave back no code")
	}
	tokens, err := s.send(ctx, http.MethodPost, token, "application/x-www-form-urlencoded", form(
		"grant_type", "authorization_code", "code", code, "redirect_uri", pending.redirect, "client_id", pending.client,
		"code_verifier", pending.verifier, "resource", Address))
	if err != nil {
		return nil, err
	}
	if err := s.keep(ctx, tokens, pending.client, pending.redirect, accountOf(tokens.Get("id_token")), by); err != nil {
		return nil, err
	}
	s.refuse(nil)
	return s.Status(ctx)
}

func (s *SignIn) refuse(why *string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused = why
}

// HandOver finishes with the address the browser landed on, pasted when it could not come back by itself.
func (s *SignIn) HandOver(ctx context.Context, address, by string) (*pyjson.Object, error) {
	query := queryOf(address)
	if said, is := query["error"]; is {
		return nil, refuse.Invalidf("LuxAlgo said: %s", pytext.Head(said, 200))
	}
	var issuer *string
	if named, is := query["iss"]; is {
		issuer = &named
	}
	return s.Finish(ctx, query["code"], query["state"], by, issuer)
}

// queryOf reads the query of an address as Python's urlsplit and parse_qs do: the first value of each name, a name
// without a value left out.
func queryOf(address string) map[string]string {
	address = strings.TrimLeftFunc(address, func(r rune) bool { return r <= ' ' })
	address = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(address)
	address, _, _ = strings.Cut(address, "#")
	_, query, _ := strings.Cut(address, "?")
	found := map[string]string{}
	for _, pair := range strings.Split(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		if value == "" {
			continue
		}
		name, value = unquotePlus(name), unquotePlus(value)
		if _, is := found[name]; !is {
			found[name] = value
		}
	}
	return found
}

// unquotePlus reads a part of a query: a + is a space, a % that begins no byte stays.
func unquotePlus(text string) string {
	return pytext.Unquote(strings.ReplaceAll(text, "+", " "))
}

// accountOf says who signed in, read from the identity token's claims: never checked, it is only said.
func accountOf(idToken any) string {
	const somebody = "a LuxAlgo account"
	parts := strings.Split(pytext.Str(idToken), ".")
	if len(parts) < 2 || strings.ContainsFunc(parts[1], func(r rune) bool { return r > unicode.MaxASCII }) {
		return somebody
	}
	decoded, ok := lenient64(parts[1])
	if !ok {
		return somebody
	}
	value, err := pyjson.Unmarshal(decoded)
	if err != nil {
		return somebody
	}
	claims, _ := value.(*pyjson.Object)
	for _, key := range []string{"email", "name", "preferred_username"} {
		if said := claims.Get(key); pyjson.Truthy(said) {
			return pytext.Head(pytext.Str(said), 254)
		}
	}
	return somebody
}

// lenient64 reads base64 as Python reads it with padding to spare: what is no character of it is passed over, and it ends
// at the padding of its last group.
func lenient64(text string) ([]byte, bool) {
	var kept []byte
	pads := 0
read:
	for _, c := range []byte(text + "===") {
		switch {
		case c == '-':
			c = '+'
		case c == '_':
			c = '/'
		case c == '=':
			pads++
			if at := len(kept) % 4; at >= 2 && at+pads >= 4 {
				break read
			}
			continue
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
		default:
			continue
		}
		kept, pads = append(kept, c), 0
	}
	decoded, err := base64.RawStdEncoding.DecodeString(string(kept))
	return decoded, err == nil
}

func (s *SignIn) keep(ctx context.Context, tokens *pyjson.Object, client, redirect, account, by string) error {
	if !pyjson.Truthy(tokens.Get("access_token")) || !pyjson.Truthy(tokens.Get("refresh_token")) {
		return refuse.NotPossiblef("LuxAlgo gave no token that renews (offline_access)")
	}
	lasts := 3600.0
	if given := tokens.Get("expires_in"); pyjson.Truthy(given) {
		number, is := pyjson.Number(given)
		if text, written := given.(string); written {
			var err error
			number, err = strconv.ParseFloat(pytext.Strip(text), 64)
			is = err == nil
		}
		if !is {
			return errors.New("LuxAlgo said no number of seconds")
		}
		lasts = number
	}
	_, err := s.vault.KeepSignIn(ctx, vault.LuxAlgoOAuth, pyjson.Obj("client_id", client, "redirect_uri", redirect,
		"access_token", tokens.Get("access_token"), "refresh_token", tokens.Get("refresh_token"),
		"expires_at", strconv.FormatInt(int64(s.now()+lasts), 10), "account", account), by)
	return err
}

// opened is the sign-in as it is kept, nil when there is none, and when its token lapses.
func (s *SignIn) opened(ctx context.Context) (*pyjson.Object, int64, error) {
	value, err := s.vault.Open(ctx, vault.LuxAlgoOAuth)
	if err != nil || value.Len() == 0 {
		return nil, 0, err
	}
	expires, err := strconv.ParseInt(pytext.Strip(value.Text("expires_at")), 10, 64)
	return value, expires, err
}

// Bearer is the account's access token, renewed when it is about to lapse; "" signed out or refused.
func (s *SignIn) Bearer(ctx context.Context) (string, error) {
	fresh := func(expires int64) bool { return float64(expires-renewBefore) > s.now() }
	value, expires, err := s.opened(ctx)
	if err != nil || value == nil {
		return "", err
	}
	if fresh(expires) {
		return value.Text("access_token"), nil
	}
	s.renewing.Lock()
	defer s.renewing.Unlock()
	value, expires, err = s.opened(ctx)
	if err != nil || value == nil {
		return "", err
	}
	if fresh(expires) {
		return value.Text("access_token"), nil
	}
	// A refresh token is used once: the answer is kept even when the request that asked has gone.
	ctx = context.WithoutCancel(ctx)
	tokens, err := s.send(ctx, http.MethodPost, token, "application/x-www-form-urlencoded", form(
		"grant_type", "refresh_token", "refresh_token", value.Text("refresh_token"),
		"client_id", value.Text("client_id"), "resource", Address))
	if err == nil {
		// A server that does not turn its refresh tokens keeps the one before.
		if !tokens.Has("refresh_token") {
			tokens.Set("refresh_token", value.Text("refresh_token"))
		}
		err = s.keep(ctx, tokens, value.Text("client_id"), value.Text("redirect_uri"), value.Text("account"), "renewal")
	}
	if err != nil {
		if !refuse.Is(err, refuse.NotPossible) {
			return "", err
		}
		why := "LuxAlgo would not renew the sign-in (" + err.Error() + "): sign in again"
		s.refuse(&why)
		return "", nil
	}
	s.refuse(nil)
	return tokens.Text("access_token"), nil
}

// Status says whether the admin is signed in, as whom and until when; never a token.
func (s *SignIn) Status(ctx context.Context) (*pyjson.Object, error) {
	value, expires, err := s.opened(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	refused := pyjson.OrNull(s.refused)
	s.mu.Unlock()
	if value == nil {
		return pyjson.Obj("signed_in", false, "account", nil, "expires_at", nil, "refused", refused), nil
	}
	return pyjson.Obj("signed_in", true, "account", value.Get("account"), "expires_at", expires, "refused", refused), nil
}

// SignOut revokes the sign-in at LuxAlgo (when it answers) and removes it here.
func (s *SignIn) SignOut(ctx context.Context) (*pyjson.Object, error) {
	value, _, err := s.opened(ctx)
	if err != nil {
		return nil, err
	}
	if value != nil {
		_, err := s.send(ctx, http.MethodPost, revoke, "application/x-www-form-urlencoded", form(
			"token", value.Text("refresh_token"), "token_type_hint", "refresh_token", "client_id", value.Text("client_id")))
		if err != nil && !refuse.Is(err, refuse.NotPossible) {
			return nil, err
		}
		if _, err := s.vault.Remove(ctx, vault.LuxAlgoOAuth); err != nil {
			return nil, err
		}
	}
	s.refuse(nil)
	return s.Status(ctx)
}
