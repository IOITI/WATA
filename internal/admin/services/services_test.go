package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
)

// wata stands in for the services the admin asks: what each path answers, and what it was asked.
type wata struct {
	*httptest.Server
	answers map[string]string // "404 text", by path
	asked   []string
	token   string // the one it takes now
}

func (w *wata) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.asked = append(w.asked, strings.TrimSpace(fmt.Sprintf("%s %s %s", r.Method, r.URL, body)))
	if internal := strings.HasPrefix(r.URL.Path, "/latest-signals") || strings.HasPrefix(r.URL.Path, "/internal"); internal && r.Header.Get("Authorization") != "Bearer "+w.token {
		http.Error(out, "", http.StatusUnauthorized)
		return
	}
	status, text := http.StatusOK, ""
	if _, err := fmt.Sscanf(w.answers[r.URL.Path], "%d", &status); err != nil {
		status = http.StatusNotFound
	} else {
		_, text, _ = strings.Cut(w.answers[r.URL.Path], " ")
	}
	out.WriteHeader(status)
	_, _ = io.WriteString(out, text)
}

func asking(t *testing.T, answers map[string]string) (*Services, *wata) {
	t.Helper()
	fake := &wata{answers: answers, token: "new"}
	fake.Server = httptest.NewServer(fake)
	t.Cleanup(fake.Close)
	file, err := jsonfile.Object("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.New(file)
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("trade.config.signal_polling", pyjson.Obj("service_url", fake.URL+"/"))
	c.Lay("trade.config.watchlist_manager", pyjson.Obj("service_url", fake.URL, "directions", []any{"long"}))
	reads := 0
	s := New(c, func(context.Context) (string, error) {
		if reads++; reads == 1 {
			return "old", nil
		}
		return "new", nil
	}, slog.New(slog.DiscardHandler))
	s.managementAt = fake.URL
	t.Cleanup(s.Close)
	return s, fake
}

func TestTheWebServerIsAskedWithATokenReadAgainWhenItIsRefused(t *testing.T) {
	s, fake := asking(t, map[string]string{
		"/latest-signals": `200 [{"action": "long"}, 7]`, "/internal/signal": `200 {"signal_uuid": "an id"}`, "/internal/webhook": `200 {"sources": {}}`,
	})
	if signals, err := s.LatestSignals(t.Context()); err != nil || len(signals) != 1 || signals[0].Get("action") != "long" {
		t.Errorf("signals: %v, %v", signals, err)
	}
	if id, err := s.SendSignal(t.Context(), pyjson.Obj("action", "close-position")); err != nil || id != "an id" {
		t.Errorf("stored as %q, %v", id, err)
	}
	if webhook, err := s.WebhookState(t.Context()); err != nil || !webhook.Has("sources") {
		t.Errorf("webhook: %v, %v", webhook, err)
	}
	want := []string{"GET /latest-signals", "GET /latest-signals", `POST /internal/signal {"action": "close-position"}`, "GET /internal/webhook"}
	if fmt.Sprint(fake.asked) != fmt.Sprint(want) {
		t.Errorf("asked %q, wanted %q", fake.asked, want)
	}
	fake.token = "another"
	_, err := s.LatestSignals(t.Context())
	if want := "web_server: Client error '401 Unauthorized' for url '" + fake.URL + "/latest-signals'\nFor more information check: "; !refuse.Is(err, refuse.Unavailable) || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("refused twice: %v", err)
	}
	fake.token, fake.answers["/internal/webhook"] = "new", "404 "
	if webhook, err := s.WebhookState(t.Context()); err != nil || webhook != nil {
		t.Errorf("a web server that does not say it: %v, %v", webhook, err)
	}
}

func TestATokenThatCannotBeReadIsSaid(t *testing.T) {
	s, _ := asking(t, nil)
	none := errors.New("no token")
	s.token = func(context.Context) (string, error) { return "", none }
	if _, err := s.LatestSignals(t.Context()); !errors.Is(err, none) {
		t.Errorf("said %v", err)
	}
}

func TestTheWatchlistSaysHowItIsAndWhatItWouldBuy(t *testing.T) {
	s, fake := asking(t, map[string]string{"/healthz": `503 {"ready": false}`, "/watchlist/best": `200 {"uic": 7}`})
	if health, err := s.WatchlistHealth(t.Context()); err != nil || health.Get("ready") != false {
		t.Errorf("warming up: %v, %v", health, err)
	}
	if best, err := s.WatchlistBest(t.Context(), "us100", "long"); err != nil || best.Get("uic") != int64(7) || fake.asked[1] != "GET /watchlist/best?direction=long&indice=us100" {
		t.Errorf("best: %v, %v, asked %s", best, err, fake.asked[1])
	}
	for path, answers := range map[string]map[string]string{
		"/healthz": {
			"200 no JSON": "watchlist_manager: Expecting value: line 1 column 1 (char 0)", "500 {}": "watchlist_manager: unexpected answer (HTTP 500)", "200 [1]": "watchlist_manager: unexpected answer (HTTP 200)",
		},
		"/watchlist/best": {"404 {}": "<nil>", "500 {}": "watchlist_manager: Server error '500 Internal Server Error' for url"},
	} {
		for answer, want := range answers {
			fake.answers[path] = answer
			_, err := s.WatchlistHealth(t.Context())
			if path != "/healthz" {
				_, err = s.WatchlistBest(t.Context(), "us100", "long")
			}
			if !strings.HasPrefix(fmt.Sprint(err), want) || err != nil && !refuse.Is(err, refuse.Unavailable) {
				t.Errorf("%s answers %s: %v, wanted %s", path, answer, err, want)
			}
		}
	}
	if len(s.Directions) != 1 || !s.WatchlistOn {
		t.Errorf("read %v, %v", s.Directions, s.WatchlistOn)
	}
}

func TestTheQueuesAreCounted(t *testing.T) {
	s, fake := asking(t, map[string]string{"/api/queues///trading-ops": `200 {"messages": 2, "consumers": 1}`})
	queues, err := s.Queues(t.Context())
	want := []Queue{{"trading-ops", true, 2, 1}, {Name: "telegram_channel"}}
	if err != nil || fmt.Sprint(queues) != fmt.Sprint(want) || fake.asked[0] != "GET /api/queues/%2F/trading-ops" {
		t.Errorf("counted %v, %v, asked %q", queues, err, fake.asked)
	}
	if got := string(pyjson.MustMarshal(queues[1].Object(), pyjson.Style{})); got != `{"name": "telegram_channel", "declared": false, "messages": 0, "consumers": 0}` {
		t.Errorf("shown as %s", got)
	}
	fake.answers["/api/queues///trading-ops"] = "401 "
	if _, err := s.Queues(t.Context()); fmt.Sprint(err) != "rabbitmq: HTTP 401" {
		t.Errorf("refused: %v", err)
	}
	fake.CloseClientConnections()
	fake.Close()
	if _, err := s.Queues(t.Context()); fmt.Sprint(err) != "rabbitmq: All connection attempts failed" {
		t.Errorf("gone: %v", err)
	}
}

func TestAMessageTheQueueDidNotTakeIsSaidOnce(t *testing.T) {
	s, _ := asking(t, nil)
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := s.PublishOps(late, pyjson.Obj("action", "daily_stats")); !refuse.Is(err, refuse.Unavailable) || err.Error() != "rabbitmq: TimeoutError" {
		t.Errorf("out of time: %v", err)
	}
	s.ops.Close()
	s.ops = rabbit.Server{Host: "127.0.0.1:1"}.Publisher(rabbit.Ops)
	err := s.PublishOps(t.Context(), pyjson.Obj("action", "daily_stats"))
	if !refuse.Is(err, refuse.Unavailable) || strings.Count(err.Error(), "rabbitmq:") != 1 || strings.Contains(err.Error(), "trading-ops") {
		t.Errorf("gone: %v", err)
	}
}
