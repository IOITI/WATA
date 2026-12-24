// Package operator is the one person the admin is for: how they sign in, what the configuration lets them do from there,
// and the record of what they did.
package operator

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/web"
)

// Desk is where the operator signs in, and what checks each of their requests.
type Desk struct {
	Credentials *Credentials
	Sessions    *Sessions
	Proxies     *Proxies
	Trail       *Trail
	Log         *slog.Logger

	Secure    bool // the session's cookie, only over HTTPS
	ActionsOn bool // admin.actions_enabled
	EditingOn bool // admin.config_edit_enabled

	throttle Throttle
}

// cookie is the name of the session's. With this start, a browser only takes it over HTTPS, for this very host and all of
// its paths: a page of a sibling domain cannot give one.
func (d *Desk) cookie() string {
	if d.Secure {
		return "__Host-wata_admin_session"
	}
	return "wata_admin_session"
}

func (d *Desk) token(r *http.Request) string {
	cookie, err := r.Cookie(d.cookie())
	if err != nil {
		return ""
	}
	return cookie.Value
}

// Stand makes a request one of the operator's, with a session of the desk's own, held in token and opened again once it
// has ended: the request by which the front asks its own console what the browser was answered.
func (d *Desk) Stand(r *http.Request, token *string) {
	version := d.Credentials.Version()
	if !d.Sessions.Alive(*token, version) {
		*token = d.Sessions.Open(version)
	}
	r.Header.Del("Cookie")
	r.AddCookie(&http.Cookie{Name: d.cookie(), Value: *token})
}

// SignedIn is the guard of what only the operator is answered.
func (d *Desk) SignedIn(r *http.Request) error {
	if token := d.token(r); token == "" || !d.Sessions.Use(token, d.Credentials.Version()) {
		return web.Refuse(http.StatusUnauthorized, "Not authenticated")
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	return d.sameOrigin(r)
}

// sameOrigin refuses what changes something and was not sent by the admin's own page.
func (d *Desk) sameOrigin(r *http.Request) error {
	if origin := hostOf(r.Header.Get("Origin")); origin != "" && origin == r.Host {
		return nil
	}
	d.Log.Warn(fmt.Sprintf("Refused cross-origin %s %s from %s", r.Method, r.URL.Path, d.Address(r)))
	return web.Refuse(http.StatusForbidden, "Cross-origin request refused")
}

func hostOf(origin string) string {
	_, rest, _ := strings.Cut(origin, "//")
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// StillSignedIn says whether the session of a request is there yet, for an answer that goes on: that is no use of it.
func (d *Desk) StillSignedIn(r *http.Request) bool {
	return d.Sessions.Alive(d.token(r), d.Credentials.Version())
}

// MayAct is the guard of what acts on WATA.
func (d *Desk) MayAct(*http.Request) error {
	if !d.ActionsOn {
		return web.Refuse(http.StatusForbidden, "Operator actions are disabled in the configuration")
	}
	return nil
}

// MayEdit is the guard of what changes the configuration.
func (d *Desk) MayEdit(*http.Request) error {
	if !d.EditingOn {
		return web.Refuse(http.StatusForbidden, "Configuration editing is disabled in the configuration")
	}
	return nil
}

// Address is where the operator's request comes from.
func (d *Desk) Address(r *http.Request) string { return d.Proxies.Address(r) }

// Record writes down what the operator did by a request, and announces it.
func (d *Desk) Record(r *http.Request, action, detail string) {
	d.Trail.Add(d.Address(r), action, detail)
}

type login struct {
	Body struct {
		Password string  `json:"password"`
		Code     *string `json:"code"` // the one-time one, once the second factor is on
	} `body:"json"`
}

// SignIn opens a session.
func (d *Desk) SignIn(r *http.Request, in *login) (any, error) {
	if err := d.sameOrigin(r); err != nil {
		return nil, err
	}
	address := d.Address(r)
	if wait := d.throttle.Admit(address); wait > 0 {
		refused := web.Refuse(http.StatusTooManyRequests, "Too many failed attempts")
		return nil, refused.With("retry_after", wait).Saying("Retry-After", fmt.Sprint(wait))
	}
	defer d.throttle.Release(address)
	if !d.Credentials.Configured() {
		d.Log.Warn(fmt.Sprintf("Login attempt from %s while no admin password is set", address))
		return nil, web.Refuse(http.StatusServiceUnavailable, "No admin password is set. Run wataadminpasswd on the server.")
	}
	second := d.Credentials.SecondFactor()
	right := d.Credentials.Verify(in.Body.Password)
	if right && second {
		// Only once the password is right: a code is used up when it is taken.
		right = in.Body.Code != nil && d.Credentials.VerifyCode(*in.Body.Code)
	}
	if !right {
		locked := d.throttle.Failed(address)
		d.Log.Warn("Failed admin login from " + address)
		if locked {
			d.Record(r, "login locked", "Too many failed attempts")
		}
		// The same answer whichever of the two was wrong.
		if second {
			return nil, web.Refuse(http.StatusUnauthorized, "Invalid password or code")
		}
		return nil, web.Refuse(http.StatusUnauthorized, "Invalid password")
	}
	d.throttle.Succeeded(address)
	token := d.Sessions.Open(d.Credentials.Version())
	d.Record(r, "login", "")
	return d.answering(token, d.Sessions.Most), nil
}

// SignOut ends the session of a request.
func (d *Desk) SignOut(r *http.Request, _ *struct{}) (any, error) {
	d.Sessions.Close(d.token(r))
	return d.answering("", 0), nil
}

// answering gives the browser a session to keep, or has it forget the one it has. A browser only forgets a __Host- cookie
// told as it was given.
func (d *Desk) answering(token string, long time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		kept := &http.Cookie{
			Name: d.cookie(), Value: token, Path: "/", MaxAge: int(long / time.Second), Secure: d.Secure, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		}
		if token == "" {
			kept.MaxAge = -1
		}
		http.SetCookie(w, kept)
		w.WriteHeader(http.StatusNoContent)
	})
}
