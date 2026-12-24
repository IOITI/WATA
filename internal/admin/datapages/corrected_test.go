package datapages

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/IOITI/wata/internal/web"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestARangeIsOfSomePoints(t *testing.T) {
	server := web.NewServer(slog.New(slog.DiscardHandler), nil)
	server.Get("/bars/{provider}/{key}", (&Pages{}).rangeBars)
	for _, size := range []string{"inf", "Infinity", "1e999", "nan", "0"} {
		w := httptest.NewRecorder()
		server.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/bars/capital/US100?size="+size, nil))
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("a range of %s: %d %s", size, w.Code, w.Body)
		}
	}
}
