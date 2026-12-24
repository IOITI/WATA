package admin

import (
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/web"
)

// unsaid are those that Python leaves out of what it says of itself.
var unsaid = []string{"GET /api/healthz", "GET /api/luxalgo/callback", "GET /api/saxo/callback", "GET /assets/{path:path}", "GET /{path:path}"}

// made is a console on the example's configuration, in a folder of its own, with nothing of WATA around it.
func made(t *testing.T, change func(c *pyjson.Object)) (*console, http.Handler) {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	read, err := pyjson.UnmarshalString(strings.ReplaceAll(string(example), `"/app/`, `"`+folder+`/`))
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(read.(*pyjson.Object))
	}
	c, err := config.Parse(pyjson.MustMarshal(read, pyjson.Style{}))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := SettingsFrom(c)
	if err != nil {
		t.Fatal(err)
	}
	log := &logging.Log{Logger: slog.New(slog.DiscardHandler), Secrets: &logging.Secrets{}}
	one, err := open(c, settings, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(one.close)
	pages := filepath.Join(folder, "static")
	for name, content := range map[string]string{
		"index.html": "<!doctype html>", "favicon.svg": "<svg/>", "assets/index-1a.js": "1", "assets/pine-worker-Ab_1-2.js": "2",
		"assets/vela-pine-worker-x.js": "3", "assets/pine-worker-x.js.map": "{}", "manifest.webmanifest": "{}",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(pages, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pages, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return one, newServer(one.desk, one.parts, pages, log.Logger)
}

func TestTheConsoleHasPythonsRoutes(t *testing.T) {
	one, _ := made(t, nil)
	server := web.NewServer(slog.New(slog.DiscardHandler), nil)
	doors := one.desk.Doors(server)
	for _, part := range one.parts {
		part.Routes(doors)
	}
	described := map[string]string{}
	for _, route := range server.Described() {
		described[fmt.Sprintf("%s %s", route.Get("method"), route.Get("path"))] = string(pyjson.MustMarshal(route, pyjson.Style{SortKeys: true, Unicode: true}))
	}
	reference.Each(t, "routes", func(c struct {
		Route     string `json:"route"`
		Described string `json:"described"`
	}) error {
		if described[c.Route] != c.Described {
			return reference.Different(c.Route, described[c.Route], c.Described)
		}
		delete(described, c.Route)
		return nil
	})
	maps.DeleteFunc(described, func(name, _ string) bool { return slices.Contains(unsaid, name) })
	if !t.Failed() && len(described) > 0 {
		t.Errorf("Python has no such routes: %v", slices.Sorted(maps.Keys(described)))
	}
}

func TestTheFilesOfTheConsole(t *testing.T) {
	_, handler := made(t, nil)
	get := func(path string, headers ...string) *http.Response {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		request.URL.Path = path
		for i := 0; i+1 < len(headers); i += 2 {
			request.Header.Set(headers[i], headers[i+1])
		}
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer.Result()
	}
	for _, c := range []struct {
		path, body, kind, kept, policy string
		status                         int
	}{
		{"/", "<!doctype html>", "text/html; charset=utf-8", "no-cache", pagePolicy, 200},
		{"/positions/12", "<!doctype html>", "text/html; charset=utf-8", "no-cache", pagePolicy, 200},
		{"/favicon.svg", "<svg/>", "image/svg+xml", "no-cache", pagePolicy, 200},
		{"/manifest.webmanifest", "{}", "application/manifest+json", "no-cache", pagePolicy, 200},
		{"/assets", "<!doctype html>", "text/html; charset=utf-8", "no-cache", pagePolicy, 200},
		{"/../../etc/passwd", "<!doctype html>", "text/html; charset=utf-8", "no-cache", pagePolicy, 200},
		{"/assets/index-1a.js", "1", "text/javascript; charset=utf-8", "", pagePolicy, 200},
		{"/assets/pine-worker-Ab_1-2.js", "2", "text/javascript; charset=utf-8", "", workerPolicy, 200},
		{"/assets/vela-pine-worker-x.js", "3", "text/javascript; charset=utf-8", "", workerPolicy, 200},
		{"/assets/pine-worker-x.js.map", "{}", "application/json", "", pagePolicy, 200},
		{"/assets/../index.html", `{"detail":"Not Found"}`, "application/json", "", pagePolicy, 404},
		{"/assets/index-2b.js", `{"detail":"Not Found"}`, "application/json", "", pagePolicy, 404},
		{"/api/nothing", `{"detail":"Not found"}`, "application/json", "no-store", pagePolicy, 404},
		{"/mcp", `{"detail":"Not found"}`, "application/json", "no-store", pagePolicy, 404},
		{"/.well-known/oauth-authorization-server", `{"detail":"Not found"}`, "application/json", "", pagePolicy, 404},
		{"/a\x00b", `{"detail":"Not found"}`, "application/json", "", pagePolicy, 404},
		{"/api/healthz", `{"service":"admin","totp":false}`, "application/json", "no-store", pagePolicy, 200},
		{"/api/signals", `{"detail":"Not authenticated"}`, "application/json", "no-store", pagePolicy, 401},
	} {
		answer := get(c.path)
		body, _ := io.ReadAll(answer.Body)
		got := []string{string(body), answer.Header.Get("Content-Type"), answer.Header.Get("Cache-Control"), answer.Header.Get("Content-Security-Policy")}
		if want := []string{c.body, c.kind, c.kept, c.policy}; answer.StatusCode != c.status || !slices.Equal(got, want) {
			t.Errorf("%q: %d %q\n want %d %q", c.path, answer.StatusCode, got, c.status, want)
		}
		if answer.Header.Get("X-Frame-Options") != "DENY" || answer.Header.Get("X-Content-Type-Options") != "nosniff" || answer.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%q: %v", c.path, answer.Header)
		}
	}
	first := get("/")
	if again := get("/", "If-None-Match", first.Header.Get("ETag")); again.StatusCode != http.StatusNotModified {
		t.Errorf("the page asked again: %d", again.StatusCode)
	}
}

func TestTheSettingsRefusedInPythonsWords(t *testing.T) {
	for _, c := range []struct {
		key   string
		value any
		said  string
	}{
		{"mcp_enabled", "yes", "Config field 'admin.mcp_enabled' must be true or false"},
		{"luxalgo_enabled", 1, "Config field 'admin.luxalgo_enabled' must be true or false"},
		{"trusted_proxy_hosts", []any{"a", 1}, "Config field 'admin.trusted_proxy_hosts' must be a list of host names or addresses"},
		{"trusted_proxy_hosts", 3, "Config field 'admin.trusted_proxy_hosts' must be a list of host names or addresses"},
	} {
		c1, err := config.Load(filepath.Join("..", "..", "etc", "config_example.json"))
		if err != nil {
			t.Fatal(err)
		}
		c1.Lay("admin."+c.key, c.value)
		if _, err := SettingsFrom(c1); err == nil || err.Error() != c.said {
			t.Errorf("%s = %v: %v", c.key, c.value, err)
		}
	}
}

// Without a section "admin", the console is locked down: and only the proxy of the compose file says where a request
// comes from.
func TestTheSettingsWithoutASection(t *testing.T) {
	c, err := config.Load(filepath.Join("..", "..", "etc", "config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("admin", &pyjson.Object{})
	s, err := SettingsFrom(c)
	if err != nil {
		t.Fatal(err)
	}
	if s.Listen != "0.0.0.0:8082" || s.Password != "/app/var/lib/admin/credentials.json" || s.Idle != time.Hour || s.Session != 12*time.Hour ||
		s.Zone.String() != "Europe/Paris" || !s.Secure || s.EndpointOn || s.LuxAlgoOn || !slices.Equal(s.Proxies, []string{"traefik"}) {
		t.Errorf("%+v", s)
	}
}

// A store holds its own lock: a second one over the same file would write what it read before the first one's change, and
// a rule that the operator took out of live would be live again. So each is made once, in files.go.
func TestEachFileHasOneStore(t *testing.T) {
	made := regexp.MustCompile(`\b(pine\.NewScripts|pine\.NewRules|rulehistory\.New|indicators\.New\w+|experiments\.Server|verdicts\.New|queue\.New|routines\.NewStore|memory\.New|luxalgo\.NewStore|store\.New)\(`)
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	times := map[string]int{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range made.FindAllStringSubmatch(string(source), -1) {
			times[found[1]]++
		}
	}
	if len(times) < 11 {
		t.Errorf("only %d of the stores were found: %v", len(times), times)
	}
	for store, count := range times {
		if count != 1 {
			t.Errorf("%s is called %d times: hand the one store of the console to each part instead", store, count)
		}
	}
}
