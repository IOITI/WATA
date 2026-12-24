package operator

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/web"
)

var silent = slog.New(slog.DiscardHandler)

func TestAPasswordIsHashedAsPythonHashesIt(t *testing.T) {
	reference.Each(t, "keys", func(c struct {
		Password, Salt, Key string
		N, R, P             int
	}) error {
		salt, _ := hex.DecodeString(c.Salt)
		key, err := scrypt(c.Password, salt, c.N, c.R, c.P, keyLength)
		if err != nil || hex.EncodeToString(key) != c.Key {
			return reference.Different(fmt.Sprint(c.Password, c.N, c.R, c.P), fmt.Sprint(hex.EncodeToString(key), err), c.Key)
		}
		return nil
	})
}

func TestAOneTimeCodeIsOfItsPeriod(t *testing.T) {
	reference.Each(t, "codes", func(c struct {
		Secret, Code, Address string
		Now                   int64
		Period                *int64
	}) error {
		want := int64(-1)
		if c.Period != nil {
			want = *c.Period
		}
		got, err := periodOf(c.Secret, c.Code, time.Unix(c.Now, 0))
		if err != nil || got != want {
			return reference.Different(fmt.Sprintf("%q at %d", c.Code, c.Now), fmt.Sprint(got, err), fmt.Sprint(want))
		}
		if got := CodeAddress(strings.ToUpper(c.Secret)); got != c.Address {
			return reference.Different("the address", got, c.Address)
		}
		return nil
	})
}

// at waits for a moment of a series, in milliseconds since its start.
func at(start time.Time, ms int) {
	time.Sleep(time.Until(start.Add(time.Duration(ms) * time.Millisecond)))
}

func TestAttemptsToSignInAreHeldBack(t *testing.T) {
	reference.Each(t, "throttles", func(c struct {
		Steps []struct {
			At           int
			What, Client string
		}
		Said []int
	}) error {
		var said []int
		synctest.Test(t, func(*testing.T) {
			var throttle Throttle
			start := time.Now()
			for _, step := range c.Steps {
				at(start, step.At)
				answer := 0
				switch step.What {
				case "admit":
					answer = throttle.Admit(step.Client)
				case "release":
					throttle.Release(step.Client)
				case "failure":
					if throttle.Failed(step.Client) {
						answer = 1
					}
				case "success":
					throttle.Succeeded(step.Client)
				}
				said = append(said, answer)
			}
		})
		if !reflect.DeepEqual(said, c.Said) {
			return reference.Different(fmt.Sprint(c.Steps), fmt.Sprint(said), fmt.Sprint(c.Said))
		}
		return nil
	})
}

func TestASessionEndsWhenItIsNotUsedOrTooOld(t *testing.T) {
	reference.Each(t, "sessions", func(c struct {
		Idle, Most time.Duration
		Steps      []struct {
			At, Which int
			What      string
			Password  int64
		}
		Said []bool
	}) error {
		var said []bool
		synctest.Test(t, func(*testing.T) {
			sessions, tokens := Sessions{Idle: c.Idle * time.Minute, Most: c.Most * time.Minute}, []string{}
			start := time.Now()
			for _, step := range c.Steps {
				at(start, step.At)
				answer := true
				switch step.What {
				case "open":
					tokens = append(tokens, sessions.Open(step.Password))
				case "use":
					answer = sessions.Use(tokens[step.Which], step.Password)
				case "alive":
					answer = sessions.Alive(tokens[step.Which], step.Password)
				case "close":
					sessions.Close(tokens[step.Which])
				}
				said = append(said, answer)
			}
		})
		if !reflect.DeepEqual(said, c.Said) {
			return reference.Different(fmt.Sprint(c.Steps), fmt.Sprint(said), fmt.Sprint(c.Said))
		}
		return nil
	})
}

func TestARequestComesFromWhereAProxySaysOrFromItsOwnAddress(t *testing.T) {
	reference.Each(t, "addresses", func(c struct {
		Hosts, Found  []string
		Peer, Address string
		Said          *string
	}) error {
		proxies := NewProxies(c.Hosts, silent)
		proxies.lookup = func(context.Context, string) (found []netip.Addr, _ error) {
			for _, address := range c.Found {
				found = append(found, netip.MustParseAddr(address))
			}
			return found, nil
		}
		proxies.look(t.Context())
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(c.Peer), 5000).String()
		if c.Said != nil {
			r.Header.Set("X-Forwarded-For", *c.Said)
		}
		if got := proxies.Address(r); got != c.Address {
			return reference.Different(fmt.Sprint(c.Hosts, c.Found, c.Peer, r.Header), got, c.Address)
		}
		return nil
	})
}

func TestAProxyThatIsLostIsSaidOnceAndItsAddressKept(t *testing.T) {
	var said strings.Builder
	proxies, there := NewProxies([]string{"traefik"}, slog.New(slog.NewTextHandler(&said, nil))), true
	proxies.lookup = func(context.Context, string) ([]netip.Addr, error) {
		if !there {
			return nil, os.ErrDeadlineExceeded
		}
		return []netip.Addr{netip.MustParseAddr("172.18.0.9"), netip.MustParseAddr("::ffff:172.18.0.9")}, nil
	}
	proxies.look(t.Context())
	there = false
	proxies.look(t.Context())
	proxies.look(t.Context())
	if !proxies.believed("172.18.0.9") {
		t.Error("its address is forgotten")
	}
	if strings.Count(said.String(), "level=WARN") != 1 || !strings.Contains(said.String(), "its last known address is kept") || !strings.Contains(said.String(), "is at 172.18.0.9\"") {
		t.Errorf("said: %s", said.String())
	}
}

func TestOnlyTheAdminsOwnPageChangesSomething(t *testing.T) {
	desk := &Desk{Proxies: NewProxies(nil, silent), Log: silent}
	reference.Each(t, "origins", func(c struct {
		Origin, Host string
		Taken        bool
	}) error {
		r := httptest.NewRequest(http.MethodPost, "/api/x", nil)
		r.Host = c.Host
		r.Header.Set("Origin", c.Origin)
		if got := desk.sameOrigin(r) == nil; got != c.Taken {
			return reference.Different(c.Origin+" to "+c.Host, fmt.Sprint(got), fmt.Sprint(c.Taken))
		}
		return nil
	})
}

func TestWhatIsDoneIsSaidAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "records", func(c struct{ Action, Detail, Told, Line string }) error {
		if got := announced("10.0.0.7", c.Action, c.Detail); got != c.Told {
			return reference.Different(c.Detail, got, c.Told)
		}
		var line strings.Builder
		trail := Trail{Path: filepath.Join(t.TempDir(), "a", "audit.jsonl"), Log: slog.New(lines{&line})}
		trail.Add("10.0.0.7", c.Action, c.Detail)
		if line.String() != c.Line {
			return reference.Different(c.Detail, line.String(), c.Line)
		}
		return nil
	})
}

// lines keeps what a log is told.
type lines struct{ into *strings.Builder }

func (l lines) Enabled(context.Context, slog.Level) bool { return true }
func (l lines) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l lines) WithGroup(string) slog.Handler            { return l }
func (l lines) Handle(_ context.Context, said slog.Record) error {
	l.into.WriteString(said.Message)
	return nil
}

func TestTheLastEntriesOfTheTrailAreRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	trail := Trail{Path: path, Log: silent}
	if entries, err := trail.Read(5); err != nil || len(entries) != 0 {
		t.Errorf("without a file: %v, %v", entries, err)
	}
	reference.Each(t, "trails", func(c struct {
		Content, Entries string
		Limit            int
	}) error {
		if err := os.WriteFile(path, []byte(c.Content), 0o600); err != nil {
			return err
		}
		entries, err := trail.Read(c.Limit)
		if got := string(pyjson.MustMarshal(entries, pyjson.Style{Unicode: true})); err != nil || got != c.Entries {
			return reference.Different(c.Content, got, c.Entries)
		}
		return nil
	})
	if err := os.WriteFile(path, []byte(strings.Repeat(`{"detail": "a line that is not the first"}`+"\n", tailOfTrail/40)), 0o600); err != nil {
		t.Fatal(err)
	}
	trail.Add("10.0.0.7", "login", "é")
	entries, err := trail.Read(2)
	if err != nil || len(entries) != 2 || entries[0].Get("detail") != "é" || entries[0].Get("ip") != "10.0.0.7" || entries[1].Get("detail") != "a line that is not the first" {
		t.Errorf("read %v, %v", entries, err)
	}
}

// cookieOf is the first cookie an answer gives.
func cookieOf(answer *httptest.ResponseRecorder) *http.Cookie {
	return (&http.Response{Header: answer.Header()}).Cookies()[0]
}

func TestTheOperatorSignsInAndOut(t *testing.T) {
	credentials := NewCredentials(filepath.Join(t.TempDir(), "admin", "credentials.json"), silent)
	told := make(chan string, 10)
	desk := &Desk{
		Credentials: credentials, Sessions: &Sessions{Idle: time.Hour, Most: 12 * time.Hour}, Proxies: NewProxies(nil, silent), Log: silent,
		Trail:  &Trail{Path: filepath.Join(t.TempDir(), "audit.jsonl"), Log: silent, Tell: func(_ context.Context, text string) error { told <- text; return nil }},
		Secure: true,
	}
	server := web.NewServer(silent, nil)
	server.Post("/api/session", desk.SignIn)
	signedIn := server.Behind(desk.SignedIn)
	signedIn.Delete("/api/session", desk.SignOut)
	signedIn.Get("/api/any", func(*http.Request, *struct{}) (any, error) { return "yes", nil })
	ask := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://admin.example.com"+path, strings.NewReader(body))
		r.Header.Set("Origin", "https://admin.example.com")
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, want string) {
		t.Helper()
		if got := fmt.Sprint(w.Code, " ", w.Body.String()); got != want {
			t.Errorf("answered %s, wanted %s", got, want)
		}
	}
	const password = `{"password": "a password of the tests"}`
	expect(ask("POST", "/api/session", password, nil), `503 {"detail":"No admin password is set. Run wataadminpasswd on the server."}`)
	if err := credentials.SetPassword("too short"); err == nil || err.Error() != "Password must be at least 12 characters long" {
		t.Errorf("a short password: %v", err)
	}
	if err := credentials.SetPassword("a password of the tests"); err != nil {
		t.Fatal(err)
	}
	expect(ask("GET", "/api/any", "", nil), `401 {"detail":"Not authenticated"}`)
	in := ask("POST", "/api/session", password, nil)
	expect(in, "204 ")
	cookie := cookieOf(in)
	if got := in.Header().Get("Set-Cookie"); got != "__Host-wata_admin_session="+cookie.Value+"; Path=/; Max-Age=43200; HttpOnly; Secure; SameSite=Strict" || len(cookie.Value) != 43 {
		t.Errorf("the cookie: %s", got)
	}
	expect(ask("GET", "/api/any", "", cookie), `200 "yes"`)
	if got := <-told; !strings.HasPrefix(got, "🛠 WATA Admin: login\nFrom 192.0.2.1") {
		t.Errorf("told %q", got)
	}

	secret, err := credentials.EnableSecondFactor()
	if err != nil {
		t.Fatal(err)
	}
	// The file changed: the sessions opened before are closed.
	expect(ask("GET", "/api/any", "", cookie), `401 {"detail":"Not authenticated"}`)
	expect(ask("POST", "/api/session", password, nil), `401 {"detail":"Invalid password or code"}`)
	code, _ := codeOf(secret, time.Now().Unix()/codePeriod)
	withCode := strings.Replace(password, "}", `, "code": "`+code+`"}`, 1)
	out := ask("POST", "/api/session", withCode, nil)
	expect(out, "204 ")
	expect(ask("POST", "/api/session", withCode, nil), `401 {"detail":"Invalid password or code"}`) // used up
	cookie = cookieOf(out)
	expect(ask("DELETE", "/api/session", "", cookie), "204 ")
	expect(ask("GET", "/api/any", "", cookie), `401 {"detail":"Not authenticated"}`)

	if err := credentials.DisableSecondFactor(); err != nil || credentials.SecondFactor() {
		t.Errorf("the second factor is still on: %v", err)
	}
	for range mostFailures - 1 { // the code that was used up is the first
		expect(ask("POST", "/api/session", `{"password": "another"}`, nil), `401 {"detail":"Invalid password"}`)
	}
	locked := ask("POST", "/api/session", password, nil)
	expect(locked, `429 {"detail":"Too many failed attempts","retry_after":900}`)
	if locked.Header().Get("Retry-After") != "900" {
		t.Errorf("wait %s", locked.Header().Get("Retry-After"))
	}
}

// The file holds no password, is the admin's alone to read, and one that cannot be read lets nobody in. A new password keeps
// the second factor.
func TestTheFileOfThePassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin", "credentials.json")
	credentials := NewCredentials(path, silent)
	if _, err := credentials.EnableSecondFactor(); err == nil || credentials.Configured() {
		t.Errorf("a second factor before a password: %v", err)
	}
	const password = "a password of the tests"
	if err := credentials.SetPassword(password); err != nil {
		t.Fatal(err)
	}
	secret, err := credentials.EnableSecondFactor()
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if about, err := os.Stat(path); err != nil || about.Mode().Perm() != 0o600 || strings.Contains(string(first), password) {
		t.Errorf("the file is %v, %v and holds %s", about.Mode().Perm(), err, first)
	}
	if err := credentials.SetPassword(password); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) == string(first) || !strings.Contains(string(again), secret) || !credentials.Verify(password) {
		t.Errorf("the same password again: %s after %s", again, first)
	}
	for _, broken := range []string{"", "{", "[]", `{"algorithm": "scrypt"}`, strings.Replace(string(first), `"salt": "`, `"salt": "zz`, 1)} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if credentials.Verify(password) || credentials.Verify("") {
			t.Errorf("a password was taken by the file %q", broken)
		}
	}
}
