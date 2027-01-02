package admin

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

var inPath = regexp.MustCompile(`\{[^}]*\}`)

// newer are the routes made since the Python ("GET /api/orders/{id}"), or that take more since, by the guards they are behind:
// "session" (only those of a sign-in go without), and "acting" for what acts on WATA or "editing" for what changes its
// configuration.
var newer = map[string][]string{
	"GET /api/system/cluster":                     {"session"},
	"POST /api/system/cluster/create":             {"session", "acting"},
	"POST /api/system/cluster/start":              {"session", "acting"},
	"POST /api/system/cluster/invite":             {"session", "acting"},
	"POST /api/system/cluster/let-in":             {"session", "acting"},
	"POST /api/system/cluster/turn-away":          {"session", "acting"},
	"POST /api/system/cluster/lead":               {"session", "acting"},
	"POST /api/system/cluster/takeover":           {"session", "acting"},
	"POST /api/system/cluster/remove":             {"session", "acting"},
	"GET /api/market-days/causes":                 {"session"},
	"GET /api/market-days/causes/{cause}":         {"session"},
	"POST /api/market-days/notes":                 {"session"},
	"POST /api/research/experiments":              {"session"},
	"GET /api/backtests/{run_id}/sizes":           {"session"},
	"GET /api/backtests/{run_id}/sizes/offer":     {"session"},
	"POST /api/backtests/{run_id}/sizes":          {"session"},
	"GET /api/backtests/{run_id}/twins":           {"session"},
	"POST /api/backtests/{run_id}/twins":          {"session"},
	"GET /api/backtests/{run_id}/twins/{twin_id}": {"session"},
	"GET /api/portfolios":                         {"session"},
	"POST /api/portfolios":                        {"session"},
	"GET /api/portfolios/try":                     {"session"},
	"GET /api/portfolios/partners":                {"session"},
	"GET /api/portfolios/{portfolio_id}":          {"session"},
	"PATCH /api/portfolios/{portfolio_id}":        {"session"},
	"DELETE /api/portfolios/{portfolio_id}":       {"session"},
	"GET /api/docs":                               {"session"},
	"GET /api/docs/search":                        {"session"},
	"GET /api/docs/pages/{section}/{page}":        {"session"},
	"GET /api/docs/pictures/{name}":               {"session"},
	"GET /api/data/assets/{provider}/{key}/bars":  {"session"},

	"POST /api/backtests/{run_id}/cells/{cell}/run": {"session"},
}

// A browser may hold a session of the leader's, whose pages were shown at the address of the server that waits. Signed out there
// while the leader is not reached, it would be signed in again once that one is.
func TestAServerThatWaitsHasTheBrowserForgetTheLeadersSession(t *testing.T) {
	one, _ := made(t, nil)
	handler := newServer(one.desk, []routed{&waitingSession{Settings: one.Settings, desk: one.desk}}, t.TempDir(), slog.New(slog.DiscardHandler))
	ask := func(method, from string) (int, []*http.Cookie) {
		request := httptest.NewRequestWithContext(t.Context(), method, "https://srv2.example.com/api/session", nil)
		request.Header.Set("Origin", from)
		request.AddCookie(&http.Cookie{Name: "__Host-wata_admin_session", Value: "the-leaders"})
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer.Code, (&http.Response{Header: answer.Header()}).Cookies()
	}
	if code, given := ask(http.MethodGet, "https://srv2.example.com"); code != http.StatusUnauthorized || len(given) > 0 {
		t.Errorf("only looked at: %d %q", code, given)
	}
	if code, given := ask(http.MethodDelete, "https://srv2.example.com"); code != http.StatusNoContent || len(given) != 1 || given[0].Value != "" || given[0].MaxAge >= 0 {
		t.Errorf("signed out: %d %q", code, given)
	}
	if code, given := ask(http.MethodDelete, "https://elsewhere.example.com"); code != http.StatusForbidden || len(given) > 0 {
		t.Errorf("by another site: %d %q", code, given)
	}
}

// Nothing is answered to a visitor but the sign-in, and what acts on WATA or changes its configuration is refused while the
// settings say it may not. Every route is asked, so that one put behind the wrong door is seen.
func TestEveryRouteIsBehindItsDoors(t *testing.T) {
	one, handler := made(t, func(c *pyjson.Object) {
		admin, _ := c.Get("admin").(*pyjson.Object)
		admin.Set("actions_enabled", false)
		admin.Set("config_edit_enabled", false)
	})
	if err := one.desk.Credentials.SetPassword("a password of the tests"); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "__Host-wata_admin_session", Value: one.desk.Sessions.Open(one.desk.Credentials.Version())}
	ask := func(method, path string, signedIn bool) (int, string) {
		request := httptest.NewRequestWithContext(t.Context(), method, "https://admin.example.com"+path, nil)
		request.Header.Set("Origin", "https://admin.example.com")
		if signedIn {
			request.AddCookie(cookie)
		}
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer.Code, answer.Body.String()
	}
	type door struct {
		Route  string   `json:"route"`
		Guards []string `json:"guards"`
	}
	held := func(c door) error {
		method, path, _ := strings.Cut(c.Route, " ")
		path = inPath.ReplaceAllString(path, "x")
		if !slices.Contains(c.Guards, "session") {
			// The sign-in and the two returns of a login elsewhere: they answer on their own.
			if code, body := ask(method, path, false); strings.Contains(body, "Not authenticated") {
				return reference.Different(c.Route, fmt.Sprint(code, " ", body), "open to a visitor")
			}
			return nil
		}
		if code, body := ask(method, path, false); code != http.StatusUnauthorized {
			return reference.Different(c.Route+" to a visitor", fmt.Sprint(code, " ", body), "401")
		}
		for guard, said := range map[string]string{
			"acting":  "Operator actions are disabled in the configuration",
			"editing": "Configuration editing is disabled in the configuration",
		} {
			if !slices.Contains(c.Guards, guard) {
				continue
			}
			if code, body := ask(method, path, true); code != http.StatusForbidden || !strings.Contains(body, said) {
				return reference.Different(c.Route, fmt.Sprint(code, " ", body), "403 "+said)
			}
		}
		return nil
	}
	reference.Each(t, "doors", held)
	for route, guards := range newer {
		if err := held(door{route, guards}); err != nil {
			t.Error(err)
		}
	}
}
