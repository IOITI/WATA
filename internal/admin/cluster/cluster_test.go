package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/web"
)

var now = time.Date(2027, 1, 9, 20, 0, 0, 0, time.UTC)

// two is a cluster whose second server is ready.
func two() cluster.State {
	fine := cluster.Vote{By: cluster.ByBucket, At: now.Add(-time.Second), Milliseconds: 48}
	return cluster.State{
		At: now, Server: "srv1", Release: "1.3.0", Leads: true, Online: true, Saxo: true, Leader: "srv1", Term: 3, Ready: "srv2", Vote: fine,
		Members: []cluster.Member{{Name: "srv1", Address: "192.0.2.1:7443"}, {Name: "srv2", Address: "192.0.2.2:7443"}},
		Reached: map[string]cluster.Reached{"srv2": {At: now.Add(-2 * time.Second), Milliseconds: 9, Release: "1.3.0", Saxo: true, Ahead: 12, Own: &cluster.Own{
			At: now, Online: true, Saxo: true, Vote: fine, Machine: &cluster.Machine{DiskFree: 74, Containers: []cluster.Container{}},
			Files: map[string]cluster.Files{"settings": {At: now.Add(-2 * time.Second)}, "history": {At: now.Add(-40 * time.Second)}},
		}}},
		Database: cluster.Base{Primary: true, Behind: map[string]int64{"srv2": 0}},
		History:  []cluster.Change{{At: now.Add(-48 * time.Hour), Term: 1, To: "srv1", How: cluster.Created}},
	}
}

func TestWhetherAnotherServerWouldTakeOver(t *testing.T) {
	t.Parallel()
	own := func(change func(o *cluster.Own)) func(s *cluster.State) {
		return func(s *cluster.State) {
			r := s.Reached["srv2"]
			one := *r.Own
			change(&one)
			r.Own = &one
			s.Reached["srv2"] = r
		}
	}
	for name, one := range map[string]struct {
		change  func(s *cluster.State)
		able    bool
		failed  string // the checks that do not pass
		trouble string
		grave   bool
	}{
		"fine": {able: true},
		"silent for a minute": {change: func(s *cluster.State) {
			r := s.Reached["srv2"]
			r.At = now.Add(-time.Minute)
			s.Reached["srv2"], s.Ready = r, ""
		}, failed: "reached database files release clocks vote internet disk takeover", trouble: "No server would take over. srv2: it has not answered since 19:59:00 UTC"},
		"its copy is late":   {change: func(s *cluster.State) { s.Ready, s.Database.Behind = "", map[string]int64{"srv2": 12 << 20} }, failed: "database", trouble: "No server would take over. srv2: its copy lacks 12 MB"},
		"held":               {change: func(s *cluster.State) { s.Hold = true }, failed: "takeover", trouble: "No server would take over: automatic takeover is switched off"},
		"another release":    {change: func(s *cluster.State) { r := s.Reached["srv2"]; r.Release = "1.3.1"; s.Reached["srv2"] = r }, able: true, failed: "release"},
		"a clock of its own": {change: func(s *cluster.State) { r := s.Reached["srv2"]; r.Ahead = -4200; s.Reached["srv2"] = r }, able: true, failed: "clocks"},
		"no way to Saxo":     {change: own(func(o *cluster.Own) { o.Saxo = false }), failed: "internet", trouble: "No server would take over. srv2: it does not reach Saxo"},
		"a full disk":        {change: own(func(o *cluster.Own) { o.Machine = &cluster.Machine{DiskFree: 4} }), able: true, failed: "disk"},
		"files of a while ago": {change: own(func(o *cluster.Own) {
			o.Files = map[string]cluster.Files{"settings": {At: now.Add(-time.Hour), Error: "cut"}}
		}), able: true, failed: "files"},
		"it says why not":       {change: own(func(o *cluster.Own) { o.Refusal = "The lead was taken 3 times in a day: a person has to look." }), failed: "takeover", trouble: "No server would take over. srv2: The lead was taken 3 times in a day: a person has to look"},
		"the vote is lost":      {change: func(s *cluster.State) { s.Vote.At, s.Vote.Error = now.Add(-time.Minute), "The bucket does not answer." }, able: true, trouble: "The vote has not answered for a while: The bucket does not answer. Nobody can take over until it does"},
		"and the other server":  {change: func(s *cluster.State) { s.Vote.At, s.Vote.Error, s.Ready = now.Add(-time.Minute), "Cut.", "" }, failed: "database", trouble: "The vote has not answered for a while: Cut. Nobody can take over until it does", grave: true},
		"two servers that vote": {change: func(s *cluster.State) { s.Vote.By, s.Vote.Voters = cluster.ByServers, 1 }, failed: "takeover", trouble: "No server would take over. srv2: The servers vote, and are not three yet: another one can only be made to lead by hand"},
	} {
		s := two()
		if one.change != nil {
			one.change(&s)
		}
		j := Judge(s, now)
		var failed []string
		for _, c := range j.Servers[0].Checks {
			if c.State != pass {
				failed = append(failed, c.Name)
			}
			if c.Detail == "" {
				t.Errorf("%s: %s says nothing", name, c.Name)
			}
		}
		if j.Servers[0].Able != one.able || strings.Join(failed, " ") != one.failed || j.Trouble != one.trouble || j.Grave != one.grave {
			t.Errorf("%s: %t, %q, %q, %t", name, j.Servers[0].Able, failed, j.Trouble, j.Grave)
		}
	}
	if j := Judge(two(), now); j.Title != "srv1 leads. srv2 is ready to take over." || !strings.Contains(j.Then, "srv2 would lead after about 20 s") {
		t.Errorf("%+v", j)
	}

	// Seen from the server that waits, the leader gone.
	s := two()
	s.Server, s.Leads, s.Online, s.Saxo = "srv2", false, true, true
	s.Reached = map[string]cluster.Reached{"srv1": {At: now.Add(-time.Hour), Release: "1.3.0", Error: "no route"}}
	s.Files, s.Machine = map[string]cluster.Files{"settings": {At: now}, "history": {At: now}}, &cluster.Machine{DiskFree: 60}
	if j := Judge(s, now); !j.Servers[0].Able || j.Title != "srv1 does not answer." || !strings.HasPrefix(j.Then, "srv2 takes the lead by itself") || !j.Grave {
		t.Errorf("%+v", j)
	}
	s.Ready, s.Refusal = "", "This server's copy may lack confirmed rows."
	if j := Judge(s, now); j.Servers[0].Able || !strings.HasPrefix(j.Then, "No server takes over by itself.") || !strings.HasPrefix(j.Trouble, "srv1, which led, does not answer. No server takes over. srv2: its copy") {
		t.Errorf("%+v", j)
	}
	alone := two()
	alone.Members, alone.Ready = alone.Members[:1], ""
	if j := Judge(alone, now); j.Trouble != "" || len(j.Servers) != 0 || j.Title != "srv1 leads, alone." {
		t.Errorf("%+v", j)
	}
}

// agent stands for watacluster.
type agent struct {
	mu     sync.Mutex
	state  cluster.State
	refuse string
	asked  []string
}

func (a *agent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/state" {
		_ = json.NewEncoder(w).Encode(a.state)
		return
	}
	a.asked = append(a.asked, r.URL.Path+" "+string(body))
	if a.refuse != "" {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": a.refuse})
		return
	}
	_, _ = io.WriteString(w, `{"code":"wata-x"}`)
}

func (a *agent) set(change func(a *agent)) { a.mu.Lock(); defer a.mu.Unlock(); change(a) }

func (a *agent) last() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.asked) == 0 {
		return ""
	}
	return a.asked[len(a.asked)-1]
}

func anAgent(t *testing.T) (*agent, Agent) {
	t.Helper()
	folder, err := os.MkdirTemp("", "wk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	if err := os.Mkdir(filepath.Join(folder, "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	socket, err := new(net.ListenConfig).Listen(t.Context(), "unix", filepath.Join(folder, agentSocket))
	if err != nil {
		t.Fatal(err)
	}
	a := &agent{state: two()}
	server := &http.Server{Handler: a, ReadHeaderTimeout: time.Second}
	go func() { _ = server.Serve(socket) }()
	t.Cleanup(func() { _ = server.Close() })
	return a, Agent{Folder: folder}
}

func TestWhatThePageAsksIsAskedOfTheAgentAndWrittenDown(t *testing.T) {
	t.Parallel()
	a, reached := anAgent(t)
	desk := &operator.Desk{
		Credentials: operator.NewCredentials(filepath.Join(t.TempDir(), "c.json"), slog.New(slog.DiscardHandler)), Sessions: &operator.Sessions{Idle: time.Hour, Most: time.Hour},
		Proxies: operator.NewProxies(nil, slog.New(slog.DiscardHandler)), Trail: &operator.Trail{Path: filepath.Join(t.TempDir(), "audit.jsonl"), Log: slog.New(slog.DiscardHandler)},
		Log: slog.New(slog.DiscardHandler), ActionsOn: true,
	}
	held := 0
	pages := &Pages{Agent: reached, Desk: desk, ActionsOn: true, Now: func() time.Time { return now },
		Situation: func(context.Context) (*deploy.Situation, error) { return &deploy.Situation{PositionsOpen: &held}, nil }}
	server := web.NewServer(slog.New(slog.DiscardHandler), func(err error) *web.Refusal {
		switch {
		case refuse.Is(err, refuse.NotPossible):
			return web.Refuse(http.StatusConflict, err.Error())
		case refuse.Is(err, refuse.Unavailable):
			return web.Refuse(http.StatusBadGateway, err.Error())
		}
		return nil
	})
	pages.Routes(desk.Doors(server))
	if err := desk.Credentials.SetPassword("a password of the tests"); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "wata_admin_session", Value: desk.Sessions.Open(desk.Credentials.Version())}
	ask := func(method, path, body string) (int, string) {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://admin"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://admin")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const at = "/api/system/cluster"
	if code, body := ask("GET", at, ""); code != 200 || !strings.Contains(body, `"title":"srv1 leads. srv2 is ready to take over."`) || !strings.Contains(body, `"holds":null`) {
		t.Errorf("%d %s", code, body)
	}
	for _, one := range []struct {
		path, body string
		code       int
		asked      string
	}{
		{"/invite", "", 200, "/invite {}"},
		{"/let-in", `{"name":"srv3","key":"` + strings.Repeat("a", 64) + `"}`, 200, `/let-in {"key":"` + strings.Repeat("a", 64) + `"}`},
		{"/let-in", `{"name":"srv3","key":"short"}`, 422, ""},
		{"/turn-away", "", 200, "/turn-away {}"},
		{"/takeover", `{"on":false}`, 200, `/hold {"on":true}`},
		{"/lead", `{"to":"srv2"}`, 200, `/give {"name":"srv2"}`},
		{"/remove", `{"name":"srv2"}`, 200, `/remove {"name":"srv2"}`},
		{"/start", `{"force":true}`, 200, `/start {"on":true}`},
		{"/create", `{"name":"srv1","address":"192.0.2.1","vote_by":"servers","secret_key":"none of its business"}`, 200, `/create {"name":"srv1","address":"192.0.2.1","vote_by":"servers"}`},
		{"/create", `{"name":"srv1","address":"192.0.2.1","vote_by":"google"}`, 422, ""},
	} {
		a.set(func(a *agent) { a.asked = nil })
		if code, body := ask("POST", at+one.path, one.body); code != one.code || a.last() != one.asked {
			t.Errorf("%s: %d %s, asked %q", one.path, code, body, a.last())
		}
	}

	// A position is open: the lead is not moved unless the operator insists.
	held = 1
	a.set(func(a *agent) { a.asked = nil })
	if code, body := ask("POST", at+"/lead", `{"to":"srv2"}`); code != 409 || !strings.Contains(body, "a position is open") || a.last() != "" {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := ask("POST", at+"/create", `{"name":"srv1","address":"192.0.2.1","vote_by":"servers"}`); code != 409 || a.last() != "" {
		t.Errorf("%d", code)
	}
	if code, _ := ask("POST", at+"/lead", `{"to":"srv2","force":true}`); code != 200 || a.last() != `/give {"name":"srv2"}` {
		t.Errorf("%d", code)
	}
	a.set(func(a *agent) { a.refuse = "srv2 is not ready." })
	if code, body := ask("POST", at+"/lead", `{"to":"srv2","force":true}`); code != 409 || !strings.Contains(body, "srv2 is not ready.") {
		t.Errorf("%d %s", code, body)
	}
	// From a server that waits, it can only be made to lead itself.
	a.set(func(a *agent) { a.refuse, a.state.Server = "", "srv2" })
	if code, _ := ask("POST", at+"/lead", `{"to":"srv2"}`); code != 409 {
		t.Errorf("%d", code)
	}
	if code, _ := ask("POST", at+"/lead", `{"to":"srv2","force":true}`); code != 200 || a.last() != `/lead {"on":true}` {
		t.Errorf("%d %s", code, a.last())
	}

	trail, err := desk.Trail.Read(100)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, one := range trail {
		said = append(said, one.Text("action"))
	}
	for _, wanted := range []string{"have srv2 lead BY FORCE", "give the lead to srv2 ANYWAY (a position is open, and nothing would watch it while the lead moves)", "remove srv2 from the cluster", "set up a cluster"} {
		if !slices.Contains(said, wanted) {
			t.Errorf("%q is not in the trail: %q", wanted, said)
		}
	}
	if len(said) != 10 {
		t.Errorf("a refusal is written down: %q", said)
	}

	pages.Agent = Agent{Folder: t.TempDir()}
	if code, body := ask("GET", at, ""); code != 200 || !strings.Contains(body, `"available":false`) {
		t.Errorf("%d %s", code, body)
	}
}

func TestWhatHappensIsSaidOnce(t *testing.T) {
	t.Parallel()
	a, reached := anAgent(t)
	var told []string
	var refuses error
	at := now
	w := &Watch{Agent: reached, Folder: t.TempDir(), Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return at },
		Notify: func(_ context.Context, text string) error {
			if refuses == nil {
				told = append(told, text)
			}
			return refuses
		}}
	look := func(s cluster.State) { w.look(t.Context(), s) }
	expect := func(when string, texts ...string) {
		t.Helper()
		if !slices.Equal(told, texts) {
			t.Errorf("%s: %q", when, told)
		}
		told = nil
	}
	look(two())
	expect("an old change is no news")

	s := two()
	s.Term, s.Leader = 4, "srv1"
	s.History = append(s.History, cluster.Change{At: now, Term: 4, From: "srv2", To: "srv1", How: cluster.Took})
	refuses = errors.New("no Telegram")
	look(s)
	expect("Telegram is down")
	refuses = nil
	look(s)
	look(s)
	expect("a takeover", "⚠️ Cluster: srv1 took the lead at 20:00:00 UTC: srv2 had stopped answering. WATA trades from srv1 now.")

	held := s
	held.Hold = true
	look(held)
	at = at.Add(10 * time.Second)
	look(held)
	expect("a trouble of ten seconds")
	at = at.Add(30 * time.Second)
	look(held)
	look(held)
	expect("one that lasts", "⚠️ Cluster: No server would take over: automatic takeover is switched off.")
	// Another console goes on from what was said: that of the server that took over.
	w = &Watch{Agent: reached, Folder: w.Folder, Log: w.Log, Now: w.Now, Notify: w.Notify}
	look(held)
	at = at.Add(time.Minute)
	look(held)
	expect("said already")
	fresh := func(s cluster.State) cluster.State { // as it is seen at that moment
		r := s.Reached["srv2"]
		r.At = at
		s.Vote.At, s.Reached = at, map[string]cluster.Reached{"srv2": r}
		return s
	}
	look(fresh(s))
	at = at.Add(10 * time.Second)
	look(fresh(s))
	expect("it is over", "✅ Cluster: srv1 leads. srv2 is ready to take over.")

	a.set(func(a *agent) { a.state = fresh(held) })
	if entry, is := w.Health(t.Context()); !is || entry.Status != health.Warning || !strings.Contains(entry.Detail, "switched off") {
		t.Errorf("%+v %t", entry, is)
	}
	a.set(func(a *agent) { a.state = cluster.State{Alone: true} })
	if _, is := w.Health(t.Context()); is {
		t.Error("a server that is alone has no such line")
	}
	never := &Watch{Agent: Agent{Folder: t.TempDir()}, Folder: t.TempDir()}
	if _, is := never.Health(t.Context()); is {
		t.Error("nor one without an agent")
	}
	w.Agent = Agent{Folder: t.TempDir()}
	if entry, is := w.Health(t.Context()); !is || entry.Status != health.Unknown {
		t.Errorf("the agent of a cluster is gone: %+v", entry)
	}
}
