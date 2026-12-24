package shadow

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTheRelayOnlyReadsTheLiveWebServer(t *testing.T) {
	var mu sync.Mutex
	var asked, given []string
	signal := `[{"action":"long","indice":"us100","signal_uuid":"a","signal_timestamp":"2027-01-14T10:00:00Z","alert_timestamp":"x","seq":1}]`
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if strings.Contains(r.URL.RawQuery, "after=1") {
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, signal)
	}))
	defer live.Close()
	shadow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		given = append(given, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, strings.Replace(signal, `"a"`, `"b"`, 1))
	}))
	defer shadow.Close()
	ctx, stop := context.WithCancel(context.Background())
	verdicts := make(chan bool, 1)
	r := &Relay{Live: live.URL, Shadow: shadow.Listener.Addr().String(), Token: func() (string, error) { return "t", nil },
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Compared: func(_ context.Context, _ string, same bool, _, _, _ string) { verdicts <- same }}
	done := make(chan error)
	go func() { done <- r.Run(ctx) }()
	select {
	case same := <-verdicts:
		if !same {
			t.Error("the two keep the same signal")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was compared")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.ContainsFunc(asked, func(one string) bool { return one != "GET /latest-signals" }) {
		t.Errorf("asked of the live one: %v", asked)
	}
	if !slices.Contains(given, "POST /internal/signal") {
		t.Errorf("given to the shadow: %v", given)
	}
}

func TestTheShadowsWebServerIsThisMachinesAlone(t *testing.T) {
	for _, address := range []string{"web_server1:80", "0.0.0.0:80", "10.0.0.2:8089", "127.0.0.1", "127.0.0.1:0", "localhost:8089"} {
		if Loopback(address) == nil {
			t.Errorf("%s is taken", address)
		}
	}
	if err := Loopback("127.0.0.1:8089"); err != nil {
		t.Error(err)
	}
}
