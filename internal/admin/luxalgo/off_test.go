package luxalgo

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// With LuxAlgo's tools switched off, its routes say so.
func TestSwitchedOffTheRoutesSaySo(t *testing.T) {
	p := &Pages{}
	r := httptest.NewRequest("GET", "/api/luxalgo/status", nil)
	status, err := p.status(r, nil)
	said := string(pyjson.MustMarshal(status, pyjson.Style{Compact: true}))
	if err != nil || said != `{"enabled":false,"signed_in":false,"account":null,"expires_at":null,"refused":null}` {
		t.Error(said, err)
	}
	if _, err := p.families(r, nil); err == nil || err.Error() != off {
		t.Error(err)
	}
	if _, err := p.signIn(); err == nil || err.Error() != off {
		t.Error(err)
	}
	back, err := p.callback(r, &returned{})
	if err != nil {
		t.Fatal(err)
	}
	answered := httptest.NewRecorder()
	back.(http.Handler).ServeHTTP(answered, r)
	if to := answered.Header().Get("Location"); to != page+"?luxalgo=refused&why=off" {
		t.Error(to)
	}
}
