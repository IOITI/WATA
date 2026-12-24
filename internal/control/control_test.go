package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

var written = pyjson.Style{Compact: true}

func TestAContainerIsSaidAsPythonSaysIt(t *testing.T) {
	trader, _ := named("trader")
	reference.Each(t, "states", func(c struct {
		Inspected json.RawMessage `json:"inspected"`
		Said      json.RawMessage `json:"said"`
		IsWatas   bool            `json:"is_watas"`
	}) error {
		read, err := pyjson.Unmarshal(c.Inspected)
		if err != nil {
			return err
		}
		inspected, _ := read.(*pyjson.Object)
		want, err := pyjson.Unmarshal(c.Said)
		if err != nil {
			return err
		}
		if got, want := string(pyjson.MustMarshal(trader.said(inspected), written)), string(pyjson.MustMarshal(want, written)); got != want {
			return reference.Different(string(c.Inspected), got, want)
		}
		if got := inspected != nil && trader.isWatas(inspected); got != c.IsWatas {
			return reference.Different("is it WATA's: "+string(c.Inspected), got, c.IsWatas)
		}
		return nil
	})
}

func TestTheSecondsUntilAServiceMayBeRestartedAgain(t *testing.T) {
	now := time.Now()
	reference.Each(t, "waits", func(c struct {
		Service string           `json:"service"`
		Ago     reference.Floats `json:"ago"`
		Wait    int              `json:"wait"`
	}) error {
		past := make([]time.Time, len(c.Ago))
		for i, ago := range c.Ago.Values() {
			past[i] = now.Add(-seconds(ago))
		}
		s, _ := named(c.Service)
		if got := s.wait(past, now); got != c.Wait {
			return reference.Different(fmt.Sprintf("%s restarted %v ago", c.Service, c.Ago.Values()), got, c.Wait)
		}
		return nil
	})
}

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

const token = "made-up-for-the-tests-0123456789abcdef"

// opened is a control service whose Docker answers with engine, at a socket.
func opened(t *testing.T, engine http.HandlerFunc) (*desk, http.Handler) {
	t.Helper()
	folder, err := os.MkdirTemp("", "wata") // of its own: a socket's path has some hundred characters at most
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	listener, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("Api-Version", "1.51")
			return
		}
		engine(w, r)
	})}
	t.Cleanup(func() { _ = server.Close() })
	go func() { _ = server.Serve(listener) }()
	quiet := slog.New(slog.DiscardHandler)
	d := newDesk(dockerAt(filepath.Join(folder, "s")), token, quiet)
	return d, d.handler(t.Context(), quiet)
}

func asked(handler http.Handler, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, http.NoBody)
	r.Header.Set("Authorization", "Bearer "+token)
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, r)
	return answer
}

// over gives what is said of the services once none is being restarted.
func over(t *testing.T, handler http.Handler) (said struct {
	Services []struct {
		Service string `json:"service"`
		Last    *struct {
			OK     bool    `json:"ok"`
			Detail *string `json:"detail"`
		} `json:"last_restart"`
	} `json:"services"`
}) {
	t.Helper()
	for limit := time.Now().Add(10 * time.Second); time.Now().Before(limit); time.Sleep(time.Millisecond) {
		answer := asked(handler, http.MethodGet, "/services").Body.Bytes()
		if strings.Contains(string(answer), `"restarting":true`) {
			continue
		}
		if err := json.Unmarshal(answer, &said); err != nil {
			t.Fatalf("%s: %v", answer, err)
		}
		return said
	}
	t.Fatal("a restart never ended")
	return said
}

func TestRestartsAreTakenAndPacedAsPythonDoes(t *testing.T) {
	type step struct {
		Later      reference.Float `json:"later"`
		Service    string          `json:"service"`
		Docker     string          `json:"docker"`
		Status     int             `json:"status"`
		RetryAfter string          `json:"retry_after"`
		Detail     string          `json:"detail"`
	}
	reference.Each(t, "restarts", func(c struct {
		Steps []step           `json:"steps"`
		Last  map[string][]any `json:"last"`
	}) error {
		var mu sync.Mutex
		how := ""
		now := time.Now()
		d, handler := opened(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			name := strings.Split(r.URL.Path, "/")[3]
			switch {
			case r.Method == http.MethodPost && how == "refused":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = fmt.Fprint(w, "no space left")
			case r.Method == http.MethodPost:
				w.WriteHeader(http.StatusNoContent)
			case how == "absent":
				w.WriteHeader(http.StatusNotFound)
			case how == "unsaid":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = fmt.Fprint(w, "nothing of "+name)
			case how == "another's":
				_, _ = fmt.Fprint(w, `{"Config":{"Image":"wata-base:1","Labels":{"com.docker.compose.service":"another1"}}}`)
			default:
				_, _ = fmt.Fprintf(w, `{"Config":{"Image":"wata-base:1","Labels":{"com.docker.compose.service":%q}}}`, name)
			}
		})
		d.now = func() time.Time { return now }
		for i, s := range c.Steps {
			now = now.Add(seconds(float64(s.Later)))
			mu.Lock()
			how = s.Docker
			mu.Unlock()
			answer := asked(handler, http.MethodPost, "/services/"+s.Service+"/restart")
			var said struct{ Detail string }
			if err := json.Unmarshal(answer.Body.Bytes(), &said); err != nil {
				return err
			}
			got := step{s.Later, s.Service, s.Docker, answer.Code, answer.Header().Get("Retry-After"), said.Detail}
			if got != s {
				return reference.Different(fmt.Sprintf("step %d of %v", i, c.Steps), got, s)
			}
			if answer.Code == http.StatusAccepted {
				// How it goes is Docker's answer to the restart: how is not changed before it is over.
				limit := time.Now().Add(10 * time.Second)
				for d.isBusy() && time.Now().Before(limit) {
					time.Sleep(100 * time.Microsecond)
				}
			}
			mu.Lock()
			how = ""
			mu.Unlock()
		}
		for _, one := range over(t, handler).Services {
			want, got := c.Last[one.Service], []any(nil)
			if one.Last != nil {
				got = []any{one.Last.OK, nil}
				if one.Last.Detail != nil {
					got[1] = *one.Last.Detail
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				return reference.Different(fmt.Sprintf("how %s went, after %v", one.Service, c.Steps), got, want)
			}
		}
		return nil
	})
}

func (d *desk) isBusy() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.underWay) > 0
}

func TestManyAskAtOnce(t *testing.T) {
	d, handler := opened(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			time.Sleep(time.Millisecond)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = fmt.Fprintf(w, `{"Config":{"Image":"wata-base:1","Labels":{"com.docker.compose.service":%q}}}`, strings.Split(r.URL.Path, "/")[3])
	})
	var all sync.WaitGroup
	for _, s := range services {
		all.Go(func() {
			answer := asked(handler, http.MethodPost, "/services/"+s.id+"/restart")
			if answer.Code != http.StatusAccepted && answer.Code != http.StatusConflict {
				t.Errorf("%s: %d %s", s.id, answer.Code, answer.Body)
			}
		})
		all.Go(func() {
			if answer := asked(handler, http.MethodGet, "/services"); answer.Code != http.StatusOK {
				t.Errorf("%d %s", answer.Code, answer.Body)
			}
		})
	}
	all.Wait()
	over(t, handler)
	if d.isBusy() {
		t.Error("a restart is still said to be under way")
	}
}

// What the Python does wrong and the Go does not (docs/go-port/README.md): this and the two that follow fail on the Python's
// way.
func TestADockerThatDoesNotAnswerIsSaidToBeSo(t *testing.T) {
	for want, silent := range map[string]*ask.Unanswered{
		"Docker did not answer (ReadTimeout)":                             {Kind: "ReadTimeout"}, // what 150 s without an answer end as, and Python said nothing of
		"Docker did not answer (ConnectError): No such file or directory": {Kind: "ConnectError", Words: "No such file or directory"},
	} {
		if got := wordsOf(fmt.Errorf("a restart: %w", silent)); got != want {
			t.Errorf("a Docker that never answers says %q, not %q", got, want)
		}
	}
	if got := wordsOf(errors.New("no space left")); got != "no space left" {
		t.Errorf("another error says %q", got)
	}
}

func TestADockerOutOfReachIsNoFailureOfTheServices(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	d := newDesk(dockerAt(filepath.Join(t.TempDir(), "none")), token, quiet)
	handler := d.handler(t.Context(), quiet)
	const why = "Docker did not answer (ConnectError): "
	answer := asked(handler, http.MethodGet, "/services")
	if said := answer.Body.String(); answer.Code != http.StatusOK || strings.Count(said, `"state":"unknown","detail":"`+why) != len(services) {
		t.Errorf("%d %s", answer.Code, said)
	}
	answer = asked(handler, http.MethodPost, "/services/trader/restart")
	if said := answer.Body.String(); answer.Code != http.StatusServiceUnavailable || !strings.Contains(said, "Docker could not be asked: "+why) || d.isBusy() {
		t.Errorf("%d %s", answer.Code, said)
	}
}

func TestOfTwoRestartsAskedAtOneMomentTheSecondIsRefused(t *testing.T) {
	looking, goOn := make(chan struct{}), make(chan struct{})
	d, handler := opened(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		looking <- struct{}{}
		<-goOn
		_, _ = fmt.Fprintf(w, `{"Config":{"Image":"wata-base:1","Labels":{"com.docker.compose.service":%q}}}`, strings.Split(r.URL.Path, "/")[3])
	})
	first := make(chan int)
	go func() { first <- asked(handler, http.MethodPost, "/services/telegram/restart").Code }()
	<-looking
	second := asked(handler, http.MethodPost, "/services/scheduler/restart")
	close(goOn)
	if code := <-first; code != http.StatusAccepted || second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), "telegram is being restarted: one at a time") {
		t.Errorf("the first is answered %d, the second %d %s", code, second.Code, second.Body)
	}
	for limit := time.Now().Add(5 * time.Second); d.isBusy() && time.Now().Before(limit); {
		time.Sleep(time.Millisecond)
	}
}

func TestTheTokenIsReadOrItsFaultSaid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	short := "The token in " + path + " is too short: at least 32 characters"
	for content, want := range map[string]string{
		"  " + strings.Repeat("é", 32) + " \r\n": strings.Repeat("é", 32),
		strings.Repeat("x", 31) + "\n":           short,
		strings.Repeat("é", 31):                  short, // 62 bytes
		"":                                       short,
		strings.Repeat("\xff", 40):               "The token in " + path + " is not a text in UTF-8",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := readToken(path)
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", content, got, want)
		}
	}
}
