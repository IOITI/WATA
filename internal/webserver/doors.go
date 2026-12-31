package webserver

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

// Where the other services come, on Docker's own network. No address is looked at there: their token is asked for.
const (
	signalPath = "/internal/signal"
	warmPath   = "/internal/warm"
	alertsPath = "/internal/webhook"
	pollPath   = "/latest-signals"
)

var inside = []string{pollPath, signalPath, warmPath, alertsPath}

// known are the addresses that the rest is taken from: this machine's, Docker's on a Mac, and the four that TradingView sends its
// alerts from. Traefik lets in the same ones (deploy/docker-compose.yml). None of a person's own goes here: this repository is public.
var known = []string{
	"127.0.0.1", "192.168.65.1",
	"52.89.214.238", "34.212.75.30", "54.218.53.128", "52.32.178.7",
}

// doors are the tokens that open the service: an alert brings TradingView's, the other services theirs. The address of an
// alert, seen by someone, opens nothing inside.
type doors struct {
	read   *vault.Credentials
	tokens *vault.WebTokens
}

// closed says that no token at all opens one of the two.
func (d doors) closed(name string) bool { return len(d.tokens.Accepted(name, time.Now())) == 0 }

// opens says whether a token opens one of the two. A row that this service could not open is no token, and neither is the
// file of before then: it holds the token of before any rotation.
func (d doors) opens(name, token string) bool {
	if d.read.Source(name) == vault.Unreadable {
		return false
	}
	return slices.ContainsFunc(d.tokens.Accepted(name, time.Now()), func(one string) bool {
		return subtle.ConstantTimeCompare([]byte(token), []byte(one)) == 1
	})
}

// fromInside is the guard of what the other services alone ask.
func (d *desk) fromInside(r *http.Request) error {
	header, _ := web.Header(r, "Authorization")
	scheme, token, _ := strings.Cut(header, " ")
	if token = pytext.Strip(token); token == "" || !strings.EqualFold(scheme, "Bearer") {
		return web.Refuse(http.StatusUnauthorized, "Not authenticated").Saying("WWW-Authenticate", "Bearer")
	}
	if !d.opens(vault.InternalToken, token) {
		return web.Refuse(http.StatusUnauthorized, "Unauthorized")
	}
	return nil
}

// fromKnown answers what comes from a known address, and refuses the rest, but for what the other services ask.
//
// It goes by the path that the routes go by. One made from the Host header, which the caller writes, would let anyone in:
// a request of the webhook whose host is "x/latest-signals?" would be one of the inside.
func (d *desk) fromKnown(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(inside, r.URL.Path) {
			caller := callerOf(r)
			_, _ = fmt.Fprintf(d.out, "Incoming request from IP: %s\n", caller)
			if !slices.Contains(known, caller) {
				d.log.Warn("Forbidden access attempt from IP: " + caller)
				(&web.Content{
					Status: http.StatusInternalServerError, Type: "text/plain; charset=utf-8", Body: []byte("Internal Server Error"),
				}).ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// callerOf is the address a request comes from: the first of those that Traefik says it was sent on from.
func callerOf(r *http.Request) string {
	if forwarded, _ := web.Header(r, "X-Forwarded-For"); forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		return pytext.Strip(first)
	}
	return hostOf(r)
}

// hostOf is the address of who is connected: Traefik's for what comes from outside.
func hostOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
