package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// The server is one of the test's own: nothing here reaches Dukascopy.
func TestADownloadIsReadAsItComesAndGivenUpPastItsSize(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer plain.Close()
	stuck := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "Mozilla/5.0" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		switch r.URL.Path {
		case "/small":
			_, _ = w.Write([]byte(strings.Repeat("x", 500)))
		case "/large":
			_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/refused":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/moved":
			http.Redirect(w, r, plain.URL, http.StatusFound)
		case "/again":
			http.Redirect(w, r, "/again", http.StatusFound)
		case "/silent":
			w.(http.Flusher).Flush()
			select {
			case <-stuck:
			case <-r.Context().Done():
			}
		}
	}))
	defer server.Close()
	defer close(stuck)
	client := server.Client()
	client.CheckRedirect = Client().CheckRedirect
	fetch := fetchOver(client, 1000, 200*time.Millisecond)
	ask := func(path string) ([]byte, bool, error) { return fetch(context.Background(), server.URL+path) }

	if body, found, err := ask("/small"); len(body) != 500 || !found || err != nil {
		t.Error("small:", len(body), found, err)
	}
	if body, found, err := ask("/missing"); body != nil || found || err != nil {
		t.Error("missing:", found, err)
	}
	for _, path := range []string{"/large", "/refused", "/moved", "/again", "/silent"} {
		if _, _, err := ask(path); err == nil {
			t.Error(path, "was taken")
		}
	}
	if HTTP(Client()) == nil {
		t.Error("no fetch")
	}
}

func TestWhatKeepsAnHourFromBeingKeptStopsTheRun(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(root+"/dukascopy", nil, 0o600); err != nil { // a file where the folder should be
		t.Fatal(err)
	}
	asking := Asking{Workers: 2, Attempts: 1, Fetch: func(context.Context, string) ([]byte, bool, error) { return nil, true, nil }}
	day := pytime.NewDate(2026, 10, 12)
	if _, err := asking.Sync(context.Background(), Source{Root: root, Symbol: Symbol, Label: DefaultLabel}, day, day); err == nil {
		t.Error("the run went on")
	}
}

func TestARunThatIsStoppedAsksNoMore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	asked := 0
	asking := Asking{Workers: 1, Attempts: 5, Pause: time.Hour, Fetch: func(context.Context, string) ([]byte, bool, error) {
		asked++
		cancel()
		return nil, false, os.ErrDeadlineExceeded
	}}
	day := pytime.NewDate(2026, 10, 12)
	_, err := asking.Sync(ctx, Source{Root: t.TempDir(), Symbol: Symbol, Label: DefaultLabel}, day, day)
	if err == nil || asked != 1 {
		t.Error(asked, err)
	}
}
