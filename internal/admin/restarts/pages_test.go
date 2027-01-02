package restarts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

var silent = slog.New(slog.DiscardHandler)

// carded is an AI agent whose cards are these, by their ids, and what became of them.
type carded struct {
	cards   map[string]*proposed.Action
	settled []string
}

func (c *carded) PendingAction(conversation, id, kind string) (*proposed.Action, error) {
	if found := c.cards[id]; found != nil && kind == proposed.Restart {
		return found, nil
	}
	return nil, web.Refuse(http.StatusNotFound, "No proposal "+conversation+"/"+id)
}

func (c *carded) SettleAction(action *proposed.Action, by string, answer any) error {
	c.settled = append(c.settled, fmt.Sprintf("%s by %s: %s", action.ID, by, pyjson.MustMarshal(answer, pyjson.Style{})))
	return nil
}

// pageOf is a console's, over a control service made up and a situation that a test may change.
type pageOf struct {
	*Pages
	server    *web.Server
	agent     *carded
	asked     *[]string // of the control service
	situation deploy.Situation
	wrong     error
	deploying bool
}

func paged(t *testing.T, answer func(r *http.Request) (int, string)) *pageOf {
	t.Helper()
	control, asked := controlled(t, answer)
	refusal := func(err error) *web.Refusal {
		if refuse.Is(err, refuse.Invalid) {
			return web.Refuse(http.StatusUnprocessableEntity, err.Error())
		}
		return nil
	}
	p := &pageOf{server: web.NewServer(silent, refusal), agent: &carded{cards: map[string]*proposed.Action{}}, asked: asked, situation: deploy.Situation{PositionsOpen: new(int)}}
	situation := func(context.Context) (*deploy.Situation, error) {
		if p.wrong != nil {
			return nil, p.wrong
		}
		return new(p.situation), nil
	}
	publish := func(string, *pyjson.Object) {}
	p.Pages = &Pages{
		Desk:     &operator.Desk{Proxies: operator.NewProxies(nil, silent), Trail: &operator.Trail{Path: filepath.Join(t.TempDir(), "audit.jsonl"), Log: silent}, Log: silent},
		Proposed: &proposed.Actions{Agent: p.agent, Log: silent}, Control: control,
		Plans:     &Plans{Control: control, Work: calm("telegram"), Situation: situation, Publish: publish, Log: silent},
		Situation: situation, Saves: func() Saves { return Saves{} }, Deploying: func() bool { return p.deploying }, ActionsOn: true, Started: began,
	}
	t.Cleanup(p.Plans.Close)
	p.Routes(operator.Doors{Open: p.server.Group, SignedIn: p.server.Group, Acting: p.server.Group, Editing: p.server.Group})
	return p
}

func (p *pageOf) ask(method, path, body string) string {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	p.server.ServeHTTP(w, r)
	said := fmt.Sprint(w.Code, " ", w.Body.String())
	if plan := p.Plans.Latest(); plan != nil {
		said = strings.ReplaceAll(said, plan.Text("started_at"), "<now>")
	}
	return said
}

func (p *pageOf) expect(t *testing.T, path, body, want string) {
	t.Helper()
	if got := p.ask(http.MethodPost, path, body); got != want {
		t.Errorf("%s %s is answered\n%s, not\n%s", path, body, got, want)
	}
}

func refusing(status int, body string) func(*http.Request) (int, string) {
	return func(*http.Request) (int, string) { return status, body }
}

func TestWhatRefusesARestartAndInWhatOrder(t *testing.T) {
	p := paged(t, refusing(500, `{"detail": "Docker is gone"}`))
	const all = "/api/system/services/restart"
	p.situation.MarketOpen, p.deploying = true, true
	p.expect(t, "/api/system/services/postgres/restart", `{}`, `404 {"detail":"postgres is not one of WATA's services"}`)
	p.expect(t, all, `{"services": ["trader", "postgres"], "proposal": "x"}`, `422 {"detail":"Not WATA services: postgres"}`)
	p.expect(t, all, `{"services": ["trader"], "proposal": "x"}`, `422 {"detail":"A proposal is named <conversation>/<proposal>"}`)
	token := p.Control.token
	p.Control.token = "/nonexistent"
	p.expect(t, all, `{"services": ["trader"]}`, `503 {"detail":"`+noControl+`"}`)
	p.Control.token = token
	p.expect(t, all, `{"services": ["trader"], "force": true}`, `409 {"detail":"A deploy is applying a release: wait for it to end"}`)
	p.deploying = false
	p.expect(t, all, `{"services": ["trader", "telegram", "ta_engine"]}`, `409 {"detail":"Held back: Trader: the market is open by WATA's hours. Restart anyway to go ahead all the same: that is recorded"}`)
	p.wrong = errors.New("the configuration is a list")
	if got := p.ask(http.MethodPost, all, `{"services": ["trader"], "force": true}`); !strings.HasPrefix(got, "500 ") {
		t.Errorf("guards that cannot be read let a forced restart by: %s", got)
	}
	if len(*p.asked) > 0 || p.Plans.Busy() {
		t.Errorf("the control service was asked %v all the same", *p.asked)
	}
}

func TestAProposalOfTheAgentsRestartsWhatItNames(t *testing.T) {
	const card = "20261224-100000-abcdef/p"
	p := paged(t, refusing(500, `{"detail": "Docker is gone"}`))
	for id, services := range map[string][]any{"00000001": {pyjson.Obj("id", "telegram"), pyjson.Obj("id", "scheduler")}, "00000002": {pyjson.Obj("id", "telegram")}} {
		p.agent.cards["p"+id] = &proposed.Action{ID: "p" + id, Title: "The bot's worker is stuck", Parts: pyjson.Obj("services", services)}
	}
	const all = "/api/system/services/restart"
	p.expect(t, all, `{"services": ["telegram"], "proposal": "`+card+`00000001"}`, `422 {"detail":"The proposal restarts other services"}`)
	p.expect(t, all, `{"services": ["telegram", "scheduler"], "proposal": "`+card+`00000002"}`, `422 {"detail":"The proposal restarts other services"}`)
	p.expect(t, all, `{"services": ["telegram"], "proposal": "`+card+`00000003"}`, `404 {"detail":"No proposal 20261224-100000-abcdef/p00000003"}`)
	p.situation.SchedulerJobNear = "the daily report at 22:00 (Europe/Paris)"
	p.expect(t, all, `{"services": ["telegram", "scheduler"], "proposal": "`+card+`00000001"}`,
		`409 {"detail":"Held back: Scheduler: the daily report at 22:00 (Europe/Paris) is within 2 minutes. Restart anyway to go ahead all the same: that is recorded"}`)
	if len(p.agent.settled) > 0 {
		t.Fatalf("settled by a restart that was refused: %v", p.agent.settled)
	}
	p.expect(t, "/api/system/services/telegram/restart", `{"proposal": "`+card+`00000002"}`, "202 "+
		`{"plan":{"services":["telegram"],"forced":false,"by":"192.0.2.1","started_at":"<now>","steps":[{"service":"telegram","state":"waiting","detail":null}],"done":false,"names":{"telegram":"Telegram"}}}`)
	p.Plans.ending.Wait()
	if want := `p00000002 by 192.0.2.1: {"services": ["telegram"]}`; len(p.agent.settled) != 1 || p.agent.settled[0] != want {
		t.Errorf("settled %q, not %q", p.agent.settled, want)
	}
	trail, err := p.Desk.Trail.Read(5)
	if err != nil || len(trail) != 1 || trail[0].Get("action") != "restart Telegram" || trail[0].Get("detail") != `Proposed by the AI agent: "The bot's worker is stuck"` {
		t.Errorf("the trail says %s, %v", pyjson.MustMarshal(trail, pyjson.Style{}), err)
	}
}

func TestTheTopBarSaysWhatNeedsARestart(t *testing.T) {
	status, body := 200, `{"services": [
		{"service": "telegram", "running": true, "started_at": "2026-10-24T07:59:59Z"}, {"service": "trader", "running": true, "started_at": "2026-10-24T07:59:59Z"},
		{"service": "web_server", "running": true, "started_at": "2026-10-24T08:00:01Z"}, {"service": "scheduler", "running": false, "started_at": "2026-10-24T07:59:59Z"},
		{"service": "someone_elses", "running": true, "started_at": "2026-10-24T07:59:59Z"}]}`
	p := paged(t, func(*http.Request) (int, string) { return status, body })
	saved := began
	p.Saves = func() Saves { return Saves{written: saved} } // by hand, by the file's time alone
	said := func(want string, know bool) {
		t.Helper()
		found, known := p.Needed(t.Context())
		if got := string(pyjson.MustMarshal(found, pyjson.Style{})); got != want || known != know {
			t.Errorf("a restart is needed by %s (%t), not %s (%t)", got, known, want, know)
		}
	}
	said(`[{"id": "telegram", "name": "Telegram"}, {"id": "trader", "name": "Trader"}]`, true)
	saved = began.Add(-time.Hour)
	said("[]", true)
	p.Control.at, status, body = time.Time{}, 500, ""
	said("[]", false)
	p.Control.token = "/nonexistent"
	said("[]", false)
}

// A service reads the configuration once, as it starts: what was saved since is not what it runs with.
func TestWhatAServiceRunsWithIsTheConfigurationItStartedOn(t *testing.T) {
	status, body := 200, `{"services": [
		{"service": "trader", "running": false, "started_at": "2026-10-24T07:59:59Z"}, {"service": "position_monitor", "running": true, "started_at": "2026-10-24T07:59:59Z"}]}`
	p := paged(t, func(*http.Request) (int, string) { return status, body })
	saved := began.Add(time.Hour) // after this console started, and the service too
	p.AsOf = func(moment time.Time) (*pyjson.Object, bool) {
		switch {
		case !moment.Before(saved):
			return pyjson.Obj("version", "saved"), true
		case moment.Before(began.Add(-time.Hour)):
			return nil, false // no longer kept
		}
		return pyjson.Obj("version", "before"), false
	}
	runs := func(service, want string) {
		t.Helper()
		config, known := p.RunsWith(t.Context(), service)
		got := "not known"
		if known {
			got = config.Text("version")
		}
		if got != want {
			t.Errorf("%s runs with %s, not %s", service, got, want)
		}
	}
	runs("position_monitor", "before")
	runs("trader", "saved") // it takes the file as it starts again
	runs("nobody", "not known")
	saved = began.Add(-2 * time.Second)
	runs("position_monitor", "saved")

	// Nobody says when it started: this console's own start stands for it, as long as nothing was saved since.
	p.Control.at, status, body = time.Time{}, 500, ""
	runs("position_monitor", "saved")
	saved = began.Add(time.Hour)
	runs("position_monitor", "not known")
	p.Control.token = "/nonexistent"
	runs("position_monitor", "not known")
	saved = began
	runs("position_monitor", "saved")

	p.Started = began.Add(-2 * time.Hour)
	runs("position_monitor", "not known")
}
