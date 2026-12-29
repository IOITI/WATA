package loop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// answered is a transport that answers from a script: nothing leaves the process.
type answered func(*http.Request) (*http.Response, error)

func (a answered) RoundTrip(request *http.Request) (*http.Response, error) { return a(request) }

var toolNames = []string{"read_one", "read_two", "read_three", "read_four", "write_one", "backtest_start",
	"backtest_derive", "memory_save", "luxalgo_call"}

func toolDefinitions(count int) []*pyjson.Object {
	var tools []*pyjson.Object
	for _, name := range toolNames[:count] {
		tools = append(tools, pyjson.Obj("name", name, "description", name+": "+name+" é <",
			"input_schema", pyjson.Obj("type", "object", "properties", pyjson.Obj("a", pyjson.Obj("type", "string"),
				"n", pyjson.Obj("type", "number", "minimum", 0.5)))))
	}
	return tools
}

type scripted struct {
	tools   []*pyjson.Object
	answers []*pyjson.Object

	lock    sync.Mutex
	stopped bool
}

func (s *scripted) Definitions() []*pyjson.Object { return s.tools }
func (s *scripted) IsRead(name string) bool       { return strings.HasPrefix(name, "read_") }
func (s *scripted) Session(context.Context, string, bool, bool) (Session, error) {
	return s, nil
}
func (s *scripted) Close() error { return nil }

func (s *scripted) stopping() bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.stopped
}

type keyError struct{}

func (keyError) Error() string      { return "'x'" }
func (keyError) PythonName() string { return "KeyError" }

func (s *scripted) Call(_ context.Context, name string, arguments any, _ int, progress func(string),
	_ func() bool) (*Answer, error) {
	said, _ := arguments.(*pyjson.Object)
	k, _ := pyjson.Whole(said.Get("k"))
	given := s.answers[int(k)%len(s.answers)]
	if given.Has("stop") {
		s.lock.Lock()
		s.stopped = true
		s.lock.Unlock()
	}
	if s.IsRead(name) {
		time.Sleep(time.Duration(25*(4+((4-k)%5+5)%5)) * time.Millisecond)
	}
	if given.Has("raises") {
		return nil, keyError{}
	}
	if given.Has("waiting") {
		progress(given.Text("waiting"))
	}
	object := func(key string) *pyjson.Object {
		value, _ := given.Get(key).(*pyjson.Object)
		return value
	}
	answer := &Answer{Text: given.Text("text"), IsError: given.Get("is_error") == true, Proposal: object("proposal"),
		Script: object("script"), Experiment: given.Text("experiment"), Rule: object("rule"), TaskDone: object("task_done"),
		Question: object("question"), Memory: object("memory"), Chart: object("chart"), Verdict: object("verdict"),
		PictureTitle: given.Get("picture_title")}
	if runs, is := given.Get("runs").([]any); is {
		for _, run := range runs {
			answer.Runs = append(answer.Runs, run.(string))
		}
	}
	if given.Has("picture") {
		answer.Picture = []byte(given.Text("picture"))
	}
	return answer, nil
}

type playedConversation struct {
	Script    string   `json:"script"`
	Bodies    []string `json:"bodies"`
	Published []string `json:"published"`
	Outcomes  [][]any  `json:"outcomes"`
	Messages  string   `json:"messages"`
	Activity  string   `json:"activity"`
	Meta      string   `json:"meta"`
	Artefacts string   `json:"artefacts"`
	Spend     string   `json:"spend"`
}

var (
	pictureID = regexp.MustCompile(`\bf[0-9a-f]{10}\b`)
	seconds   = regexp.MustCompile(`"seconds":[0-9.]+`)
)

// withoutItsWords is what the agent sends or keeps, its system prompt left out: those words go on, and what the agent does is
// asked whatever they are.
func withoutItsWords(said string, tools []*pyjson.Object) string {
	prompt := string(pyjson.MustMarshal(PromptFor(tools), pyjson.Style{Compact: true, Unicode: true}))
	return strings.NewReplacer(prompt, `"<prompt>"`, DigestOf(tools), "<digest>").Replace(said)
}

// inProcess is a provider whose requests are answered here, by a transport of the test's.
func inProcess(t *testing.T, answers answered) *claude.Provider {
	provider := aProvider(t)
	provider.Through(answers)
	return provider
}

func aProvider(t *testing.T) *claude.Provider {
	provider, err := claude.New(func(context.Context) (string, error) { return "test-key", nil }, func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

// play plays a conversation: led is how its requests reach the answers of its script.
func play(t *testing.T, q playedConversation, led func(*testing.T, answered) *claude.Provider) (got playedConversation) {
	value, err := pyjson.UnmarshalString(q.Script)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	files := store.New(root, log)
	const conversation = "20261224-090000-0a1b2c"
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(files.Create(pyjson.Obj("id", conversation, "title", "é", "status", "running",
		"updated_at", "2026-12-24T09:00:00Z", "usage", &pyjson.Object{})))
	var lock sync.Mutex
	ticks := 1_766_566_800.0
	var dies func() bool
	clock := func() float64 {
		lock.Lock()
		defer lock.Unlock()
		ticks++
		if dies != nil && dies() {
			dies = nil
			panic(errDies)
		}
		return ticks
	}
	publish := func(event *pyjson.Object) {
		lock.Lock()
		defer lock.Unlock()
		got.Published = append(got.Published, string(pyjson.MustMarshal(event, pyjson.Style{Compact: true, Unicode: true})))
	}

	var last []*pyjson.Object
	for index, asked := range value.(*pyjson.Object).Objects("requests") {
		number := func(name string) float64 {
			x, _ := pyjson.Number(asked.Get(name))
			return x
		}
		tools := &scripted{tools: toolDefinitions(int(number("tools"))), answers: asked.Objects("answers")}
		replies := asked.Objects("replies")
		provider := led(t, func(request *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(request.Body)
			if err != nil {
				return nil, err
			}
			said := withoutItsWords(request.Header.Get("anthropic-beta")+" "+string(body), tools.tools)
			sum := sha256.Sum256([]byte(said))
			digest := hex.EncodeToString(sum[:])[:24]
			if n := len(got.Bodies); n < len(q.Bodies) && q.Bodies[n] != digest {
				t.Logf("request %d differs:\n%s", n, said)
			}
			got.Bodies = append(got.Bodies, digest)
			reply := replies[0]
			if len(replies) > 1 {
				replies = replies[1:]
			}
			status, _ := pyjson.Whole(reply.Get("status"))
			kind := "text/event-stream"
			if status != 200 {
				kind = "application/json"
			}
			return &http.Response{StatusCode: int(status), Request: request,
				Header: http.Header{"Content-Type": {kind}, "X-Should-Retry": {"false"}},
				Body:   io.NopCloser(strings.NewReader(reply.Text("body")))}, nil
		})

		asking := asked.Get("opening").(*pyjson.Object)
		var attached []*pyjson.Object
		for _, entry := range asking.Objects("attached") {
			entry = entry.Clone()
			if entry.Get("kind") == "file" {
				if entry.Get("kept") == true {
					must(files.WriteAttachment(conversation, entry.Text("id"), []byte(entry.Text("data"))))
				}
				entry.Delete("kept")
				entry.Delete("data")
			}
			attached = append(attached, entry)
		}
		opened := &Opening{Told: asking.Text("told"), Attached: attached, Prompt: asking.Text("prompt"),
			Limits: prompts.Limits(int(number("max_tool_calls")), int(number("max_backtests")), number("max_request_usd")),
			Shared: func(_ context.Context, _ Session, entry *pyjson.Object, request int) (string, []Picture, error) {
				text := "shared " + entry.Text("label") + " " + string(rune('0'+request))
				if pyjson.Truthy(entry.Get("pictures")) {
					return text, []Picture{{[]byte("PIC-" + entry.Text("id")), "t é", "chart_view"}}, nil
				}
				return text, nil, nil
			}}
		if brief, is := asking.Get("brief").(string); is {
			opened.Brief = func(context.Context) (string, error) { return brief, nil }
		}
		if memory, is := asking.Get("memory").([]any); is {
			opened.Memory = func() (string, any, error) { return memory[0].(string), memory[1], nil }
		}
		_, err = files.UpdateMeta(conversation, pyjson.Obj("request", index))
		must(err)
		settings := admin.Settings{Model: "claude-sonnet-5-5", Effort: "high", ToolCalls: int(number("max_tool_calls")),
			Backtests: int(number("max_backtests")), Dollars: number("max_request_usd")}
		model, _ := asked.Get("model").(string)
		effort, _ := asked.Get("effort").(string)
		run := &Run{Conversation: conversation, Request: index, Store: files, Provider: provider, Tools: tools,
			Settings: settings, Publish: publish, Stopping: tools.stopping, Clock: clock, Log: log, Opening: opened,
			Model: model, Effort: effort}
		if asked.Get("cut") == true {
			// Stopped once its first answer is written, before what follows it.
			messages := filepath.Join(root, "conversations", conversation, "messages.jsonl")
			before, _ := os.ReadFile(messages)
			dies = func() bool {
				now, _ := os.ReadFile(messages)
				added := strings.TrimSuffix(string(now[len(before):]), "\n")
				last := added[strings.LastIndexByte(added, '\n')+1:]
				return strings.Contains(last, `"role":"assistant"`)
			}
		}
		outcome, err, died := doUnless(run)
		dies = nil
		if died {
			run = &Run{Conversation: conversation, Request: index, Store: files, Provider: provider, Tools: tools,
				Settings: settings, Publish: publish, Stopping: tools.stopping, Clock: clock, Log: log,
				Model: model, Effort: effort}
			must(run.Resume())
			outcome, err = run.Do(context.Background())
		}
		must(err)
		got.Outcomes = append(got.Outcomes, []any{outcome.Status, outcome.Detail, outcome.Retry, outcome.USD,
			run.Used.ToolCalls, run.Used.Backtests})
		last = tools.tools
		_, err = files.UpdateMeta(conversation, pyjson.Obj("digest", DigestOf(last)))
		must(err)
	}
	file := func(path ...string) string {
		content, err := os.ReadFile(filepath.Join(append([]string{root}, path...)...))
		if errors.Is(err, os.ErrNotExist) {
			return ""
		}
		must(err)
		return string(content)
	}
	got.Messages = file("conversations", conversation, "messages.jsonl")
	got.Activity = file("conversations", conversation, "activity.jsonl")
	got.Meta = withoutItsWords(file("conversations", conversation, "meta.json"), last)
	got.Artefacts = file("artefacts.jsonl")
	got.Spend = file("spend.jsonl")
	return got
}

var errDies = errors.New("the admin stopped")

// doUnless does the request, unless the admin is stopped in its middle.
func doUnless(run *Run) (outcome Outcome, err error, died bool) {
	defer func() {
		if found := recover(); found != nil {
			if err, is := found.(error); !is || !errors.Is(err, errDies) {
				panic(found)
			}
			died = true
		}
	}()
	outcome, err = run.Do(context.Background())
	return outcome, err, false
}

// compare plays a conversation and says how what it leaves differs from Python's.
func compare(t *testing.T, q playedConversation, led func(*testing.T, answered) *claude.Provider) error {
	got := play(t, q, led)
	names := map[string]string{}
	named := func(text string) string {
		return pictureID.ReplaceAllStringFunc(text, func(found string) string {
			if strings.HasPrefix(found, "f00000") {
				return found
			}
			if names[found] == "" {
				names[found] = "picture" + string(rune('0'+len(names)))
			}
			return names[found]
		})
	}
	zero := func(text string) string { return seconds.ReplaceAllString(text, `"seconds":0`) }
	got.Messages, got.Activity = named(got.Messages), zero(named(got.Activity))
	got.Meta, got.Artefacts = named(got.Meta), named(got.Artefacts)
	for i := range got.Published {
		got.Published[i] = named(got.Published[i])
	}
	q.Activity = zero(q.Activity)
	for _, one := range []struct {
		what      string
		got, want string
	}{
		{"messages", got.Messages, q.Messages}, {"activity", got.Activity, q.Activity}, {"meta", got.Meta, q.Meta},
		{"artefacts", got.Artefacts, q.Artefacts}, {"spend", got.Spend, q.Spend},
		{"published", strings.Join(got.Published, "\n"), strings.Join(q.Published, "\n")},
		{"bodies", strings.Join(got.Bodies, "\n"), strings.Join(q.Bodies, "\n")},
	} {
		if one.got != one.want {
			i := 0
			for i < len(one.got) && i < len(one.want) && one.got[i] == one.want[i] {
				i++
			}
			from := max(0, i-150)
			return fmt.Errorf("%s differs at %d\nGO %q\nPY %q", one.what, i, one.got[from:min(len(one.got), i+200)],
				one.want[from:min(len(one.want), i+200)])
		}
	}
	return nil
}

func TestConversationsArePlayedAsPythonPlaysThem(t *testing.T) {
	reference.Each(t, "conversations", func(q playedConversation) error { return compare(t, q, inProcess) })
}
