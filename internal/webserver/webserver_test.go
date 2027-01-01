package webserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/vault"
)

// lines is a log that keeps what it is given: its level, its logger's name, its words.
type lines struct {
	mu   *sync.Mutex
	said *[][3]string
	name string
}

func aLog() (*slog.Logger, *[][3]string) {
	said := &[][3]string{}
	return slog.New(lines{&sync.Mutex{}, said, "root"}), said
}

func (l lines) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelInfo }
func (l lines) WithGroup(string) slog.Handler                    { return l }

func (l lines) WithAttrs(attributes []slog.Attr) slog.Handler {
	l.name = attributes[0].Value.String()
	return l
}

func (l lines) Handle(_ context.Context, record slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	level := map[slog.Level]string{slog.LevelInfo: "INFO", slog.LevelWarn: "WARNING", slog.LevelError: "ERROR"}[record.Level]
	*l.said = append(*l.said, [3]string{level, l.name, record.Message})
	return nil
}

// page is what is written by many at once, as the stdout of a program is.
type page struct {
	mu   sync.Mutex
	text strings.Builder
}

func (p *page) Write(more []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text.Write(more)
}

// opening is what the service reads as it starts: the rows of its two tokens, or ones that it cannot open, and the token
// of the file of before.
type opening struct {
	Rows       map[string]map[string]string `json:"rows"`
	Unreadable bool                         `json:"unreadable"`
	File       *string                      `json:"file"`
}

// keysOf makes the keys of a server, those of this service as its own.
func keysOf(t *testing.T) vault.Keys {
	t.Helper()
	var roles []string
	for _, name := range []string{vault.WebhookToken, vault.InternalToken} {
		token, _ := vault.Named(name)
		roles = append(roles, token.Readers...)
	}
	folder := t.TempDir()
	if _, err := vault.MakeKeys(folder, roles); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, role), filepath.Join(folder, "own")); err != nil {
		t.Fatal(err)
	}
	return vault.Keys{Folder: folder}
}

// opened is the desk of a service that started so, on a configuration with these sources of signals.
func opened(t *testing.T, keys vault.Keys, o opening, sources any, log *slog.Logger, out io.Writer) *desk {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("webserver.persistant.token_path", filepath.Join(t.TempDir(), "token.json"))
	c.Lay(rules.SignalSourcesPath, sources)
	reader := &vault.Reader{
		Role: role, Keys: keys, Config: c, Secrets: &logging.Secrets{}, Log: slog.New(slog.DiscardHandler),
		Rows: func(_ context.Context, names []string) (map[string]*pyjson.Object, error) {
			rows := map[string]*pyjson.Object{}
			for _, name := range names {
				if o.Unreadable {
					rows[name] = pyjson.Obj("version", 1)
				}
				if parts, set := o.Rows[name]; set {
					value := &pyjson.Object{}
					for key, part := range parts {
						value.Set(key, part)
					}
					row, err := vault.SealRow(name, value, "a test", keys)
					if err != nil {
						return nil, err
					}
					rows[name] = row.Sealed
				}
			}
			return rows, nil
		},
	}
	if o.File != nil {
		if err := reader.KeepTokenFile(*o.File); err != nil {
			t.Fatal(err)
		}
	}
	read, err := reader.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return newDesk(c, doors{read, reader.WebTokens(read)}, log, out)
}

// asked is a request as it comes: each byte of its headers and of its body is a letter of Latin-1 here.
type asked struct {
	At      int64       `json:"at"` // µs since the conversation began
	Method  string      `json:"method"`
	Target  string      `json:"target"`
	Client  string      `json:"client"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
}

func bytesOf(latin1 string) []byte {
	var raw []byte
	for _, letter := range latin1 {
		raw = append(raw, byte(letter))
	}
	return raw
}

func (a asked) request(t *testing.T) *http.Request {
	t.Helper()
	var sent bytes.Buffer
	body := bytesOf(a.Body)
	fmt.Fprintf(&sent, "%s %s HTTP/1.1\r\nHost: wata\r\nContent-Length: %d\r\n", a.Method, a.Target, len(body))
	for _, header := range a.Headers {
		fmt.Fprintf(&sent, "%s: %s\r\n", header[0], bytesOf(header[1]))
	}
	sent.WriteString("\r\n")
	sent.Write(body)
	r, err := http.ReadRequest(bufio.NewReader(&sent))
	if err != nil {
		t.Fatalf("%s %s: %v", a.Method, a.Target, err)
	}
	r.RemoteAddr = net.JoinHostPort(a.Client, "40000")
	return r
}

var aUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)

func TestAConversationIsHeldAsPythonHoldsIt(t *testing.T) {
	type conversation struct {
		Tokens  opening         `json:"tokens"`
		Sources json.RawMessage `json:"sources"`
		Asked   []asked         `json:"asked"`
		Answers json.RawMessage `json:"answers"`
		Log     json.RawMessage `json:"log"`
		Said    string          `json:"said"`
	}
	keys := keysOf(t)
	reference.Each(t, "conversations", func(c conversation) error {
		sources, err := pyjson.Unmarshal(c.Sources)
		if err != nil {
			return err
		}
		log, logged := aLog()
		var said page
		answers := make([]any, len(c.Asked))
		synctest.Test(t, func(t *testing.T) {
			desk := opened(t, keys, c.Tokens, sources, log, &said)
			desk.taken.most = 3
			desk.store = newStore(0) // as Python counts
			handler, began := desk.handler(slog.New(slog.DiscardHandler)), time.Now()
			var asking sync.WaitGroup
			for i, one := range c.Asked {
				asking.Go(func() {
					r := one.request(t)
					time.Sleep(time.Duration(one.At) * time.Microsecond)
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					headers := &pyjson.Object{}
					for _, name := range []string{"content-type", "allow", "www-authenticate", "location"} {
						if value := w.Header().Get(name); value != "" {
							headers.Set(name, value)
						}
					}
					answers[i] = pyjson.Obj("at", time.Since(began).Microseconds(), "status", w.Code, "headers", headers, "text", w.Body.String())
				})
			}
			asking.Wait()
		})
		// The uuids are drawn: each is known by its place among them.
		seen := map[string]string{}
		numbered := func(text string) string {
			return aUUID.ReplaceAllStringFunc(text, func(one string) string {
				if seen[one] == "" {
					seen[one] = fmt.Sprintf("uuid-%d", len(seen)+1)
				}
				return seen[one]
			})
		}
		lines := make([]any, len(*logged))
		for i, line := range *logged {
			lines[i] = []any{line[0], line[1], numbered(line[2])}
		}
		for _, one := range answers {
			one := one.(*pyjson.Object)
			one.Set("text", numbered(one.Get("text").(string)))
		}
		for _, part := range []struct {
			name string
			got  []any
			want json.RawMessage
		}{{"logged", lines, c.Log}, {"answered", answers, c.Answers}} {
			want, err := pyjson.Unmarshal(part.want)
			if err != nil {
				return err
			}
			if wanted := want.([]any); len(wanted) != len(part.got) {
				return reference.Different(part.name, laidOut(part.got), laidOut(want))
			}
			for i, want := range want.([]any) {
				if got := part.got[i]; laidOut(got) != laidOut(want) {
					about := part.name
					if part.name == "answered" {
						about = fmt.Sprintf("%+v", c.Asked[i])
					}
					return reference.Different(about, laidOut(got), laidOut(want))
				}
			}
		}
		if got := said.text.String(); got != c.Said {
			return reference.Different("said on stdout", got, c.Said)
		}
		return nil
	}, reference.Renamed{Was: "received from from", Is: "received from"})
}

func laidOut(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Indent: 1})) }

// brought is what a service sends: a signal of an index, dated so many seconds from now, under a key when there is one.
func brought(action, index, key string, age int) *http.Request {
	moment := pytime.Now().Add(-time.Duration(age) * time.Second).Format(pytime.Zulu)
	body := pyjson.MustMarshal(pyjson.Obj("action", action, "indice", index, "signal_timestamp", moment, "alert_timestamp", moment), pyjson.Style{})
	r := httptest.NewRequest(http.MethodPost, signalPath, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer inside")
	if key != "" {
		r.Header.Set(keyHeader, key)
	}
	return r
}

func answered(t *testing.T, handler http.Handler, r *http.Request) (status int, value any) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	value, err := pyjson.Unmarshal(w.Body.Bytes())
	if err != nil {
		t.Errorf("%s %s: %q", r.Method, r.URL, w.Body)
	}
	return w.Code, value
}

func aDesk(t *testing.T) *desk {
	t.Helper()
	return opened(t, keysOf(t), opening{Rows: map[string]map[string]string{
		vault.WebhookToken: {"token": "outside"}, vault.InternalToken: {"token": "inside"},
	}}, nil, slog.New(slog.DiscardHandler), io.Discard)
}

// The Host header is the caller's to write. A path made from it said "/latest-signals" of a request of the webhook, and no
// address was looked at.
func TestTheNameOfAHostOpensNothing(t *testing.T) {
	handler := aDesk(t).handler(slog.New(slog.DiscardHandler))
	for _, host := range []string{"wata", "x/latest-signals?", "x/internal/signal?"} {
		r := httptest.NewRequest(http.MethodPost, "/webhook?token=outside", strings.NewReader("{}"))
		r.Host, r.RemoteAddr = host, "203.0.113.9:40000"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusInternalServerError || w.Body.String() != "Internal Server Error" {
			t.Errorf("a caller from nowhere that names %q: %d %s", host, w.Code, w.Body)
		}
	}
}

func TestASignalSentManyTimesAtOnceIsStoredOnce(t *testing.T) {
	desk := aDesk(t)
	desk.store = newStore(0)
	handler := desk.handler(slog.New(slog.DiscardHandler))
	for _, key := range []string{"rule:1", "rule:2"} {
		told := make([]*pyjson.Object, 50)
		var sending sync.WaitGroup
		for i := range told {
			sending.Go(func() {
				_, value := answered(t, handler, brought("long", key, key, 0))
				told[i], _ = value.(*pyjson.Object)
			})
		}
		sending.Wait()
		first := 0
		for _, one := range told {
			if one.Get("signal_uuid") != told[0].Get("signal_uuid") || one.Get("status") != "success" {
				t.Errorf("%s: %s, and %s", key, laidOut(told[0]), laidOut(one))
			}
			if !one.Has("repeated") {
				first++
			}
		}
		if first != 1 {
			t.Errorf("%s: %d were told that theirs was the first", key, first)
		}
	}
	if desk.store.last != 2 {
		t.Errorf("%d signals stored for two", desk.store.last)
	}
}

// A key is a text of 200 characters at most: a longer one is none, and its signal is stored each time it comes.
func TestAKeyTooLongIsNone(t *testing.T) {
	desk := aDesk(t)
	handler := desk.handler(slog.New(slog.DiscardHandler))
	for length, stored := range map[int]int64{200: 1, 201: 2} {
		before, key := desk.store.last, strings.Repeat("k", length)
		for range 2 {
			answered(t, handler, brought("long", key, key, 0))
		}
		if got := desk.store.last - before; got != stored {
			t.Errorf("a key of %d characters: stored %d times, not %d", length, got, stored)
		}
	}
}

// Signals and rehearsals come from many hands while the polls wait: each poll goes on from the last signal it saw, and
// misses none.
func TestNoPollMissesASignal(t *testing.T) {
	const hands, each = 8, 40
	handler := aDesk(t).handler(slog.New(slog.DiscardHandler))
	var polling, sending sync.WaitGroup
	for range 4 {
		polling.Go(func() {
			seen, last := map[string]bool{}, int64(0)
			for len(seen) < hands*each {
				r := httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?after=%d&wait_ms=20000", pollPath, last), nil)
				r.Header.Set("Authorization", "Bearer inside")
				status, value := answered(t, handler, r)
				signals, _ := value.([]any)
				if status != http.StatusOK || len(signals) == 0 {
					t.Errorf("after %d, with %d of %d seen: %d %v", last, len(seen), hands*each, status, value)
					return
				}
				before := last
				for _, one := range signals {
					one := one.(*pyjson.Object)
					index, seq := one.Get("indice").(string), one.Get("seq").(int64)
					if seen[index] || seq <= before {
						t.Errorf("after %d: %s, seen already: %v", before, laidOut(one), seen[index])
					}
					seen[index], last = true, max(last, seq)
				}
			}
		})
	}
	for hand := range hands {
		sending.Go(func() {
			for i := range each {
				rehearsal := brought("long", "rehearsed", "", 0)
				rehearsal.URL.Path = warmPath
				for _, r := range []*http.Request{brought("long", fmt.Sprintf("%d-%d", hand, i), "", 0), rehearsal} {
					if status, value := answered(t, handler, r); status != http.StatusOK {
						t.Errorf("%s: %d %s", r.URL, status, laidOut(value))
					}
				}
			}
		})
	}
	sending.Wait()
	polling.Wait()
}

// The trader is told nothing by a poll cut off: an empty answer before its time would have it ask slowly from then on.
func TestAPollCutOffIsNotAnswered(t *testing.T) {
	asking, cutOff := context.WithCancel(t.Context())
	time.AfterFunc(10*time.Millisecond, cutOff)
	if found, err := newStore(0).newer(asking, 0, 20*time.Second); err == nil {
		t.Errorf("answered: %v", found)
	}
}
