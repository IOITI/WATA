package tools

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/proposals"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/admin/toolbox"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

const (
	conversation = "20261012-080000-a1b2c3"
	start        = 1_791_792_000 // 12 Oct 2026, 08:00:00 UTC
)

// world is the stand-ins of one story: each call takes its replies from the step's, and notes what was asked.
type world struct {
	replies *pyjson.Object
	taken   map[string]int
	asked   []any
	clock   float64
}

// take is the next reply of a kind, nil when there is none left.
func (w *world) take(kind string, about ...any) any {
	w.asked = append(w.asked, append([]any{kind}, about...))
	list := w.replies.List(kind)
	if w.taken[kind] >= len(list) {
		return nil
	}
	w.taken[kind]++
	return list[w.taken[kind]-1]
}

func (w *world) object(kind string, about ...any) *pyjson.Object {
	reply, _ := w.take(kind, about...).(*pyjson.Object)
	return reply
}

// value is the value of a reply, or what it raises.
func (w *world) value(kind string, about ...any) (any, error) {
	reply := w.object(kind, about...)
	if reply == nil {
		return &pyjson.Object{}, nil
	}
	if reply.Has("raise") {
		return nil, errors.New(reply.Text("raise"))
	}
	return reply.Get("value"), nil
}

func (w *world) read(kind string, about ...any) (*pyjson.Object, error) {
	value, err := w.value(kind, about...)
	object, _ := value.(*pyjson.Object)
	return object, err
}

func long(reply *pyjson.Object) int {
	count, _ := pyjson.Whole(reply.Get("long"))
	return int(count)
}

func result(reply *pyjson.Object) (Result, error) {
	picture, err := base64.StdEncoding.DecodeString(reply.Text("picture"))
	if !reply.Has("picture") {
		picture = nil
	}
	return Result{Text: reply.Text("text") + strings.Repeat("x", long(reply)), IsError: pyjson.Truthy(reply.Get("error")),
		Picture: picture}, err
}

func (w *world) Call(_ context.Context, _, name string, arguments *pyjson.Object) (Result, error) {
	text, err := written(arguments)
	if err != nil {
		return Result{}, err
	}
	reply := w.object("mcp", name, text)
	if reply == nil {
		return Result{Text: "{}"}, nil
	}
	if seconds, is := pyjson.Number(reply.Get("elapsed")); is {
		w.clock += seconds
	}
	return result(reply)
}

func (w *world) Wait(_ context.Context, caller, _, job string, seconds int) (Result, bool, error) {
	reply := w.object("job", job, caller, seconds)
	if reply == nil {
		return Result{Text: "done"}, false, nil
	}
	if reply.Has("running") {
		return Result{}, true, nil
	}
	answer, err := result(reply)
	return answer, false, err
}

// said is a refusal of a kind, in its words alone.
type saidError struct {
	text string
	kind error
}

func (e saidError) Error() string        { return e.text }
func (e saidError) Is(target error) bool { return target == e.kind }

func refusal(reply *pyjson.Object) error {
	if reply == nil || !reply.Has("refuse") {
		return nil
	}
	refused := reply.List("refuse")
	kind, text := refused[0].(string), refused[1].(string)
	switch kind {
	case "NotFound":
		return refuse.NotFoundf("%s", text)
	case "NotPossible":
		return refuse.NotPossiblef("%s", text)
	}
	return refuse.Invalidf("%s", text)
}

func (w *world) Save(_ string, _ int, name, kind, description, body string, revision any) (*pyjson.Object, string, error) {
	at, err := written(revision)
	if err != nil {
		return nil, "", err
	}
	reply := w.object("save", name, kind, description, body, at)
	return reply.In("entry"), reply.Text("action"), refusal(reply)
}

func (w *world) Forget(_ string, _ int, name string, revision any, why string) (*pyjson.Object, error) {
	at, err := written(revision)
	if err != nil {
		return nil, err
	}
	reply := w.object("forget", name, at, why)
	return reply.In("entry"), refusal(reply)
}

func (w *world) Get(run string) (*pyjson.Object, error) {
	if w.take("run", run) == false {
		return nil, refuse.NotFoundf("No run '%s'", run)
	}
	return &pyjson.Object{}, nil
}

func (w *world) Rule(id string) (pine.Rule, error) {
	if w.take("rule", id) == false {
		return pine.Rule{}, saidError{"No rule '" + id + "'", pine.ErrNotFound}
	}
	return pine.Rule{}, nil
}

func (w *world) Script(id string) (pine.Script, error) {
	reply := w.object("script", id)
	if reply == nil {
		return pine.Script{}, saidError{"No script '" + id + "'", pine.ErrNotFound}
	}
	return pine.Script{ID: id, Name: reply.Text("name")}, nil
}

func (w *world) SetFamily(id string, family any, by string) (*pyjson.Object, error) {
	reply := w.object("family", id, family, by)
	return reply, refusal(reply)
}

func (w *world) SaveHow(id, text string, revision int64, by string) (*pyjson.Object, error) {
	reply := w.object("how", id, text, revision, by)
	return reply, refusal(reply)
}

func (w *world) ops(flags *pyjson.Object) *OpsReads {
	read := func(kind string, flag string) func(context.Context) (*pyjson.Object, error) {
		if !pyjson.Truthy(flags.Get(flag)) {
			return nil
		}
		return func(context.Context) (*pyjson.Object, error) { return w.read(kind) }
	}
	ops := &OpsReads{
		Health:  func(context.Context) (*pyjson.Object, error) { return w.read("health") },
		Trading: read("trading", "trading"), Engine: read("engine", "engine"), Release: read("release", "release"),
	}
	if pyjson.Truthy(flags.Get("logs")) {
		ops.Logs = func(service string, lines int, level, contains string) (*pyjson.Object, error) {
			return w.read("logs", service, lines, level, contains)
		}
	}
	if pyjson.Truthy(flags.Get("changes")) {
		ops.Changes = func(_ context.Context, since, until time.Time) (*pyjson.Object, error) {
			return w.read("changes", pytime.ISO(since), pytime.ISO(until))
		}
	}
	return ops
}

func (w *world) luxalgo(flags *pyjson.Object) *LuxAlgo {
	lux := &LuxAlgo{
		Tools: func(context.Context) (*pyjson.Object, error) { return w.read("tools") },
		Call: func(_ context.Context, tool string, arguments *pyjson.Object) (string, error) {
			text, err := written(arguments)
			if err != nil {
				return "", err
			}
			reply := w.object("call", tool, text)
			if reply.Has("raise") {
				return "", errors.New(reply.Text("raise"))
			}
			return reply.Text("value") + strings.Repeat("é", long(reply)), nil
		},
		Source: func(_ context.Context, slug string) (*pyjson.Object, error) { return w.read("source", slug) },
		Keep: func(_ context.Context, script string, found *pyjson.Object, by string) (*pyjson.Object, error) {
			text, err := written(found)
			if err != nil {
				return nil, err
			}
			return w.read("keep", script, text, by)
		},
		Indicator: func(_ context.Context, slug string) (*pyjson.Object, error) { return w.read("indicator", slug) },
	}
	if pyjson.Truthy(flags.Get("known")) {
		lux.Known = func(_ context.Context, slugs []string) (*pyjson.Object, error) {
			text, err := written(slugs)
			if err != nil {
				return nil, err
			}
			return w.read("known", text)
		}
	}
	return lux
}

// memoryStore is the conversations' store the proposals write to, which holds nothing here.
type memoryStore struct{ proposals *pyjson.Object }

func (m *memoryStore) Proposals(string) (*pyjson.Object, error) {
	if m.proposals == nil {
		return &pyjson.Object{}, nil
	}
	return m.proposals, nil
}
func (m *memoryStore) WriteProposals(_ string, all *pyjson.Object) error {
	m.proposals = all
	return nil
}
func (m *memoryStore) AddArtefact(*pyjson.Object) error            { return nil }
func (m *memoryStore) Append(string, string, *pyjson.Object) error { return nil }

func written(value any) (string, error) {
	text, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	return string(text), err
}

// build makes the tools a story's admin has.
func build(t *testing.T, w *world, flags *pyjson.Object, folder string) (*Tools, *verdicts.Store) {
	listed, err := toolbox.Listed()
	if err != nil {
		t.Fatal(err)
	}
	on := func(flag string) bool { return pyjson.Truthy(flags.Get(flag)) }
	now := func() time.Time { return time.Unix(start, 0).Add(time.Duration(w.clock * float64(time.Second))).UTC() }
	scripts := pine.NewScripts(filepath.Join(folder, "ta"))
	rules := &rulehistory.Store{Rules: pine.NewRules(scripts),
		History: rulehistory.New(scripts.Folder(), slog.New(slog.NewTextHandler(io.Discard, nil)))}
	config := Config{Listed: listed, Research: w, Position: func(_ context.Context, id string) (*pyjson.Object, error) {
		return w.object("position", id).In("position"), nil
	}, Actions: on("actions"), Scripts: w, Redact: (&logging.Secrets{}).Redact, Now: now,
		Proposals: &proposals.Proposals{Store: &memoryStore{}, Scripts: scripts, Rules: rules,
			Now: func() time.Time { return time.Unix(start, 0).UTC() }},
		Hypothesis: func(_ *pyjson.Object, _ pytime.Date) (*pyjson.Object, error) {
			reply := w.object("hypothesis")
			// Not noted as asked: Python checks it with its own queue.
			w.asked = w.asked[:len(w.asked)-1]
			if reply.Has("refuse") {
				return nil, refuse.Invalidf("%s", reply.Text("refuse"))
			}
			return reply.In("value"), nil
		}}
	var kept *verdicts.Store
	if on("verdicts") {
		kept = verdicts.New(folder)
		config.Verdicts = kept
	}
	if on("memory") {
		config.Memory = w
	}
	if on("details") {
		config.Details = w
	}
	if on("backtests") {
		config.Runs = w
	}
	if on("rules") {
		config.Rules = w
	}
	if on("ops") {
		config.Ops = w.ops(flags)
	}
	if on("luxalgo") {
		config.LuxAlgo = w.luxalgo(flags)
	}
	made, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return made, kept
}

var proposalIDs = regexp.MustCompile(`p[0-9a-f]{8}`)

func outcome(answer *loop.Answer) *pyjson.Object {
	object := pyjson.Obj("text", brief(answer.Text), "is_error", answer.IsError)
	set := func(key string, value *pyjson.Object) {
		if value != nil {
			object.Set(key, value)
		}
	}
	if len(answer.Runs) > 0 {
		object.Set("runs", answer.Runs)
	}
	set("proposal", answer.Proposal)
	set("script", answer.Script)
	if answer.Experiment != "" {
		object.Set("experiment", answer.Experiment)
	}
	set("rule", answer.Rule)
	set("task_done", answer.TaskDone)
	set("question", answer.Question)
	set("memory", answer.Memory)
	set("chart", answer.Chart)
	set("verdict", answer.Verdict)
	if answer.PictureTitle != nil {
		object.Set("picture_title", answer.PictureTitle)
	}
	if answer.Picture != nil {
		object.Set("picture", base64.StdEncoding.EncodeToString(answer.Picture))
	}
	return object
}

// brief is a long text by its beginning, its length and its digest.
func brief(text string) string {
	if pytext.Len(text) <= 300 {
		return text
	}
	return fmt.Sprintf("%s…%d…%x", pytext.Head(text, 200), pytext.Len(text), sha256.Sum256([]byte(text)))
}

type sessionCase struct {
	State  json.RawMessage `json:"state"`
	Task   bool            `json:"task"`
	Review bool            `json:"review"`
	Calls  []struct {
		Name      string   `json:"name"`
		Arguments string   `json:"arguments"`
		Replies   string   `json:"replies"`
		Stop      bool     `json:"stop"`
		Want      string   `json:"want"`
		Asked     string   `json:"asked"`
		Progress  []string `json:"progress"`
	} `json:"calls"`
	Verdicts string `json:"verdicts"`
}

func TestSessionsAsPythonRunsThem(t *testing.T) {
	reference.Each(t, "sessions", func(c sessionCase) error {
		state, err := pyjson.Unmarshal(c.State)
		if err != nil {
			return err
		}
		flags := state.(*pyjson.Object)
		w := &world{replies: &pyjson.Object{}}
		folder := t.TempDir()
		made, kept := build(t, w, flags, folder)
		session, err := made.Session(context.Background(), conversation, c.Task, c.Review)
		if err != nil {
			return err
		}
		for i, call := range c.Calls {
			arguments, err := pyjson.UnmarshalString(call.Arguments)
			if err != nil {
				return err
			}
			replies, err := pyjson.UnmarshalString(call.Replies)
			if err != nil {
				return err
			}
			w.replies, _ = replies.(*pyjson.Object)
			w.taken, w.asked = map[string]int{}, []any{}
			progress := []string{}
			answer, err := session.Call(context.Background(), call.Name, arguments, i%3,
				func(line string) { progress = append(progress, line) }, func() bool { return call.Stop })
			want := &pyjson.Object{}
			if err != nil {
				var named interface{ PythonName() string }
				if !errors.As(err, &named) {
					return fmt.Errorf("call %d %s %s: %w", i, call.Name, call.Arguments, err)
				}
				want.Set("raised", named.PythonName())
			} else {
				want = outcome(answer)
			}
			got, err := written(want)
			if err != nil {
				return err
			}
			asked, err := written(w.asked)
			if err != nil {
				return err
			}
			switch {
			case proposalIDs.ReplaceAllString(got, "p#") != call.Want:
				return fmt.Errorf("call %d %s %s\n got %s\nwant %s\nreplies %.600s", i, call.Name, call.Arguments, got,
					call.Want, call.Replies)
			case brief(asked) != call.Asked:
				return fmt.Errorf("call %d %s %s asked\n got %s\nwant %s", i, call.Name, call.Arguments, asked, call.Asked)
			case fmt.Sprintf("%q", progress) != fmt.Sprintf("%q", call.Progress):
				return fmt.Errorf("call %d %s progress\n got %q\nwant %q", i, call.Name, progress, call.Progress)
			}
		}
		all := "{}"
		if kept != nil {
			if all, err = written(kept.All()); err != nil {
				return err
			}
		}
		if all != c.Verdicts {
			return fmt.Errorf("verdicts\n got %s\nwant %s", all, c.Verdicts)
		}
		return nil
	})
}

// A review only reads: its request holds the words of the party under review.
func TestAReviewIsRefusedWhatChangesSomething(t *testing.T) {
	made := &Tools{definitions: []*pyjson.Object{pyjson.Obj("name", "pine_save"), pyjson.Obj("name", "ops_logs")},
		readOnly: map[string]bool{"pine_list": true}}
	review, err := made.Session(t.Context(), conversation, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pine_save", "ops_logs"} {
		answer, err := review.Call(t.Context(), name, &pyjson.Object{}, 0, nil, nil)
		if err != nil || !strings.Contains(fmt.Sprint(*answer), "this review only reads") {
			t.Error(name, answer, err)
		}
	}
	if !made.ReviewsMay("pine_list") || !made.ReviewsMay("set_verdict") {
		t.Error("a review may read and set its verdict")
	}
}

func TestPastARequestsPicturesATableIsAskedAlone(t *testing.T) {
	s := &Session{pictures: MaxPictures}
	answer, err := s.picturesHeld("chart_view", &pyjson.Object{}, func(asked *pyjson.Object) (*loop.Answer, error) {
		if asked.Get("picture") != false {
			t.Error("asked with its picture")
		}
		return &loop.Answer{Text: "rows"}, nil
	})
	if err != nil || !strings.Contains(answer.Text, "No picture") {
		t.Error(answer, err)
	}
}

// What the agent writes of a script is kept and shown: nothing shaped like a secret.
func TestADescriptionHoldsNoSecret(t *testing.T) {
	s := &Session{tools: &Tools{config: Config{Redact: new(logging.Secrets).Redact}}}
	answer, err := s.describe(pyjson.Obj("script_id", "s", "how_it_works", "Authorization: Bearer abcdef0123456789abcdef"))
	if err != nil || !answer.IsError {
		t.Error(answer, err)
	}
}

// What changed is looked at over the hours before its end: the last day unless hours are given, a week at most.
func TestWhatChangedIsLookedAtOverTheHoursBeforeItsEnd(t *testing.T) {
	now := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)
	var asked [][2]time.Time
	s := &Session{tools: &Tools{config: Config{Now: func() time.Time { return now }, Ops: &OpsReads{
		Changes: func(_ context.Context, since, until time.Time) (*pyjson.Object, error) {
			asked = append(asked, [2]time.Time{since, until})
			return &pyjson.Object{}, nil
		}}}}}
	for _, arguments := range []*pyjson.Object{{}, pyjson.Obj("until", "2026-10-29 10:30", "hours", int64(2)), pyjson.Obj("hours", int64(500))} {
		if _, err := s.ops(context.Background(), opsChanges, arguments); err != nil {
			t.Fatal(err)
		}
	}
	ten := time.Date(2026, 10, 29, 10, 30, 0, 0, time.UTC)
	want := [][2]time.Time{{now.Add(-24 * time.Hour), now}, {ten.Add(-2 * time.Hour), ten}, {now.Add(-168 * time.Hour), now}}
	if !slices.Equal(asked, want) {
		t.Error(asked)
	}
}

// What was saved keeps its origin, or says at least that it is LuxAlgo's: its header does.
func TestAScriptTakenFromLuxAlgoSaysWhereItIsFrom(t *testing.T) {
	flags := pyjson.Obj("luxalgo", true)
	const derived = `{"provider": "luxalgo", "derived": true, "licence": "CC BY"}`
	for _, c := range []struct{ saved, keep, origin string }{
		{`{\"saved\": true, \"id\": \"e1\"}`, `{"value": {"provider": "luxalgo", "slug": "squeeze"}}`, `{"provider": "luxalgo", "slug": "squeeze"}`},
		{`{\"saved\": true, \"id\": \"e1\"}`, `{"raise": "no disk"}`, derived},
		{`{\"saved\": true}`, `{"value": {"provider": "luxalgo", "slug": "squeeze"}}`, derived},
	} {
		w := &world{replies: &pyjson.Object{}, taken: map[string]int{}}
		made, _ := build(t, w, flags, t.TempDir())
		session, err := made.Session(t.Context(), conversation, false, false)
		if err != nil {
			t.Fatal(err)
		}
		replies, err := pyjson.UnmarshalString(`{"source": [{"value": {"slug": "squeeze", "name": "Squeeze", "source": "//@version=6", "licence": "CC BY", "owner": null}}],
			"mcp": [{"text": "` + c.saved + `"}], "keep": [` + c.keep + `]}`)
		if err != nil {
			t.Fatal(err)
		}
		w.replies = replies.(*pyjson.Object)
		answer, err := session.Call(t.Context(), "luxalgo_save_script", pyjson.Obj("slug", "squeeze"), 0, func(string) {}, func() bool { return false })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(answer.Text, `"origin": `+c.origin+`}`) {
			t.Errorf("%s, kept with %s: %s", c.saved, c.keep, answer.Text)
		}
	}
}
