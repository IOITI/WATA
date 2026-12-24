package operator

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/web"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// A sign-in is read before anyone is known: what anyone sends is short.
func TestWhatAnyoneSendsIsShort(t *testing.T) {
	desk := &Desk{Credentials: NewCredentials(filepath.Join(t.TempDir(), "credentials.json"), silent), Sessions: &Sessions{},
		Proxies: NewProxies(nil, silent), Log: silent}
	server := web.NewServer(silent, nil)
	doors := desk.Doors(server)
	doors.Open.Post("/api/session", desk.SignIn)
	for length, want := range map[int]string{
		openMost:     `503 {"detail":"No admin password is set. Run wataadminpasswd on the server."}`,
		openMost + 1: `413 {"detail":"Too much was sent: 16384 bytes at most"}`,
	} {
		body := `{"password": "` + strings.Repeat("a", length-len(`{"password": ""}`)) + `"}`
		r := httptest.NewRequest(http.MethodPost, "https://admin.example.com/api/session", strings.NewReader(body))
		r.Header.Set("Origin", "https://admin.example.com")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if got := fmt.Sprint(w.Code, " ", w.Body.String()); got != want {
			t.Errorf("%d bytes: %s, wanted %s", length, got, want)
		}
	}
}
