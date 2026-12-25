package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func answered(t *testing.T, asked ...string) (code int, out, wrong string) {
	t.Helper()
	var said, refused bytes.Buffer
	code = run(t.Context(), asked, &said, &refused)
	return code, said.String(), refused.String()
}

// A server that refuses is at work all the same: a deploy waits for one that says nothing.
func TestAServerAnswersWhateverItsStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refused":
			w.WriteHeader(http.StatusUnauthorized)
		case "/elsewhere":
			http.Redirect(w, r, "/refused", http.StatusFound)
		case "/broken":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	for path, want := range map[string]string{"/": "200\n", "/refused": "401\n", "/elsewhere": "302\n", "/broken": "500\n"} {
		if code, out, wrong := answered(t, "answers", server.URL+path); code != 0 || out != want || wrong != "" {
			t.Errorf("%s: %d, %q, %q", path, code, out, wrong)
		}
	}
	server.Close()
	for _, address := range []string{server.URL, "nowhere"} {
		if code, out, wrong := answered(t, "answers", address); code != 1 || out != "" || !strings.HasPrefix(wrong, "No answer: ") {
			t.Errorf("%s: %d, %q, %q", address, code, out, wrong)
		}
	}
}

// A release that was not built holds nothing to compare, nor to run.
func TestAFolderThatIsNoReleaseIsNone(t *testing.T) {
	root := t.TempDir()
	if code, out, wrong := answered(t, "manifest", "--root", root); code != 1 || out != "" || !strings.HasPrefix(wrong, "What this release runs cannot be said: ") {
		t.Errorf("%d, %q, %q", code, out, wrong)
	}
	t.Chdir(root)
	t.Setenv("WATA_CONFIG_PATH", filepath.Join(root, "config.json"))
	code, out, _ := answered(t, "check-image")
	if code != 1 || strings.Contains(out, "Every check passed") || !strings.HasSuffix(out, " check(s) failed\n") {
		t.Errorf("%d, %q", code, out)
	}
}

// Each section that a service of its own reads is checked too: the console, the recorder, the feed and the engine each refuse
// what is not theirs, long after an install said that the configuration was right.
func TestEachSectionOfTheConfigurationIsChecked(t *testing.T) {
	content, err := os.ReadFile("../../etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("WATA_CONFIG_PATH", path)
	checked := func(change func(*pyjson.Object)) string {
		value, err := pyjson.Unmarshal(content)
		if err != nil {
			t.Fatal(err)
		}
		change(value.(*pyjson.Object))
		if err := os.WriteFile(path, pyjson.MustMarshal(value, pyjson.Style{}), 0o600); err != nil {
			t.Fatal(err)
		}
		_, out, _ := answered(t, "check-image")
		return out
	}
	said := checked(func(*pyjson.Object) {})
	for _, section := range []string{"config.json, as every service reads it", "admin of config.json", "trade.config.price_recorder of config.json", "trade.config.capital_feed of config.json", "trade.config.ta_engine of config.json"} {
		if !strings.Contains(said, "ok      "+section+"\n") {
			t.Errorf("%s is not taken: %s", section, said)
		}
	}
	for section, broken := range map[string]func(*pyjson.Object){
		"config.json, as every service reads it": func(c *pyjson.Object) { c.In("logging").Set("level", "LOUD") },
		"admin":                                  func(c *pyjson.Object) { c.Set("admin", "on") },
		"trade.config.price_recorder":            func(c *pyjson.Object) { c.In("trade").In("config").Set("price_recorder", "on") },
		"trade.config.capital_feed":              func(c *pyjson.Object) { c.In("trade").In("config").Set("capital_feed", "on") },
		"trade.config.ta_engine":                 func(c *pyjson.Object) { c.In("trade").In("config").Set("ta_engine", "on") },
	} {
		if said := checked(broken); !strings.Contains(said, "FAILED  "+section) {
			t.Errorf("%s: %s", section, said)
		}
	}
}
