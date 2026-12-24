package restarts

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/ask"
)

const token = "a token of the tests"

// controlled is a way to a control service that answers as it is told, and what it was asked.
func controlled(t *testing.T, answer func(r *http.Request) (status int, body string)) (*Control, *[]string) {
	t.Helper()
	asked := &[]string{}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		status, body := answer(r)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(service.Close)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	control := &Control{client: ask.New(patience, keep), address: service.URL, token: file}
	t.Cleanup(control.Close)
	return control, asked
}

func refused(t *testing.T, err error, said string) {
	t.Helper()
	if err == nil || err.Error() != said {
		t.Errorf("refused with %v, not %q", err, said)
	}
}

func TestWithoutTheTokenThereIsNoControlService(t *testing.T) {
	control, asked := controlled(t, func(*http.Request) (int, string) { return 200, `{"services": []}` })
	if !control.There() {
		t.Error("given its token, it is there")
	}
	if err := os.Remove(control.token); err != nil {
		t.Fatal(err)
	}
	_, err := control.Services(t.Context(), 0)
	refused(t, err, "control service: no token (FileNotFoundError)")
	if control.There() || !refuse.Is(err, refuse.Unavailable) || len(*asked) > 0 {
		t.Errorf("there without its token, or asked: %v", *asked)
	}
}

func TestARecentAnswerServesAgainUntilARestartIsAsked(t *testing.T) {
	control, asked := controlled(t, func(r *http.Request) (int, string) {
		if r.Method == http.MethodPost {
			return 202, `{"requested_at": "now"}`
		}
		return 200, `{"services": [{"service": "trader"}]}`
	})
	services := func(within time.Duration) {
		t.Helper()
		if found, err := control.Services(t.Context(), within); err != nil || len(found) != 1 || found[0].Text("service") != "trader" {
			t.Fatalf("the services are %v, %v", found, err)
		}
	}
	services(recent) // the first of all: there is no other to give again
	services(recent)
	if said, err := control.Restart(t.Context(), "trader"); err != nil || said.Text("requested_at") != "now" {
		t.Fatalf("restarted with %v, %v", said, err)
	}
	services(recent)
	services(0)
	control.at = control.at.Add(-recent)
	services(recent)
	get, post := "GET /services Bearer "+token, "POST /services/trader/restart Bearer "+token
	if want := []string{get, post, get, get, get}; !slices.Equal(*asked, want) {
		t.Errorf("asked %q, not %q", *asked, want)
	}
}

func TestWhatTheControlServiceRefusesIsSaidInItsWords(t *testing.T) {
	status, body := 0, ""
	control, _ := controlled(t, func(*http.Request) (int, string) { return status, body })
	for _, c := range []struct {
		status     int
		body, said string
	}{
		{429, `{"detail": "trader was restarted lately: again in 200 s"}`, "trader was restarted lately: again in 200 s"},
		{500, `{"detail": ""}`, `{"detail": ""}`},
		{500, "Internal Server Error", "Internal Server Error"},
		{422, `{"detail": [{"msg": "x"}]}`, "[{'msg': 'x'}]"},
	} {
		status, body = c.status, c.body
		_, err := control.Restart(t.Context(), "trader")
		refused(t, err, c.said)
		if refuse.Is(err, refuse.Unavailable) {
			t.Errorf("%q is a refusal, not a service out of reach", c.said)
		}
	}
	status = 401
	_, err := control.Services(t.Context(), 0)
	refused(t, err, "control service answered 401")
	for _, odd := range []string{"", "[]", "{}"} {
		status, body = 200, odd
		if _, err := control.Services(t.Context(), 0); err == nil || refuse.Is(err, refuse.Unavailable) {
			t.Errorf("%q names no service, and gave %v", odd, err)
		}
	}
}

func TestAControlServiceOutOfReachIsUnavailable(t *testing.T) {
	control, _ := controlled(t, func(*http.Request) (int, string) { return 200, "" })
	nobody := httptest.NewServer(http.NotFoundHandler())
	nobody.Close()
	control.address = nobody.URL
	_, err := control.Services(t.Context(), 0)
	refused(t, err, "control service: ConnectError")
	_, err = control.Restart(t.Context(), "trader")
	refused(t, err, "control service: ConnectError")
	if !refuse.Is(err, refuse.Unavailable) {
		t.Errorf("%v is not said to be out of reach", err)
	}
}

func TestTheConsoleHoldsNoTokenOfItsOwn(t *testing.T) {
	control := NewControl()
	defer control.Close()
	if control.There() {
		t.Skip("this machine holds the token of a control service")
	}
	if _, err := control.Services(t.Context(), 0); !refuse.Is(err, refuse.Unavailable) {
		t.Errorf("without a token the control service is asked all the same: %v", err)
	}
}
