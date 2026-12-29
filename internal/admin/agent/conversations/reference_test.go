package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/uploads"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

type transport func(*http.Request) (*http.Response, error)

func (a transport) RoundTrip(request *http.Request) (*http.Response, error) { return a(request) }

// names are the conversations' ids, drawn at random, named in the order they were made.
type names []string

func (w *world) said(text string) string {
	for number, id := range w.files {
		text = strings.ReplaceAll(text, id, "file-"+strconv.Itoa(number))
	}
	return withoutItsWords(w.names.said(text))
}

// withoutItsWords is what the agent sends or keeps, its system prompt left out: those words go on, and what the agent does is
// asked whatever they are.
func withoutItsWords(said string) string {
	tools := fakeTools{}.Definitions()
	prompt := string(pyjson.MustMarshal(loop.PromptFor(tools), pyjson.Style{Compact: true, Unicode: true}))
	return strings.NewReplacer(prompt, `"<prompt>"`, loop.DigestOf(tools), "<digest>").Replace(said)
}

func (n names) said(text string) string {
	for number, id := range n {
		text = strings.ReplaceAll(text, id, "conversation-"+strconv.Itoa(number))
	}
	return text
}

func (n names) at(value any) string {
	if at, is := pyjson.Whole(value); is && int(at) < len(n) {
		return n[at]
	}
	return "20200101-000000-000000"
}

// world is what stands around the agent in a life.
type world struct {
	names     names
	files     []string // the ids of the files staged
	now       float64
	bodies    []string
	published []string
	asked     []string
	replies   []*pyjson.Object
	answers   []*pyjson.Object
}

func (w *world) answer(request *http.Request) (*http.Response, error) {
	respond := func(status int, kind, body string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Request: request,
			Header: http.Header{"Content-Type": {kind}, "X-Should-Retry": {"false"}},
			Body:   io.NopCloser(strings.NewReader(body))}, nil
	}
	if request.Method == http.MethodGet {
		model := request.URL.Path[strings.LastIndexByte(request.URL.Path, '/')+1:]
		if strings.HasSuffix(model, "haiku-5-5") {
			return respond(404, "application/json", `{"type":"error","error":{"type":"not_found_error","message":"no"}}`)
		}
		return respond(200, "application/json", fmt.Sprintf(`{"id":%q,"type":"model","display_name":%q,`+
			`"created_at":"2026-01-01T00:00:00Z","max_input_tokens":400000,"max_tokens":64000,"capabilities":{"effort":`+
			`{"supported":true,"low":{"supported":true},"high":{"supported":true},"max":{"supported":false}},`+
			`"image_input":{"supported":%t},"pdf_input":{"supported":true}}}`, model, "D "+model,
			!strings.Contains(model, "fable")))
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	said := request.Header.Get("anthropic-beta") + " " + w.said(string(body))
	sum := sha256.Sum256([]byte(said))
	w.bodies = append(w.bodies, hex.EncodeToString(sum[:])[:24])
	if strings.HasSuffix(request.URL.Path, "count_tokens") {
		return respond(200, "application/json", fmt.Sprintf(`{"input_tokens":%d}`, len([]rune(said))/7))
	}
	reply := w.replies[0]
	if len(w.replies) > 1 {
		w.replies = w.replies[1:]
	}
	status, _ := pyjson.Whole(reply.Get("status"))
	kind := "text/event-stream"
	if status != 200 {
		kind = "application/json"
	}
	return respond(int(status), kind, reply.Text("body"))
}

var toolNames = []string{"read_one", "read_two", "read_three", "read_four", "write_one", "backtest_start",
	"backtest_derive", "memory_save", "luxalgo_call"}

var offered = []string{"ops_trading_now", "ops_health", "ops_changes", "rule_list", "rule_live_check", "market_days",
	"luxalgo_known"}

type fakeTools struct{ w *world } //nolint:unused // read by the conversion to its session

func (fakeTools) Definitions() []*pyjson.Object {
	var tools []*pyjson.Object
	for _, name := range toolNames {
		tools = append(tools, pyjson.Obj("name", name, "description", name+": "+name+" é <",
			"input_schema", pyjson.Obj("type", "object", "properties", pyjson.Obj("a", pyjson.Obj("type", "string"),
				"n", pyjson.Obj("type", "number", "minimum", 0.5)))))
	}
	return tools
}
func (fakeTools) IsRead(name string) bool { return strings.HasPrefix(name, "read_") }
func (fakeTools) HasLuxAlgo() bool        { return true }
func (f fakeTools) Session(context.Context, string, bool, bool) (loop.Session, error) {
	return fakeSession(f), nil
}

type fakeSession struct{ w *world }

func (fakeSession) Close() error            { return nil }
func (fakeSession) Offers(name string) bool { return slices.Contains(offered, name) }

func luxalgoAnswer(tool, slug string) string {
	said := func(value *pyjson.Object) string {
		return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
	}
	if tool == "library_get_indicator" {
		times := 3
		if slug == "long" {
			times = 3000
		}
		return said(pyjson.Obj("slug", slug, "name", "SM é", "author", "A", "family", "f", "date_displayed", nil, "url", "u",
			"concepts", []any{"c"}, "body_markdown", strings.Repeat("wé ", times)))
	}
	return said(pyjson.Obj("available", true, "complete", slug != "long", "source",
		"//@version=6\n// © LuxAlgo\n// CC BY-NC-SA 4.0\nplot(close)\n", "chart_url", "v"))
}

type keyError struct{}

func (keyError) Error() string      { return "'x'" }
func (keyError) PythonName() string { return "KeyError" }

func (s fakeSession) Call(_ context.Context, name string, arguments any, request int, progress func(string),
	_ func() bool) (*loop.Answer, error) {
	given, _ := arguments.(*pyjson.Object)
	if given == nil || !given.Has("k") {
		said := string(pyjson.MustMarshal(arguments, pyjson.Style{Unicode: true}))
		s.w.asked = append(s.w.asked, fmt.Sprintf("%s %s %d", name, said, request))
		if name == "luxalgo_call" {
			slug := given.In("arguments").Text("slug")
			return &loop.Answer{Text: luxalgoAnswer(given.Text("tool"), slug), IsError: slug == "cut"}, nil
		}
		return &loop.Answer{Text: "<" + name + " " + said + ">", IsError: name == "ops_health"}, nil
	}
	k, _ := pyjson.Whole(given.Get("k"))
	made := s.w.answers[int(k)%len(s.w.answers)]
	if strings.HasPrefix(name, "read_") {
		// Reads run together: what each takes says in which order they end.
		time.Sleep(time.Duration(25*(4+((4-k)%5+5)%5)) * time.Millisecond)
	}
	if made.Has("raises") {
		return nil, keyError{}
	}
	if made.Has("waiting") && progress != nil {
		progress(made.Text("waiting"))
	}
	object := func(key string) *pyjson.Object {
		value, _ := made.Get(key).(*pyjson.Object)
		return value
	}
	answer := &loop.Answer{Text: made.Text("text"), IsError: made.Get("is_error") == true, Proposal: object("proposal"),
		Script: object("script"), Experiment: made.Text("experiment"), Rule: object("rule"), TaskDone: object("task_done"),
		Question: object("question"), Memory: object("memory"), Chart: object("chart"), Verdict: object("verdict")}
	for _, run := range made.List("runs") {
		answer.Runs = append(answer.Runs, run.(string))
	}
	return answer, nil
}

func object(text string) *pyjson.Object {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err)
	}
	return value.(*pyjson.Object)
}

type fakeBacktests struct{}

func (fakeBacktests) Get(id string) (*pyjson.Object, error) {
	switch id {
	case "r1":
		return pyjson.Obj("id", "r1", "name", "Stops at 7 é"), nil
	case "r2":
		return pyjson.Obj("id", "r2", "name", nil), nil
	}
	return nil, refuse.NotFoundf("No run %s", id)
}

func (fakeBacktests) Days(id string) ([]*pyjson.Object, error) {
	if id != "r1" {
		return nil, refuse.NotPossiblef("no results")
	}
	return []*pyjson.Object{pyjson.Obj("day", "2026-11-30"), pyjson.Obj("day", "2026-12-01")}, nil
}

func (fakeBacktests) Paper(bool) *pyjson.Object {
	return object(`{"live": {"days": [{"day": "2026-12-01", "run_id": "d1", "state": "done", "day_percent": 1.25, ` +
		`"trades": 3}, {"day": "2026-11-30", "state": "no_entry"}], "reference": {"run_id": "r1", "name": "ref é"}}}`)
}

type fakeScripts struct{}

func (fakeScripts) Script(id string) (pine.Script, error) {
	if id != "s1" {
		return pine.Script{}, refuse.NotFoundf("No script %s", id)
	}
	return pine.Script{ID: "s1", Name: "Kernel", Version: 3}, nil
}

func (fakeScripts) Source(_ string, version int) (string, error) {
	if version == 1 {
		return "//@version=6\na\nb\nc\n", nil
	}
	return "//@version=6\nplot(close)\n", nil
}

type noProposals struct{ Proposals }

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func (w *world) agent(t *testing.T, root string) *Agent {
	t.Helper()
	settings, err := admin.SettingsFrom(object(`{"enabled": true, "max_running": 1, "max_task_usd": 20.0, ` +
		`"max_task_backtests": 6, "max_task_hours": 12, "max_backtests": 3, "max_tool_calls": 8, "keep_days": 30}`))
	if err != nil {
		t.Fatal(err)
	}
	key := func(context.Context) (string, error) { return "test-key", nil }
	provider, err := claude.New(key, func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	provider.Through(transport(w.answer))
	clock := func() float64 { return w.now }
	journal := map[string]string{"2026-12-01": `{"rows": [{"signal_uuid": "u1", "action": "short"}, ` +
		`{"signal_uuid": "u2", "action": null}]}`}
	agent := New(Config{
		Settings: settings, Store: store.New(root, discard),
		Uploads:  uploads.New(filepath.Join(root, "uploads"), clock, new(logging.Secrets).Redact),
		Provider: provider, Tools: fakeTools{w}, Proposals: noProposals{}, Backtests: fakeBacktests{},
		Scripts: fakeScripts{}, Verdicts: verdicts.New(root), Key: key,
		Position: func(_ context.Context, id string) (*pyjson.Object, error) {
			switch id {
			case "p1":
				return pyjson.Obj("action", "long", "instrument_name", "Turbo L"), nil
			case "p2":
				return &pyjson.Object{}, nil
			}
			return nil, nil
		},
		Journal: func(_ context.Context, day pytime.Date) ([]*pyjson.Object, error) {
			if rows, is := journal[day.String()]; is {
				return object(rows).Objects("rows"), nil
			}
			return nil, nil
		},
		Brief: func(_ context.Context, meta *pyjson.Object) (string, error) {
			by, is := meta.In("task").Get("by").(string)
			if !is {
				by = "None"
			}
			return "BRIEF of " + by, nil
		},
		Redact: new(logging.Secrets).Redact,
		Rule: func(id string) (pine.Rule, error) {
			if id != "k1" {
				return pine.Rule{}, pine.ErrNotFound
			}
			return pine.Rule{ID: "k1", Name: "The breakout é"}, nil
		},
		LuxAlgo: func(_ context.Context, slug string) (*pyjson.Object, error) {
			switch slug {
			case "down":
				return nil, errors.New("no answer")
			case "gone":
				return nil, nil
			case "smart-money":
				return pyjson.Obj("name", "SM é"), nil
			}
			return pyjson.Obj("name", nil), nil
		},
		Publish: func(kind string, data *pyjson.Object) {
			w.published = append(w.published, w.said(kind+" "+string(pyjson.MustMarshal(data, pyjson.Style{Unicode: true}))))
		},
		Now: func() time.Time { return time.Unix(int64(w.now), 0).UTC() }, Log: discard, LoopLog: discard,
	})
	agent.started.Store(true)
	agent.refreshing = true // the Models API is asked when a step says so
	return agent
}

func (w *world) did(t *testing.T, agent **Agent, root string, step *pyjson.Object) (gave any, err error) {
	ctx := context.Background()
	a := *agent
	const by = "203.0.113.7"
	which := func() string { return w.names.at(step.Get("conversation")) }
	text := func(key string) string { value, _ := step.Get(key).(string); return value }
	subject, _ := step.Get("subject").(*pyjson.Object)
	attached := func() []*pyjson.Object {
		var made []*pyjson.Object
		for _, entry := range step.Objects("attach") {
			if entry.Get("kind") == "file" {
				entry = entry.Clone()
				at, _ := pyjson.Whole(entry.Get("id"))
				id := "f0000000000"
				if int(at) < len(w.files) {
					id = w.files[at]
				}
				entry.Set("id", id)
			}
			made = append(made, entry)
		}
		return made
	}
	switch step.Text("op") {
	case "stage":
		at, _ := pyjson.Whole(step.Get("file"))
		name, data := staged[at][0], staged[at][1]
		said, err := a.Uploads.Stage(name, latin(data))
		if err == nil {
			w.files = append(w.files, said.Text("id"))
		}
		return said, err
	case "debrief":
		return a.Create(ctx, Ask{Subject: pyjson.Obj("kind", "day", "id", text("day")), Prompt: "Debrief it", By: "debrief",
			Debrief: pyjson.Obj("day", text("day"), "max_usd", 0.5)})
	case "job":
		return a.Create(ctx, Ask{Subject: pyjson.Obj("kind", "briefing", "id", text("day")), Prompt: "Brief it",
			By: text("kind"), Job: pyjson.Obj("kind", text("kind"), "day", text("day"), "max_usd", step.Get("max_usd"),
				"backtests", step.Get("backtests"), "read_only", step.Get("read_only"), "title", "Job é "+text("day"))})
	case "prune":
		a.prune()
		return nil, nil
	case "work":
		w.replies, w.answers = step.Objects("replies"), step.Objects("answers")
		one, more := a.next(ctx)
		if !more {
			t.Fatal("nothing queued")
		}
		a.workOn(ctx, one)
		return nil, nil
	case "create":
		return a.Create(ctx, Ask{Subject: subject, Prompt: text("prompt"), By: by, Model: text("model"),
			Effort: text("effort"), Attach: attached()})
	case "task":
		budget, _ := step.Get("budget").(*pyjson.Object)
		return a.CreateTask(ctx, Task{Goal: text("prompt"), By: by, Subject: subject, Budget: budget, Model: text("model"),
			Effort: text("effort"), Attach: attached()})
	case "ask":
		return a.Ask(ctx, which(), Again{Prompt: text("prompt"), By: by, Model: text("model"), Effort: text("effort"),
			Attach: attached()})
	case "answer":
		return a.AnswerQuestion(which(), text("prompt"), by)
	case "retry":
		return a.Retry(which())
	case "stop":
		return a.Stop(which())
	case "stop_task":
		return a.StopTask(which(), by)
	case "expire":
		ids, err := a.ExpireQuestions()
		return w.ids(ids), err
	case "rename":
		return a.Rename(which(), text("title"))
	case "remove":
		return nil, a.Remove(which())
	case "feedback":
		request, _ := pyjson.Whole(step.Get("request"))
		return nil, a.Feedback(which(), int(request), step.Get("value"))
	case "pause":
		return a.SetPause(step.Get("paused") == true, by)
	case "claude_new":
		follows := ""
		if step.Get("follows") != nil {
			follows = w.names.at(step.Get("follows"))
		}
		return a.NewClaudeTask(ctx, ClaudeNew{Goal: text("goal"), Backtests: step.Get("backtests"),
			Hours: step.Get("hours"), Via: "desk é", Dollars: step.Get("usd"), Follows: follows})
	case "claude_take":
		return a.ClaudeTake(which(), "desk")
	case "claude_note":
		return a.ClaudeNote(which(), text("text"), "desk")
	case "claude_room":
		backtests := 0
		if step.Get("backtest") == true {
			backtests = 1
		}
		return a.ClaudeRoom(which(), backtests)
	case "claude_ran":
		return a.ClaudeRan(which(), text("run"), text("tool"), "desk")
	case "claude_done":
		return a.ClaudeDone(which(), Done{Conclusion: text("conclusion"), NextSteps: text("next_steps"),
			RunsKept: step.List("runs_kept"), NextHypotheses: step.Get("hypotheses"), Via: "desk"})
	case "claude_expire":
		ids, err := a.ExpireClaudeTasks()
		return w.ids(ids), err
	case "claude_read":
		offset, _ := pyjson.Whole(step.Get("offset"))
		return a.ClaudeTask(ctx, which(), text("part"), int(offset))
	case "hand":
		return a.HandToAgent(ctx, which(), step.Get("usd"), by, "", "")
	case "restart":
		if step.Get("running") == true && len(a.queue) > 0 {
			if _, err := a.Store.UpdateMeta(a.queue[0].id, pyjson.Obj("status", "running")); err != nil {
				return nil, err
			}
		}
		*agent = w.agent(t, root)
		return nil, (*agent).recover(ctx)
	case "read":
		return a.Conversation(ctx, which())
	case "list":
		items, err := a.List(text("subject"))
		if err != nil {
			return nil, err
		}
		claude, err := a.ClaudeTasks(0)
		return pyjson.Obj("items", anys(items), "claude", claude), err
	case "state":
		said, err := a.State()
		if err != nil {
			return nil, err
		}
		waiting, err := a.WaitingQuestions(ctx)
		return said.Set("waiting", anys(waiting)), err
	case "context":
		var model *string
		if given, is := step.Get("model").(string); is {
			model = &given
		}
		return a.Context(ctx, which(), model)
	case "models":
		a.RefreshModels(ctx)
		return nil, nil
	}
	items, err := a.Artefacts()
	return anys(items), err
}

func (w *world) ids(ids []string) []any {
	made := []any{}
	for _, id := range ids {
		made = append(made, id)
	}
	return made
}

var took = regexp.MustCompile(`"seconds":[0-9.]+`)

var staged = [][2]string{{"notes é.txt", "a line\nkey sk-ant-REDACTED\n"},
	{"day.png", "\u0089PNG\r\n\u001a\nxxxx"}, {"sheet.pdf", "%PDF-1.7\n"}, {"program.bin", "\x00\x01"},
	{"s.pine", "//@version=6\n"}, {"empty.txt", ""}}

// latin is a text as Python encodes it in latin-1, what that cannot hold as "?".
func latin(text string) []byte {
	var made []byte
	for _, r := range text {
		if r > 0xff {
			r = '?'
		}
		made = append(made, byte(r))
	}
	return made
}

// runes are bytes read as latin-1: a file of any bytes, as a JSON can carry it.
func runes(data []byte) []rune {
	made := make([]rune, len(data))
	for i, b := range data {
		made[i] = rune(b)
	}
	return made
}

type life struct {
	Life string `json:"life"`
}

func lines(given []string) string { return strings.Join(given, "\n") }

func said(given []any) []string {
	var made []string
	for _, one := range given {
		made = append(made, one.(string))
	}
	return made
}

func play(t *testing.T, q life) error {
	played := object(q.Life)
	root := t.TempDir()
	w := &world{}
	agent := w.agent(t, root)
	for number, step := range played.Objects("steps") {
		w.now, _ = pyjson.Number(step.Get("at"))
		gave, err := w.did(t, &agent, root, step)
		op := step.Text("op")
		differs := func(what, got, want string) error {
			return fmt.Errorf("step %d (%s): %s\n  Go:     %s\n  Python: %s", number, op, what, got, want)
		}
		if refused := step.List("refused"); refused != nil {
			want := texts(refused)
			kind := ""
			var refusal *refuse.Error
			switch {
			case err == nil:
				return differs("refused", "not refused", want[0]+": "+want[1])
			case errors.Is(err, store.ErrUnknown):
				kind = "unknown"
			case errors.As(err, &refusal):
				kind = map[refuse.Kind]string{refuse.Invalid: "InvalidRequest", refuse.NotPossible: "NotPossible"}[refusal.Kind]
			}
			if kind != want[0] || kind != "unknown" && w.said(err.Error()) != want[1] {
				return differs("refusal", kind+": "+fmt.Sprint(err), want[0]+": "+want[1])
			}
		} else {
			if err != nil {
				return differs("refused", err.Error(), step.Text("gave"))
			}
			if made, is := gave.(*pyjson.Object); is && made != nil && (op == "create" || op == "task" || op == "claude_new" || op == "debrief" || op == "job") {
				id := made.Text("id")
				if id == "" {
					id = made.In("task").Text("id")
				}
				if id != "" && !slices.Contains(w.names, id) {
					w.names = append(w.names, id)
				}
			}
			if op != "work" && op != "restart" && op != "models" {
				got := w.said(string(pyjson.MustMarshal(gave, pyjson.Style{Unicode: true})))
				if got != step.Text("gave") {
					return differs("gave", got, step.Text("gave"))
				}
			}
		}
		for _, one := range []struct {
			what string
			got  []string
		}{{"published", w.published}, {"tools", w.asked}, {"bodies", w.bodies}} {
			got := w.said(lines(one.got))
			if want := lines(said(step.List(one.what))); got != want {
				return differs(one.what, got, want)
			}
		}
		w.published, w.asked, w.bodies = nil, nil, nil
		if queued, _ := pyjson.Whole(step.Get("queued")); int(queued) != len(agent.queue) {
			return differs("queued", strconv.Itoa(len(agent.queue)), strconv.Itoa(int(queued)))
		}
	}
	got := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		name, _ := filepath.Rel(root, path)
		// How long a tool took is the clock's, which Python's answers were made without.
		if strings.HasSuffix(name, ".bin") {
			data = []byte(string(runes(data)))
		}
		got[w.said(name)] = took.ReplaceAllString(w.said(string(data)), `"seconds":0.0`)
		return err
	})
	if err != nil {
		return err
	}
	want := played.In("files")
	for name, content := range want.All() {
		if got[name] != content {
			at, text := 0, content.(string)
			for at < len(text) && at < len(got[name]) && text[at] == got[name][at] {
				at++
			}
			near := max(at-200, 0)
			return fmt.Errorf("file %s differs at %d of %d/%d\n  Go:     %q\n  Python: %q", name, at, len(got[name]), len(text),
				got[name][near:min(at+200, len(got[name]))], text[near:min(at+200, len(text))])
		}
	}
	if len(got) != want.Len() {
		return fmt.Errorf("files: Go has %d, Python %d", len(got), want.Len())
	}
	return nil
}

func TestLives(t *testing.T) {
	reference.Each(t, "lives", func(q life) error { return play(t, q) })
}
