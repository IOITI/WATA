package endpoint

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/mcptokens"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
)

var silent = slog.New(slog.DiscardHandler)

// tokens opens for "Bearer one" and "Bearer two".
type tokens struct{}

func (tokens) Verify(_ context.Context, presented string) (mcptokens.Caller, bool) {
	if presented != "one" && presented != "two" {
		return mcptokens.Caller{}, false
	}
	return mcptokens.Caller{Name: "claude-" + presented, ID: presented, EndsAt: "2027-01-01T00:00:00Z"}, true
}

func ask(handler http.Handler, method, from, authorization string, headers ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/mcp", strings.NewReader("{}"))
	request.RemoteAddr = from
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, request)
	return answer
}

func TestTheGate(t *testing.T) {
	var seen []Caller
	paused := false
	gate := Gate{Tokens: tokens{}, Address: func(r *http.Request) string { return r.RemoteAddr }, Paused: func() bool { return paused },
		Log: silent}.Guard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		caller, _ := CallerOf(r.Context())
		seen = append(seen, caller)
	}))
	says := func(answer *httptest.ResponseRecorder, status int, text string) {
		t.Helper()
		if answer.Code != status || !strings.Contains(answer.Body.String(), text) {
			t.Errorf("got %d %s, not %d with %q", answer.Code, answer.Body, status, text)
		}
	}
	for _, method := range []string{"GET", "DELETE", "PUT", "PATCH"} {
		got := ask(gate, method, "a", "Bearer one")
		says(got, 405, "POST requests only")
		if got.Header().Get("Allow") != "POST" {
			t.Error("no Allow")
		}
	}
	says(ask(gate, "POST", "a", "Bearer one", "Origin", ""), 403, "web page")
	says(ask(gate, "POST", "a", "Basic one"), 401, "valid token")
	if got := ask(gate, "POST", "a", ""); got.Header().Get("WWW-Authenticate") != `Bearer realm="wata"` {
		t.Error("no WWW-Authenticate")
	}
	says(ask(gate, "POST", "a", "bEaReR  one "), 200, "")
	if len(seen) != 1 || seen[0] != (Caller{Name: "claude-one", ID: "one", EndsAt: "2027-01-01T00:00:00Z"}) {
		t.Fatalf("called for %v", seen)
	}
	paused = true
	says(ask(gate, "POST", "a", "Bearer one"), 503, "switched the MCP endpoint off")
	says(ask(gate, "POST", "a", "Bearer no"), 401, "valid token")
	paused = false

	// A token that opens forgets the failures before it; ten in a row lock the address out, a right token included.
	ask(gate, "POST", "a", "Bearer one")
	for range 9 {
		says(ask(gate, "POST", "a", "Bearer no"), 401, "")
	}
	says(ask(gate, "POST", "a", "Bearer one"), 200, "")
	for range 10 {
		says(ask(gate, "POST", "a", "Bearer no"), 401, "")
	}
	locked := ask(gate, "POST", "a", "Bearer one")
	says(locked, 429, "Too many refused tokens")
	if wait := locked.Header().Get("Retry-After"); wait != "900" {
		t.Errorf("locked for %s s", wait)
	}
	says(ask(gate, "POST", "b", "Bearer one"), 200, "")
}

// Four calls of one token are under way at once, and no more; another token's are its own.
func TestCallsOfOneTokenTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		within := map[string]int{}
		release := make(chan struct{})
		gate := Gate{Tokens: tokens{}, Address: func(*http.Request) string { return "a" }, Log: silent}.Guard(
			http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				caller, _ := CallerOf(r.Context())
				mu.Lock()
				within[caller.ID]++
				mu.Unlock()
				<-release
			}))
		for range 6 {
			go ask(gate, "POST", "a", "Bearer one")
		}
		go ask(gate, "POST", "a", "Bearer two")
		synctest.Wait()
		if within["one"] != 4 || within["two"] != 1 {
			t.Errorf("under way: %v", within)
		}
		close(release)
	})
}

func TestThePause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin", "mcp_pause.json")
	pause := OpenPause(path, silent)
	if pause.Paused() || pause.State().Get("changed_at") != nil {
		t.Error("paused before anyone said so")
	}
	at := time.Date(2026, 12, 24, 10, 30, 5, 0, time.FixedZone("", 3600))
	state, err := pause.Set(true, at)
	if err != nil || state.Get("changed_at") != "2026-12-24T09:30:05Z" || !pause.Paused() {
		t.Error(state, err)
	}
	if !OpenPause(path, silent).Paused() {
		t.Error("not kept")
	}
	for content, paused := range map[string]bool{`{"paused": false}`: false, `{"paused": "no"}`: true, `{}`: true, `[]`: true, `not`: true,
		`{"paused": true}`: true} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if OpenPause(path, silent).Paused() != paused {
			t.Errorf("%s: paused %v", content, !paused)
		}
	}
}

func TestTheCallLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log", "mcp.jsonl")
	calls := NewCalls(path, silent)
	long, short := strings.Repeat("x", 199), strings.Repeat("y", 198) // 201 and 200 characters once written
	calls.Record(Call{Caller: "claude-one", Tool: "first", Arguments: pyjson.Obj("long", long, "short", short), Outcome: "ok",
		Took: 1500 * time.Microsecond, Detail: strings.Repeat("d", 400)})
	calls.Record(Call{Tool: "second", Outcome: "ok"})
	recent := calls.Recent(5)
	if len(recent) != 2 || recent[0].Text("tool") != "second" || len(calls.Recent(1)) != 1 {
		t.Fatal(recent)
	}
	first := recent[1]
	if first.In("arguments").Get("short") != short || first.In("arguments").In("long").Get("chars") != 201 ||
		first.Get("milliseconds") != int64(1) || len(first.Text("detail")) != 300 || recent[0].Has("detail") {
		t.Error(string(pyjson.MustMarshal(first, pyjson.Style{})))
	}
	for range keptCalls + 3 {
		calls.Record(Call{Tool: "more"})
	}
	if len(calls.Recent(1000)) != keptCalls {
		t.Error("kept", len(calls.Recent(1000)))
	}
	// A full file is put aside, three at most.
	for range 5 {
		if err := os.Truncate(path, logBytes); err != nil {
			t.Fatal(err)
		}
		calls.Record(Call{Tool: "after"})
	}
	written, err := os.ReadFile(path)
	if err != nil || len(written) > 1000 || strings.Count(string(written), "\n") != 1 {
		t.Error("not started again", err)
	}
	for name, there := range map[string]bool{".1": true, ".2": true, ".3": true, ".4": false} {
		if _, err := os.Stat(path + name); (err == nil) != there {
			t.Error(name, err)
		}
	}
}

func runner(t *testing.T) *Runner {
	t.Helper()
	return &Runner{Calls: NewCalls(filepath.Join(t.TempDir(), "mcp.jsonl"), silent), Jobs: &Jobs{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func gives(value any, err error) func(context.Context, *pyjson.Object) (any, error) {
	return func(context.Context, *pyjson.Object) (any, error) { return value, err }
}

func TestAnAnswerIsHeldToItsSize(t *testing.T) {
	r := runner(t)
	for _, c := range []struct {
		tool    Tool
		refused bool
	}{
		{Tool{Name: "t", Run: gives(strings.Repeat("é", ContextChars), nil)}, false},
		{Tool{Name: "t", Run: gives(strings.Repeat("é", ContextChars+1), nil)}, true},
		{Tool{Name: "t", Export: true, Run: gives(strings.Repeat("é", ContextChars+1), nil)}, false},
		{Tool{Name: "t", Export: true, Run: gives(strings.Repeat("x", exportChars+1), nil)}, true},
		{Tool{Name: "t", Export: true, Chars: 10, Run: gives("01234567890", nil)}, true},
		{Tool{Name: "t", Chars: 10, Run: gives("01234567890", nil)}, false},
	} {
		answer := r.Call(t.Context(), c.tool, pyjson.Obj())
		if answer.IsError != c.refused {
			t.Error(c.tool.Export, c.tool.Chars, answer.IsError)
		}
	}
}

func TestWhatFailsIsSaid(t *testing.T) {
	r := runner(t)
	var logged strings.Builder
	r.Log = slog.New(slog.NewTextHandler(&logged, nil))
	said := func(run func(context.Context, *pyjson.Object) (any, error)) (string, string) {
		answer := r.Call(t.Context(), Tool{Name: "t", Run: run}, pyjson.Obj())
		if !answer.IsError {
			t.Fatal("no error")
		}
		return answer.Content[0].Text, r.Calls.Recent(1)[0].Text("outcome")
	}
	for _, c := range []struct {
		run           func(context.Context, *pyjson.Object) (any, error)
		text, outcome string
	}{
		{gives(nil, refuse.NotPossiblef("Not now")), "Error executing tool t: Not now", "refused"},
		{gives(nil, errors.New("broken")), "Error executing tool t: Unexpected error (RuntimeError) in t: the admin's log has the details", "failed"},
		{func(context.Context, *pyjson.Object) (any, error) { panic("at the disco") },
			"Error executing tool t: Unexpected error (RuntimeError) in t: the admin's log has the details", "failed"},
	} {
		if text, outcome := said(c.run); text != c.text || outcome != c.outcome {
			t.Error(text, outcome)
		}
	}
	// What nobody expected is in the console's log, a refusal is not.
	if got := strings.Count(logged.String(), "MCP tool t failed"); got != 2 || strings.Contains(logged.String(), "Not now") {
		t.Error(got, logged.String())
	}
}

func TestANumberIsGroupedByThousands(t *testing.T) {
	for number, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 32000: "32,000", 1234567: "1,234,567"} {
		if got := Grouped(number); got != want {
			t.Error(number, got)
		}
	}
}

// A log that cannot be written is said once, and again only after it was written meanwhile.
func TestALogThatCannotBeWrittenIsSaidOnce(t *testing.T) {
	var logged strings.Builder
	path := filepath.Join(t.TempDir(), "mcp.jsonl")
	calls := NewCalls(path, slog.New(slog.NewTextHandler(&logged, nil)))
	blocked := func(yes bool) {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if yes {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		calls.Record(Call{Tool: "t"})
		calls.Record(Call{Tool: "t"})
	}
	blocked(true)
	blocked(false)
	blocked(true)
	if got := strings.Count(logged.String(), "Unable to write the MCP call log"); got != 2 {
		t.Error(got, logged.String())
	}
}

func TestTheFreeDiskAskedMayBeOneGigabyte(t *testing.T) {
	for asked, held := range map[int64]bool{1: true, 0: false, 1000: true, 1001: false} {
		limits, err := LimitsFrom(pyjson.Obj("min_free_disk_gb", asked))
		if (err == nil) != held || held && limits.FreeDisk != int(asked) {
			t.Error(asked, limits.FreeDisk, err)
		}
	}
}

func TestLongWorkBecomesAJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := runner(t)
		ctx := WithCaller(t.Context(), Caller{Name: "claude-one"})
		done := make(chan struct{})
		slow := Tool{Name: "slow", Jobs: true, Run: func(context.Context, *pyjson.Object) (any, error) {
			<-done
			return Pictured{Answer: pyjson.Obj("ok", true), PNG: []byte("png")}, nil
		}}
		started := time.Now()
		answer := r.Call(ctx, slow, pyjson.Obj())
		if time.Since(started) != answerSoon || answer.IsError {
			t.Fatal(time.Since(started), answer)
		}
		read, err := pyjson.UnmarshalString(answer.Content[0].Text)
		if err != nil {
			t.Fatal(err)
		}
		line := read.(*pyjson.Object)
		id := line.Text("job")
		if line.Get("state") != "running" || len(id) != 12 {
			t.Fatal(answer.Content[0].Text)
		}
		// A refusal while it works names it, for the caller it is of alone.
		busy := Tool{Name: "other", Jobs: true, Run: gives(nil, refuse.NotPossiblef("Busy"))}
		if got := r.Call(ctx, busy, pyjson.Obj()).Content[0].Text; !strings.HasSuffix(got, "Busy (your job "+id+" of slow is at work: job_wait it)") {
			t.Error(got)
		}
		if got := r.Call(t.Context(), busy, pyjson.Obj()).Content[0].Text; !strings.HasSuffix(got, ": Busy") {
			t.Error(got)
		}
		if _, err := r.JobWait(t.Context(), id, 1); err == nil {
			t.Error("another's job is given")
		}
		started = time.Now()
		if _, running, err := r.Wait(ctx, "slow", id, 7); !running || err != nil || time.Since(started) != 7*time.Second {
			t.Error(running, err, time.Since(started))
		}
		started = time.Now()
		if _, running, _ := r.Wait(ctx, "slow", id, 1000); !running || time.Since(started) != answerSoon {
			t.Error(running, time.Since(started))
		}
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, err := r.Wait(gone, "slow", id, 7); err == nil {
			t.Error("waited for nobody")
		}
		close(done)
		got, running, err := r.Wait(ctx, "slow", id, 7)
		if running || err != nil || got.IsError || got.Content[0].Text != `{"ok":true}` || string(got.Content[1].PNG) != "png" {
			t.Error(got, running, err)
		}
		synctest.Wait()
		if last := r.Calls.Recent(1)[0]; last.Text("outcome") != "ok" || last.Text("detail") != "job "+id {
			t.Error(string(pyjson.MustMarshal(last, pyjson.Style{})))
		}
		// Kept a quarter of an hour.
		time.Sleep(keptFor - time.Second)
		r.Jobs.prune()
		if _, err := r.JobWait(ctx, id, 0); err != nil {
			t.Error(err)
		}
		time.Sleep(2 * time.Second)
		r.Jobs.mu.Lock()
		r.Jobs.prune()
		r.Jobs.mu.Unlock()
		if got, _, _ := r.Wait(ctx, "slow", id, 0); !got.IsError || !strings.HasPrefix(got.Content[0].Text, "No job "+id) {
			t.Error(got)
		}
	})
}

// Five jobs that ended are kept, the newest.
func TestTheNewestJobsAreKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		jobs := &Jobs{}
		var made []*job
		for range 8 {
			made = append(made, jobs.start("t", "a", func() (any, error) { return nil, nil }))
			time.Sleep(time.Second)
		}
		jobs.mu.Lock()
		jobs.prune()
		held := len(jobs.held)
		jobs.mu.Unlock()
		if _, err := jobs.find(made[2].id, "a"); held != keptJobs || err == nil {
			t.Error(held, err)
		}
		if _, err := jobs.find(made[3].id, "a"); err != nil {
			t.Error(err)
		}
	})
}

// A database that cannot be reached is said plainly, its address only in no answer, and a tool that does not answer
// within its time is stopped.
func TestTheDatabaseDownAndAToolTooLongAreSaidPlainly(t *testing.T) {
	r := runner(t)
	db, err := postgres.Open("postgres://nobody:secret@127.0.0.1:1/none?connect_timeout=2", postgres.Options{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	down := func(ctx context.Context, _ *pyjson.Object) (any, error) { return db.TradesToday(ctx) }
	if said := r.Call(t.Context(), Tool{Name: "t", Run: down}, pyjson.Obj()).Content[0].Text; said !=
		"Error executing tool t: The database is unavailable: try again in a while" {
		t.Error(said)
	}
	synctest.Test(t, func(t *testing.T) {
		slow := func(ctx context.Context, _ *pyjson.Object) (any, error) {
			time.Sleep(toolTime + time.Second)
			return "late", nil
		}
		answer := r.Call(t.Context(), Tool{Name: "t", Run: slow}, pyjson.Obj())
		if !answer.IsError || !strings.Contains(answer.Content[0].Text, "No answer within 50 s") {
			t.Error(answer.Content[0].Text)
		}
		time.Sleep(2 * time.Second) // the work goes on until its own end
	})
}
