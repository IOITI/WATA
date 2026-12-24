package luxalgo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

var quiet = slog.New(slog.DiscardHandler)

const listFamilies = "library_list_families"

func answering(text string) *pyjson.Object {
	return pyjson.Obj("content", []any{pyjson.Obj("type", "text", "text", text)})
}

// A sign-in that cannot be read is none: LuxAlgo is asked signed out, and it is said why.
func TestASignInThatCannotBeReadIsNone(t *testing.T) {
	stand := newStandIn(t)
	stand.serve(listingOf([]string{listFamilies}), answering(`{"families": []}`))
	var lines strings.Builder
	client := stand.client(slog.New(slog.NewTextHandler(&lines, nil)), func(context.Context) (string, error) {
		return "", errors.New("the row cannot be opened")
	})
	if _, err := client.Call(t.Context(), listFamilies, pyjson.Obj(), false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lines.String(), "LuxAlgo is asked signed out: the sign-in could not be read (the row cannot be opened)") {
		t.Errorf("said: %s", lines.String())
	}
}

func TestAnAnswerIsKeptAnHourForTheSameSignIn(t *testing.T) {
	stand := newStandIn(t)
	stand.serve(listingOf([]string{listFamilies}), answering(`{"families": []}`))
	bearer := ""
	client := stand.client(quiet, func(context.Context) (string, error) { return bearer, nil })
	now := 1000.0
	client.now = func() float64 { return now }
	ask := func(want int) {
		t.Helper()
		if _, err := client.Call(t.Context(), listFamilies, pyjson.Obj(), false); err != nil {
			t.Fatal(err)
		}
		if got := len(stand.calls()); got != want {
			t.Fatalf("%d calls sent, not %d", got, want)
		}
	}
	ask(1)
	ask(1)
	bearer = "a-token"
	ask(2)
	now += answerKept + 1
	ask(3)
}

func TestAnHourHoldsSoManyCalls(t *testing.T) {
	stand := newStandIn(t)
	stand.serve(listingOf([]string{"library_get_concept"}), answering(`{}`))
	client := stand.client(quiet, nil)
	now := 1000.0
	client.now = func() float64 { return now }
	ask := func(slug int) error {
		_, err := client.Call(t.Context(), "library_get_concept", pyjson.Obj("slug", "s"+strings.Repeat("x", slug%40)+string(rune('a'+slug/40))), false)
		return err
	}
	for i := range callsAnHour {
		if err := ask(i); err != nil {
			t.Fatal(i, err)
		}
	}
	err := ask(callsAnHour)
	if said := (*Refusal)(nil); !errors.As(err, &said) {
		t.Fatal("one call too many was sent:", err)
	}
	now += 3601
	if err := ask(callsAnHour); err != nil {
		t.Fatal(err)
	}
}

// later is an MCP server of the newer handshake that answers as an event stream and wants a session.
func later(t *testing.T, seen *[]string) *httptest.Server {
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			*seen = append(*seen, "DELETE "+r.Header.Get("Mcp-Session-Id"))
			return
		}
		value, _ := pyjson.Unmarshal(body)
		message, _ := value.(*pyjson.Object)
		*seen = append(*seen, message.Text("method")+" "+r.Header.Get("Mcp-Session-Id")+" "+r.Header.Get("Authorization"))
		if !message.Has("id") {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := answering("said")
		switch message.Text("method") {
		case "server/discover":
			http.Error(w, "no", http.StatusBadRequest)
			return
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "s-1")
			result = pyjson.Obj("protocolVersion", legacyVersion, "capabilities", pyjson.Obj())
		case "tools/list":
			result = pyjson.Obj("tools", listingOf([]string{listFamilies}))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		notice := pyjson.Obj("jsonrpc", "2.0", "method", "notifications/progress")
		for _, one := range []*pyjson.Object{notice, pyjson.Obj("jsonrpc", "2.0", "id", message.Get("id"), "result", result)} {
			_, _ = w.Write([]byte("event: message\ndata: " + string(pyjson.MustMarshal(one, pyjson.Style{Unicode: true})) + "\n\n"))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestASessionAnsweredAsAStream(t *testing.T) {
	var seen []string
	client := New(quiet, func(context.Context) (string, error) { return "a-token", nil })
	client.address = later(t, &seen).URL
	answer, err := client.Call(t.Context(), listFamilies, pyjson.Obj(), false)
	if err != nil || answer != "said" {
		t.Fatalf("%v %v", answer, err)
	}
	if !slices.Contains(seen, "DELETE s-1") || !slices.Contains(seen, "tools/call s-1 Bearer a-token") {
		t.Fatalf("%q", seen)
	}
}

// account is an authorisation server: what it hands out, and whether it renews.
type account struct {
	renewals atomic.Int32
	revoked  atomic.Int32
	refuses  atomic.Bool
}

func (a *account) signIn(t *testing.T) (*SignIn, *memoryVault) {
	vault := &memoryVault{}
	sign := NewSignIn(vault)
	sign.over(roundTrip(func(r *http.Request) (int, string) {
		body := ""
		if r.Body != nil {
			read, _ := io.ReadAll(r.Body)
			body = string(read)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "oauth-authorization-server"):
			return 200, `{"issuer": "` + Issuer + `", "authorization_endpoint": "` + authorize + `", "token_endpoint": "` + token +
				`", "registration_endpoint": "` + register + `", "code_challenge_methods_supported": ["S256"]}`
		case strings.HasSuffix(r.URL.Path, "register"):
			return 201, `{"client_id": "client-1"}`
		case strings.HasSuffix(r.URL.Path, "revoke"):
			a.revoked.Add(1)
			return 400, `{"error": "invalid_client"}`
		case strings.Contains(body, "grant_type=refresh_token"):
			a.renewals.Add(1)
			if a.refuses.Load() {
				return 400, `{"error": "invalid_grant"}`
			}
			return 200, `{"access_token": "renewed", "expires_in": "3600"}`
		}
		return 200, `{"access_token": "first", "refresh_token": "turns", "expires_in": 3600}`
	}))
	return sign, vault
}

func signedIn(t *testing.T, sign *SignIn) {
	t.Helper()
	address, err := sign.Begin(t.Context(), "https://wata.example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sign.Finish(t.Context(), "a-made-up-code", queryOf(address)["state"], "operator", nil); err != nil {
		t.Fatal(err)
	}
}

func TestASignInLastsTenMinutes(t *testing.T) {
	sign, _ := (&account{}).signIn(t)
	now := 5000.0
	sign.now = func() float64 { return now }
	address, err := sign.Begin(t.Context(), "https://wata.example")
	if err != nil {
		t.Fatal(err)
	}
	now += stateLasts + 1
	_, err = sign.Finish(t.Context(), "a-made-up-code", queryOf(address)["state"], "operator", nil)
	if !refuse.Is(err, refuse.Invalid) {
		t.Fatal("a sign-in begun too long ago was finished:", err)
	}
}

func TestATokenIsRenewedOnceAndARefusalSaid(t *testing.T) {
	server := &account{}
	sign, vault := server.signIn(t)
	now := 5000.0
	sign.now = func() float64 { return now }
	signedIn(t, sign)
	if got, err := sign.Bearer(t.Context()); got != "first" || err != nil {
		t.Fatal(got, err)
	}
	now += 3600 - renewBefore + 1
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if got, err := sign.Bearer(context.Background()); got != "renewed" || err != nil {
				t.Error(got, err)
			}
		})
	}
	all.Wait()
	if server.renewals.Load() != 1 || vault.kept.Text("refresh_token") != "turns" {
		t.Fatal(server.renewals.Load(), vault.kept.Text("refresh_token"))
	}
	server.refuses.Store(true)
	now += 3600
	if got, err := sign.Bearer(t.Context()); got != "" || err != nil {
		t.Fatal(got, err)
	}
	status, err := sign.Status(t.Context())
	if err != nil || status.Text("refused") == "" {
		t.Fatal(status, err)
	}
	// Signing out removes it whatever LuxAlgo answers of the revocation.
	if _, err := sign.SignOut(t.Context()); err != nil || vault.kept != nil || server.revoked.Load() == 0 {
		t.Fatal(err, server.revoked.Load())
	}
}

// studies answer each check in turn.
type studies struct {
	busy  bool
	fail  error
	asked []string
}

func (s *studies) Busy() bool { return s.busy }

func (s *studies) Study(_ context.Context, _ string, request *pyjson.Object) (*pyjson.Object, error) {
	s.asked = append(s.asked, request.Text("name"))
	if s.fail != nil {
		return nil, s.fail
	}
	return pyjson.Obj("ok", true), nil
}

type given map[string]error

func (g given) Source(_ context.Context, slug string) (*pyjson.Object, error) {
	if err := g[slug]; err != nil {
		return nil, err
	}
	return pyjson.Obj("slug", slug, "name", slug, "source", "//@version=6\n"), nil
}

func checkerOf(t *testing.T, study *studies, sources given) (*Checker, *[]time.Duration) {
	client := New(quiet, nil)
	checker := NewChecker(NewStore(t.TempDir()), client, study, nil, "no/runner", quiet)
	checker.LuxAlgo = sources
	paused := &[]time.Duration{}
	checker.pause = func(_ context.Context, long time.Duration) error { *paused = append(*paused, long); return nil }
	return checker, paused
}

func run(c *Checker) time.Duration {
	for {
		slug, wait := c.next()
		if slug == "" {
			return wait
		}
		c.one(context.Background(), slug)
		if len(c.queue) > 0 && c.queue[len(c.queue)-1] == slug {
			return retryAfter
		}
	}
}

func TestTheQueueIsCheckedOneAtATimeWithinTheHoursPace(t *testing.T) {
	study := &studies{}
	checker, _ := checkerOf(t, study, given{"gone": &Refusal{Words: "Unknown", Unknown: true}})
	now := 100.0
	checker.now = func() float64 { return now }
	slugs := []string{"gone", "one", "one", "Not a slug"}
	for i := range checksAnHour {
		slugs = append(slugs, "s"+string(rune('a'+i)))
	}
	state, err := checker.Ask(slugs)
	if err != nil || state.Get("added") != checksAnHour+2 {
		t.Fatal(state.Get("added"), err)
	}
	study.busy = true
	if wait := run(checker); wait != idleFor || len(study.asked) != 0 {
		t.Fatal("checked while a study runs", wait)
	}
	study.busy = false
	if wait := run(checker); wait != retryAfter || len(study.asked) != checksAnHour {
		t.Fatal(wait, len(study.asked))
	}
	now += 3601
	if wait := run(checker); wait != 0 || len(study.asked) != checksAnHour+1 {
		t.Fatal(wait, len(study.asked))
	}
}

func TestACheckThatCannotBeMadeWaits(t *testing.T) {
	study := &studies{fail: refuse.NotPossiblef("A study runs")}
	checker, paused := checkerOf(t, study, given{"cut": &Refusal{Words: "sign in for the whole source"}, "down": &Refusal{Words: "LuxAlgo did not answer"}})
	for _, slug := range []string{"one", "down"} {
		if _, err := checker.Ask([]string{slug}); err != nil {
			t.Fatal(err)
		}
		next, _ := checker.next()
		checker.pause = func(context.Context, time.Duration) error {
			*paused = append(*paused, retryAfter)
			if state := checker.State(); state.Get("checking") != slug || !slices.Equal(checker.queue, []string{slug}) {
				t.Error("while it waits:", state, checker.queue)
			}
			return nil
		}
		checker.one(t.Context(), next)
		checker.queue = nil
	}
	if len(*paused) != 2 {
		t.Fatal(*paused)
	}
	// A source found cut is noted, and asked again once signed in.
	if _, err := checker.Ask([]string{"cut"}); err != nil {
		t.Fatal(err)
	}
	next, _ := checker.next()
	checker.one(t.Context(), next)
	entry, err := checker.Store.Get("cut")
	if err != nil || entry.Text("state") != cut {
		t.Fatal(entry, err)
	}
	if err := checker.SignedIn(); err != nil || !slices.Equal(checker.queue, []string{"cut"}) {
		t.Fatal(err, checker.queue)
	}
}

func TestASourceReadWholeIsCheckedOnce(t *testing.T) {
	study := &studies{}
	checker, _ := checkerOf(t, study, given{})
	if err := checker.Noticed("one", "//@version=6\n"); err != nil {
		t.Fatal(err)
	}
	run(checker)
	if err := checker.Noticed("one", "//@version=6\n"); err != nil || len(checker.queue) != 0 || len(study.asked) != 1 {
		t.Fatal(err, checker.queue)
	}
	without := NewChecker(NewStore(t.TempDir()), New(quiet, nil), nil, nil, "no/runner", quiet)
	if _, err := without.Ask([]string{"one"}); !refuse.Is(err, refuse.NotPossible) {
		t.Fatal(err)
	}
}

func TestTheCheckerStops(t *testing.T) {
	checker, _ := checkerOf(t, &studies{}, given{})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { checker.Run(ctx); close(done) }()
	stop()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it went on")
	}
}

func TestSignedInIsSaidAndAListingWithoutASchemaRefused(t *testing.T) {
	sign, _ := (&account{}).signIn(t)
	signedIn(t, sign)
	if status, err := sign.Status(t.Context()); err != nil || status.Get("signed_in") != true {
		t.Fatal(status, err)
	}
	stand := newStandIn(t)
	stand.serve(append(listingOf([]string{listFamilies}), pyjson.Obj("name", "library_search")), answering(`{}`))
	// As the SDK refuses a listing that is not one.
	_, err := stand.client(quiet, nil).Tools(t.Context())
	if said := (*Refusal)(nil); !errors.As(err, &said) {
		t.Fatal(err)
	}
}
