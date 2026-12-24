package login

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
)

// lines keeps what the loggers are told, as "LEVEL name message".
type lines struct {
	mu   *sync.Mutex
	said *[]string
	name string
}

func newLines() (*slog.Logger, func() []string) {
	mu, said := &sync.Mutex{}, &[]string{}
	return slog.New(&lines{mu, said, ""}), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(*said)
	}
}

func (l *lines) Enabled(context.Context, slog.Level) bool { return true }
func (l *lines) WithGroup(string) slog.Handler            { return l }
func (l *lines) WithAttrs(given []slog.Attr) slog.Handler {
	return &lines{l.mu, l.said, given[0].Value.String()}
}

// Go says in its own words how a connection was lost.
var ownWords = regexp.MustCompile(`^(ERROR src\.saxo_authen Error exchanging code for token: )Post .*`)

func (l *lines) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	*l.said = append(*l.said, ownWords.ReplaceAllString(level+" "+l.name+" "+r.Message, "${1}lost"))
	return nil
}

// answer is one of the login server's. Without a status it gives none: it closes the connection.
type answer struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
	Body   string `json:"body"`
}

// asked is a form the login server was sent: when, in milliseconds since the test began, and what.
type asked struct {
	at   int64
	form string
}

func (a *asked) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&a.at, &a.form})
}

// endpoint stands in for Saxo's login server, at the other end of pipes: each form it is sent takes the next answer, and
// the last one is given for good.
type endpoint struct {
	t     *testing.T
	given []answer
	begun time.Time
	after time.Duration // how long it takes to answer

	mu    sync.Mutex
	asked []asked
}

func (e *endpoint) now() int64 { return time.Since(e.begun).Milliseconds() }

func (e *endpoint) dial(context.Context, string, string) (net.Conn, error) {
	ours, theirs := net.Pipe()
	go func() {
		defer theirs.Close()
		request, err := http.ReadRequest(bufio.NewReader(theirs))
		if err != nil {
			return
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			return
		}
		if got, want := request.Method+" "+request.URL.Path+" "+request.Header.Get("Content-Type"), "POST /token application/x-www-form-urlencoded"; got != want {
			e.t.Errorf("the login server was asked %s", got)
		}
		e.mu.Lock()
		given := e.given[min(len(e.asked), len(e.given)-1)]
		e.asked = append(e.asked, asked{e.now(), string(body)})
		e.mu.Unlock()
		if given.Status == 0 {
			return
		}
		time.Sleep(e.after)
		headers := ""
		if given.Type != "" {
			headers = "Content-Type: " + given.Type + "\r\n"
		}
		_, _ = fmt.Fprintf(theirs, "HTTP/1.1 %d Said\r\n%sContent-Length: %d\r\n\r\n%s", given.Status, headers, len(given.Body), given.Body)
	}()
	return ours, nil
}

// same says what differs from Python's, nil when nothing does.
func same(what string, got, want any) error {
	if reflect.DeepEqual(got, want) {
		return nil
	}
	return reference.Different(what, got, want)
}

// named is an error as Python's tests write one: its name, then its words.
func named(err error) string {
	if err == nil {
		return ""
	}
	return saxo.Kind(err) + ": " + err.Error()
}

func orNull(o *pyjson.Object) string {
	if o == nil {
		return "null"
	}
	return string(pyjson.MustMarshal(o, pyjson.Style{}))
}

var made = app{"made/up+key", "made up secret&=", "https://admin.example.com/api/saxo/callback"}

func TestARenewalIsAskedForAsPythonDoes(t *testing.T) {
	type question struct {
		Token   string   `json:"token"`
		Given   []answer `json:"given"`
		Asked   []string `json:"asked"`
		Slept   []reference.Float
		Got     string   `json:"got"`
		Error   string   `json:"error"`
		Refused string   `json:"refused"`
		Said    []string `json:"said"`
	}
	reference.Each(t, "renewals", func(q question) (different error) {
		synctest.Test(t, func(t *testing.T) {
			log, said := newLines()
			e := &endpoint{t: t, given: q.Given, begun: time.Now()}
			s := server{address: "http://saxo.test/token", app: made, log: log.With("logger", "src.saxo_authen"), dial: e.dial}
			refused := ""
			got, err := s.renew(t.Context(), q.Token, func(why string) { refused = why })
			if errors.Is(err, errRefused) {
				err = nil // Python does not tell it apart
			}
			forms, waits, before := []string{}, []float64{}, int64(0)
			for i, one := range e.asked {
				if forms = append(forms, one.form); i > 0 {
					waits = append(waits, float64(one.at-before)/1000)
				}
				before = one.at
			}
			gave := ""
			if err == nil {
				gave = orNull(got)
			}
			if q.Got != "" && got.Len() == 0 { // {}, [] and null are no tokens, whichever it was
				q.Got = orNull(got)
			}
			different = errors.Join(
				same("asked", forms, q.Asked), same("waited", waits, reference.Floats(q.Slept).Values()),
				same("tokens", gave, q.Got), same("raised", named(err), q.Error),
				same("the refusal", refused, q.Refused), same("the log", said(), q.Said),
			)
		})
		return different
	})
}

// otherwise are the endings Go does not take as Python does, why, and what it says of them.
var otherwise = map[string]string{
	// Python's library takes a head cut before its end for a whole one, and the 201 it began with for tokens it cannot read.
	"half a head": "ConnectionError",
}

func TestAnAnswerThatDoesNotCome(t *testing.T) {
	type question struct {
		Name, Secure string
		Trusted      bool
		Connections  []struct{ Sent, Then string }
		Got          string
		Error        string
		Refused      string
		Heard        [][2]string
	}
	secure := httptest.NewUnstartedServer(nil)
	secure.StartTLS()
	t.Cleanup(secure.Close)
	reference.Each(t, "endings", func(q question) error {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		over, played := make(chan struct{}), make(chan [][2]string)
		go func() {
			heard := [][2]string{}
			defer func() { played <- heard }()
			for _, script := range q.Connections {
				line, err := listener.Accept()
				if err != nil {
					return // it was asked no more
				}
				raw := line.(*net.TCPConn)
				if q.Secure == "yes" {
					line = tls.Server(line, &tls.Config{Certificates: secure.TLS.Certificates, NextProtos: []string{"http/1.1"}})
				}
				if q.Secure == "handshake" {
					_, _ = line.Read(make([]byte, 65536))
				} else if request, err := http.ReadRequest(bufio.NewReader(line)); err == nil {
					body, _ := io.ReadAll(request.Body)
					heard = append(heard, [2]string{request.Method + " " + request.URL.Path, string(body)})
				}
				_, _ = io.WriteString(line, script.Sent)
				if script.Then == "waits" {
					<-over
				}
				if script.Then == "resets" {
					_ = raw.SetLinger(0)
					raw.Close()
				}
				line.Close()
			}
		}()
		s := server{address: "http", app: made, log: slog.New(slog.DiscardHandler), within: 300 * time.Millisecond}
		if q.Secure != "" {
			s.address = "https"
		}
		s.address += "://" + listener.Addr().String() + "/token"
		if q.Trusted {
			trusted := x509.NewCertPool()
			trusted.AddCert(secure.Certificate())
			s.trusted = &tls.Config{RootCAs: trusted}
		}
		given, err := s.post(t.Context(), form("grant_type", "refresh_token", "refresh_token", "refresh-old", "client_id", made.key, "client_secret", made.secret))
		close(over)
		listener.Close()
		heard := <-played

		refused, tokens, raised := "", "null", ""
		if err != nil {
			refused = fmt.Sprintf("no answer from Saxo's token endpoint (%s)", saxo.Kind(err))
		} else if object, err := given.object(); err != nil {
			tokens, raised = "", named(err)
		} else {
			tokens = orNull(object)
		}
		if differs, is := otherwise[q.Name]; is {
			q.Refused, q.Got, q.Error = fmt.Sprintf("no answer from Saxo's token endpoint (%s)", differs), "null", ""
		}
		return errors.Join(same(q.Name+", refused", refused, q.Refused), same(q.Name+", tokens", tokens, q.Got),
			same(q.Name+", raised", raised, q.Error), same(q.Name+", heard", heard, q.Heard))
	})
}

func TestWhatGoesWithAForm(t *testing.T) {
	heard := make(chan http.Header, 1)
	listening := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Host", r.Host)
		heard <- r.Header
		w.WriteHeader(http.StatusCreated)
	}))
	defer listening.Close()
	s := server{address: listening.URL, app: made, log: slog.New(slog.DiscardHandler)}
	if _, err := s.post(t.Context(), "a=1"); err != nil {
		t.Fatal(err)
	}
	want := http.Header{
		"Host": {listening.Listener.Addr().String()}, "User-Agent": {"python-requests/2.33.1"}, "Accept-Encoding": {"gzip, deflate"}, "Accept": {"*/*"},
		"Connection": {"keep-alive"}, "Content-Length": {"3"}, "Content-Type": {"application/x-www-form-urlencoded"},
	}
	if err := same("headers", <-heard, want); err != nil {
		t.Error(err)
	}
}

func TestARenewalEndsWithItsContextAloneBetweenTwoTries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		e := &endpoint{t: t, given: []answer{{Status: 503}}, begun: time.Now()}
		s := server{address: "http://saxo.test/token", app: made, log: slog.New(slog.DiscardHandler), dial: e.dial}
		if _, err := s.renew(ctx, "refresh-old", func(string) {}); !errors.Is(err, context.DeadlineExceeded) || len(e.asked) != 1 {
			t.Errorf("%v, after %d requests", err, len(e.asked))
		}
	})
}

// settled is a configuration for a service that logs in to an environment, its tokens in a folder.
func settled(t *testing.T, environment, folder string, app any) *config.Config {
	t.Helper()
	c, err := config.Load("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("saxo_auth.env", environment)
	c.Lay("authentication.persistant.token_path", folder+"/persist_token.json")
	c.Lay("authentication.saxo.app_config_object", app)
	return c
}

func TestWhereTheBrowserIsSentBack(t *testing.T) {
	type question struct {
		Variable string          `json:"variable"`
		App      json.RawMessage `json:"app"`
		Redirect string          `json:"redirect"`
	}
	reference.Each(t, "redirects", func(q question) error {
		app, err := pyjson.Unmarshal(q.App)
		if err != nil {
			return err
		}
		variable := func(name string) string {
			return map[string]string{"SAXO_REDIRECT_URL": q.Variable}[name]
		}
		got := Redirect(settled(t, "live", t.TempDir(), app), variable)
		return same(strings.TrimSpace(q.Variable)+string(q.App), got, q.Redirect)
	})
}
