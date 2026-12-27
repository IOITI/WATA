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
	"github.com/IOITI/wata/internal/pyjson"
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
	votes := func(voters int, silent time.Duration) func(s *cluster.State) { // srv3 with the two
		return func(s *cluster.State) {
			s.Vote.By, s.Vote.Voters = cluster.ByServers, voters
			s.Members = append(s.Members, cluster.Member{Name: "srv3", Address: "192.0.2.3:7443"})
			s.Reached["srv3"] = cluster.Reached{At: now.Add(-silent)}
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
		"it says why not":           {change: own(func(o *cluster.Own) { o.Refusal = "The lead was taken 3 times in a day: a person has to look." }), failed: "takeover", trouble: "No server would take over. srv2: The lead was taken 3 times in a day: a person has to look"},
		"the vote is lost":          {change: func(s *cluster.State) { s.Vote.At, s.Vote.Error = now.Add(-time.Minute), "The bucket does not answer." }, able: true, trouble: "The vote has not answered for a while: The bucket does not answer. srv2 reaches it, and would take over"},
		"and the other server":      {change: func(s *cluster.State) { s.Vote.At, s.Vote.Error, s.Ready = now.Add(-time.Minute), "Cut.", "" }, failed: "database", trouble: "The vote has not answered for a while: Cut. Nobody can take over until it does", grave: true},
		"two servers that vote":     {change: func(s *cluster.State) { s.Vote.By, s.Vote.Voters = cluster.ByServers, 1 }, failed: "takeover", trouble: "No server would take over. srv2: The servers vote, and are not three yet: another one can only be made to lead by hand"},
		"three, one of them silent": {change: votes(3, time.Minute), failed: "takeover", trouble: "No server would take over. srv2: it would not have enough votes with srv1 gone: srv3 does not answer"},
		"three that answer":         {change: votes(3, time.Second), able: true},
		"five, two of them silent": {change: func(s *cluster.State) {
			votes(5, time.Second)(s)
			s.Members = append(s.Members, cluster.Member{Name: "srv4"}, cluster.Member{Name: "srv5"})
		}, failed: "takeover", trouble: "No server would take over. srv2: it would not have enough votes with srv1 gone: srv4 and srv5 do not answer"},
		"four, one of them silent": {change: func(s *cluster.State) {
			votes(4, time.Second)(s)
			s.Members = append(s.Members, cluster.Member{Name: "srv4", VoteOnly: true})
		}, failed: "takeover", trouble: "No server would take over. srv2: it would not have enough votes with srv1 gone: srv4 does not answer"},
		"five, one of them silent": {change: func(s *cluster.State) {
			votes(5, time.Second)(s)
			s.Members = append(s.Members, cluster.Member{Name: "srv4", VoteOnly: true}, cluster.Member{Name: "srv5"})
			s.Reached["srv5"] = cluster.Reached{At: now}
		}, able: true, trouble: "srv4, which votes, does not answer"},
		"a copy too many that is silent": {change: func(s *cluster.State) { votes(0, time.Minute)(s); s.Vote.By = cluster.ByBucket }, able: true, trouble: "srv3, which holds a copy, does not answer"},
		"one that was left behind votes no more": {change: func(s *cluster.State) {
			votes(3, time.Second)(s)
			s.Members = append(s.Members, cluster.Member{Name: "srv4", VoteOnly: true})
			s.Members[2].Lost = true
		}, failed: "takeover", trouble: "No server would take over. srv2: it would not have enough votes with srv1 gone: srv4 does not answer"},
		"the one that comes closest is named": {change: func(s *cluster.State) {
			votes(0, time.Second)(s)
			late := *s.Reached["srv2"].Own
			fine := late
			late.Files, late.Machine, fine.Online = nil, &cluster.Machine{DiskFree: 4}, false
			s.Vote.By, s.Ready, s.Database.Behind = cluster.ByBucket, "", map[string]int64{"srv2": 12 << 20}
			s.Reached = map[string]cluster.Reached{"srv2": {At: now, Release: "1.3.0", Own: &late}, "srv3": {At: now, Release: "1.3.0", Own: &fine}}
		}, failed: "database files disk", trouble: "No server would take over. srv2: its copy lacks 12 MB"},
		"one that was left behind": {change: func(s *cluster.State) {
			votes(3, time.Minute)(s)
			s.Members = append(s.Members, cluster.Member{Name: "srv4", VoteOnly: true})
			s.Members[2].Lost, s.Reached["srv4"] = true, cluster.Reached{At: now}
		}, able: true},
	} {
		s := two()
		if one.change != nil {
			one.change(&s)
		}
		j := Judge(s, now)
		j.Servers = slices.DeleteFunc(j.Servers, func(one Server) bool { return one.Name != "srv2" })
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
	// Its agent began once srv1 was gone.
	s.Reached = map[string]cluster.Reached{"srv1": {Error: "no route"}}
	if j := Judge(s, now); j.Title != "srv1 does not answer." || !j.Grave {
		t.Errorf("%+v", j)
	}
	alone := two()
	alone.Members, alone.Ready = alone.Members[:1], ""
	if j := Judge(alone, now); j.Trouble != "" || len(j.Servers) != 0 || j.Title != "srv1 leads, alone." {
		t.Errorf("%+v", j)
	}
}

// A leader that lost the vote has its programs stop, and is the leader all the same by what was voted last.
func TestALeaderThatTradesNoMoreIsNotSaidToLead(t *testing.T) {
	t.Parallel()
	cut := cluster.Vote{By: cluster.ByBucket, At: now.Add(-time.Hour), Error: "The bucket does not answer."}
	own := two() // on itself, which reaches neither the vote nor srv2
	own.Leads, own.Ready, own.Vote, own.Reached = false, "", cut, map[string]cluster.Reached{"srv2": {At: now.Add(-time.Hour), Error: "no route"}}
	seen := two() // from srv2, whose copy is the one that waits
	seen.Server, seen.Leads, seen.Ready, seen.Files = "srv2", false, "", map[string]cluster.Files{"settings": {At: now}, "history": {At: now}}
	seen.Reached = map[string]cluster.Reached{"srv1": {At: now, Release: "1.3.0", Own: &cluster.Own{At: now, Vote: cut}}}
	ready := seen
	ready.Ready = "srv2"
	begins := seen
	begins.Reached = map[string]cluster.Reached{"srv1": {At: now, Own: &cluster.Own{At: now, Vote: seen.Vote}}}
	const byItself = "It leads again by itself once the vote answers it. Until then nothing trades, unless another server is made to lead."
	for name, one := range map[string]struct {
		state         cluster.State
		then, trouble string
	}{
		"on itself":             {own, byItself, "srv1, which led, does not trade now: the vote does not answer it. The bucket does not answer"},
		"from srv2":             {seen, byItself, "srv1, which led, does not trade now: the vote does not answer it. The bucket does not answer"},
		"from srv2, once ready": {ready, "srv2 takes the lead by itself, unless srv1 has it again first.", "srv1, which led, does not trade now: the vote does not answer it. The bucket does not answer"},
		"for some seconds":      {begins, "It takes the lead up again, or gives it to another server: that lasts some seconds.", "srv1, which led, does not trade now"},
	} {
		if j := Judge(one.state, now); j.Title != "srv1 led last, and does not trade now." || j.Then != one.then || j.Trouble != one.trouble || !j.Grave {
			t.Errorf("%s: %+v", name, j)
		}
	}
	late := own
	late.Vote, late.ByOrder = cluster.Vote{By: cluster.ByServers, At: now}, true
	if j := Judge(late, now); j.Trouble != "srv1, which led, does not trade now: it was told to lead by force, which could not be done in time" || !strings.Contains(j.Then, "until it is given again") {
		t.Errorf("%+v", j)
	}
	leads := seen
	leads.Reached = map[string]cluster.Reached{"srv1": {At: now, Release: "1.3.0", Own: &cluster.Own{At: now, Leads: true, Vote: seen.Vote}}}
	if j := Judge(leads, now); !strings.HasPrefix(j.Title, "srv1 leads.") || j.Grave {
		t.Errorf("%+v", j)
	}
	behind := own
	behind.LeftBehind, behind.Leader, behind.Refusal = true, "", "srv2 was made to lead by force."
	if j := Judge(behind, now); j.Title != "srv1 was left behind." || j.Then != behind.Refusal || j.Trouble != "srv1 was left behind, and has to join again" || j.Grave {
		t.Errorf("%+v", j)
	}
}

// agent stands for watacluster.
type agent struct {
	mu     sync.Mutex
	state  cluster.State
	refuse string
	unsure bool // what it refuses may be done all the same
	cuts   bool // it takes an order, and its answer is lost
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
	if a.cuts {
		panic(http.ErrAbortHandler)
	}
	if a.refuse != "" {
		w.WriteHeader(map[bool]int{true: http.StatusGatewayTimeout, false: http.StatusConflict}[a.unsure])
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
	a.set(func(a *agent) { a.refuse, a.asked = "", nil })
	if code, body := ask("POST", at+"/lead", `{"to":"srv1","force":true}`); code != 409 || !strings.Contains(body, "leads already") || a.last() != "" {
		t.Errorf("%d %s", code, body)
	}
	// A server that does not lead can only be made to lead itself, by force: one that waits, and the one that led last.
	for _, one := range []struct{ server, leader, off string }{
		{"srv2", "srv1", "srv1 is off and stays off"}, {"srv1", "srv1", "the other servers are off and stay off"}, {"srv1", "", "the other servers are off and stay off"},
	} {
		a.set(func(a *agent) {
			a.asked, a.state.Server, a.state.Leader, a.state.Leads = nil, one.server, one.leader, false
		})
		if code, body := ask("POST", at+"/lead", `{"to":"`+one.server+`"}`); code != 409 || !strings.Contains(body, "by force") || a.last() != "" {
			t.Errorf("%+v: %d %s", one, code, body)
		}
		if code, body := ask("POST", at+"/lead", `{"to":"`+one.server+`","force":true,"off":"srv3"}`); code != 409 || !strings.Contains(body, "Who leads changed meanwhile") || a.last() != "" {
			t.Errorf("another was said to be off, %+v: %d %s", one, code, body)
		}
		said := map[bool]string{true: one.leader}[one.leader != one.server]
		if code, _ := ask("POST", at+"/lead", `{"to":"`+one.server+`","force":true,"off":"`+said+`"}`); code != 200 || a.last() != `/lead {"on":true}` {
			t.Errorf("%+v: %d %s", one, code, a.last())
		}
		if trail, err := desk.Trail.Read(1); err != nil || trail[0].Text("action") != "have "+one.server+" lead BY FORCE" || trail[0].Text("detail") != "The operator said that "+one.off {
			t.Errorf("%+v: %+v %v", one, trail, err)
		}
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
	if len(said) != 12 {
		t.Errorf("a refusal is written down: %q", said)
	}

	// What may have been done is, though nobody knows: the agent says so, or its answer is lost.
	for how, one := range map[string]struct {
		refuse string
		cuts   bool
		code   int
		said   string
	}{
		"it says so":         {"The change was not written in time: it may still be.", false, 409, "it may still be"},
		"its answer is lost": {"", true, 502, "did not answer"},
	} {
		a.set(func(a *agent) { a.refuse, a.unsure, a.cuts = one.refuse, one.refuse != "", one.cuts })
		if code, body := ask("POST", at+"/remove", `{"name":"srv2"}`); code != one.code || !strings.Contains(body, one.said) {
			t.Errorf("%s: %d %s", how, code, body)
		}
		if trail, err := desk.Trail.Read(1); err != nil || trail[0].Text("detail") != "It held a copy of every credential (whether it was done is not known)" {
			t.Errorf("%s: %+v %v", how, trail, err)
		}
	}
	pages.Agent = Agent{Folder: t.TempDir()}
	if code, body := ask("GET", at, ""); code != 200 || !strings.Contains(body, `"available":false`) {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := ask("POST", at+"/turn-away", ""); code != 502 {
		t.Errorf("%d", code)
	}
	if trail, err := desk.Trail.Read(100); err != nil || len(trail) != 14 {
		t.Errorf("an order that no agent was there to take is written down: %d, %v", len(trail), err)
	}
}

// asOf is a state as it is seen at another moment.
func asOf(at time.Time, s cluster.State) cluster.State {
	r := s.Reached["srv2"]
	r.At = at
	s.Vote.At, s.Reached = at, map[string]cluster.Reached{"srv2": r}
	return s
}

// watched is a watch that keeps what it said in a folder, and what it told.
func watched(t *testing.T, folder string, at *time.Time) (w *Watch, told func() []string) {
	t.Helper()
	var all []string
	w = &Watch{Folder: folder, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return *at },
		Notify: func(_ context.Context, text string) error { all = append(all, text); return nil }}
	return w, func() []string {
		last := all
		all = nil
		return last
	}
}

// A copy that lacks more at each look, a bucket whose error names another port each time: one trouble.
func TestATroubleIsSaidThoughItsWordsChange(t *testing.T) {
	t.Parallel()
	at := now
	w, told := watched(t, t.TempDir(), &at)
	for n := range 12 {
		s := asOf(at, two())
		s.Ready, s.Database.Behind = "", map[string]int64{"srv2": int64(100+n) << 20}
		w.look(t.Context(), s)
		at = at.Add(lookEvery)
	}
	if all := told(); len(all) != 1 || !strings.HasPrefix(all[0], "⚠️ Cluster: No server would take over. srv2: its copy lacks ") {
		t.Errorf("%q", all)
	}
}

// A third server that is off for days is a trouble that was said. That no server would take over any more is another, and worse.
func TestATroubleThatGetsWorseIsSaidAgain(t *testing.T) {
	t.Parallel()
	at := now
	w, told := watched(t, t.TempDir(), &at)
	lasts := func(when string, how func(s *cluster.State), text string) {
		t.Helper()
		for range 5 {
			s := asOf(at, two())
			s.Members = append(s.Members, cluster.Member{Name: "srv3"})
			s.Reached["srv3"] = cluster.Reached{Error: "no route to host"}
			how(&s)
			w.look(t.Context(), s)
			at = at.Add(lookEvery)
		}
		if all := told(); !slices.Equal(all, []string{text}) && (text != "" || len(all) > 0) {
			t.Errorf("%s: %q", when, all)
		}
	}
	off := func(*cluster.State) {}
	lacks := func(s *cluster.State) { s.Ready, s.Database.Behind = "", map[string]int64{"srv2": 5 << 20} }
	silent := func(s *cluster.State) { lacks(s); s.Vote.Error, s.Vote.At = "It is off.", at.Add(-time.Minute) }
	const third = "srv3, which holds a copy, does not answer."
	lasts("the third is off", off, "⚠️ Cluster: "+third)
	lasts("it goes on", off, "")
	lasts("the second fails", lacks, "⚠️ Cluster: No server would take over. srv2: its copy lacks 5 MB.")
	lasts("so does the vote", silent, "⚠️ Cluster: The vote has not answered for a while: It is off. Nobody can take over until it does.")
	lasts("which is back", lacks, "⚠️ Cluster: srv1 leads. No server would take over. srv2: its copy lacks 5 MB.")
	lasts("as is the second", off, "⚠️ Cluster: srv1 leads. srv2 is ready to take over. "+third)
	lasts("it fails again", lacks, "⚠️ Cluster: No server would take over. srv2: its copy lacks 5 MB.")
	lasts("all are back", func(s *cluster.State) { s.Reached["srv3"] = s.Reached["srv2"] }, "✅ Cluster: srv1 leads. srv2 is ready to take over.")

	// One that is back for ten seconds in each minute is said once.
	for n := range 24 {
		s := asOf(at, two())
		if n%6 != 5 {
			s.Ready, s.Database.Behind = "", map[string]int64{"srv2": 5 << 20}
		}
		w.look(t.Context(), s)
		at = at.Add(lookEvery)
	}
	if all := told(); len(all) != 1 {
		t.Errorf("a server that comes and goes: %q", all)
	}
}

func TestASecondClusterIsNoSilentOne(t *testing.T) {
	t.Parallel()
	folder, at := t.TempDir(), now
	w, told := watched(t, folder, &at)
	first := two()
	first.Term, first.Hold = 7, true
	w.look(t.Context(), first)
	at = at.Add(time.Minute)
	w.look(t.Context(), first)
	if all := told(); len(all) != 1 {
		t.Fatalf("%q", all)
	}
	// It left that one, and another was set up on it. An agent that has just begun knows of none yet.
	w, told = watched(t, folder, &at)
	for range 2 {
		w.look(t.Context(), cluster.State{Server: "srv1"})
		at = at.Add(lookEvery)
	}
	if all := told(); len(all) != 0 {
		t.Errorf("a trouble that was said already: %q", all)
	}
	second := asOf(at, two())
	second.Term, second.History = 1, []cluster.Change{{At: at, Term: 1, To: "srv1", How: cluster.Created}}
	w.look(t.Context(), second)
	second.Term, second.History = 2, append(second.History, cluster.Change{At: at, Term: 2, From: "srv1", To: "srv2", How: cluster.Took})
	w.look(t.Context(), second)
	if all := told(); len(all) != 2 || !strings.Contains(all[0], "set up at") || !strings.Contains(all[1], "srv2 took the lead") {
		t.Errorf("%q", all)
	}
}

// The folder is made by whoever writes in it first. While nothing can be, what was said is not said again, nor the pages told.
func TestWhatWasSaidIsKeptWhereNobodyMadeTheFolder(t *testing.T) {
	t.Parallel()
	console, at := t.TempDir(), now
	folder := filepath.Join(console, "cluster")
	w, _ := watched(t, folder, &at)
	w.look(t.Context(), two())
	if _, err := os.Stat(filepath.Join(folder, saidFile)); err != nil {
		t.Error(err)
	}
	w, told := watched(t, filepath.Join(folder, saidFile, "no folder"), &at)
	published := 0
	w.Publish = func(string, *pyjson.Object) { published++ }
	held := two()
	held.Hold = true
	var reads sync.WaitGroup
	for range 12 {
		reads.Go(func() { w.was() }) // the health, at any time
		w.look(t.Context(), held)
		at = at.Add(lookEvery)
	}
	reads.Wait()
	if all := told(); len(all) != 1 || published != 2 { // the term, then the trouble
		t.Errorf("said %d times, %d events", len(all), published)
	}
}

func TestALeadByForceIsSaidWithWhoHasToStayOff(t *testing.T) {
	t.Parallel()
	for from, wanted := range map[string]string{
		"srv1": "⚠️ Cluster: srv2 was made to lead by force at 20:00:00 UTC. srv1 has to stay off, or come back as a copy.",
		"":     "⚠️ Cluster: srv2 was made to lead by force at 20:00:00 UTC. The other servers have to stay off, or join again.",
	} {
		if said := happened(cluster.Change{At: now, From: from, To: "srv2", How: cluster.Forced}); said != wanted {
			t.Errorf("%q", said)
		}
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
	look(asOf(at, s))
	at = at.Add(10 * time.Second)
	look(asOf(at, s))
	expect("over for ten seconds")
	at = at.Add(20 * time.Second)
	look(asOf(at, s))
	expect("it is over", "✅ Cluster: srv1 leads. srv2 is ready to take over.")

	a.set(func(a *agent) { a.state = asOf(at, held) })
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
