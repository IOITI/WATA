package loop

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
)

// calls is an answer that calls these tools, one after the other.
func calls(stop string, names ...string) *pyjson.Object {
	content := []any{}
	for i, name := range names {
		content = append(content, pyjson.Obj("type", "tool_use", "id", "t"+string(rune('a'+i)), "name", name,
			"input", pyjson.Obj("k", 0)))
	}
	return pyjson.Obj("model", "claude-sonnet-5-5", "content", content, "stop_reason", stop)
}

func transcriptOf(t *testing.T, run *Run) string {
	t.Helper()
	lines, err := run.Store.Read(conversation, store.Messages)
	if err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	for _, line := range lines {
		said.Write(pyjson.MustMarshal(line, pyjson.Style{Compact: true, Unicode: true}))
		said.WriteByte('\n')
	}
	return said.String()
}

func TestARequestIsHeldToItsLimits(t *testing.T) {
	ran := pyjson.Obj("text", "done", "runs", []any{"r1"})
	for name, c := range map[string]struct {
		answers []*pyjson.Object
		set     func(*Run)
		want    Outcome
		asked   int    // how often the API was asked
		notRun  int    // calls answered as not run
		said    string // what one of those is told
	}{
		"its cost, reached to the cent": {
			answers: []*pyjson.Object{calls("tool_use", "write_one")},
			set:     func(r *Run) { r.Settings.Dollars, r.Used.USD = 1, 1 },
			want:    Outcome{Status: Limit, Detail: "Stopped at its cost limit ($1.00)", USD: 1},
		},
		"two answers more once its calls are used, then none": {
			answers: []*pyjson.Object{calls("tool_use", "write_one")},
			set:     func(r *Run) { r.Settings.ToolCalls = 1 },
			want:    Outcome{Status: Limit, Detail: "Stopped at its limits, without an answer"},
			asked:   3, notRun: 2, said: "this request's 1 tool calls are used",
		},
		"the backtests of one answer are counted as they are planned": {
			answers: []*pyjson.Object{calls("tool_use", "backtest_start", "backtest_derive"), calls("end_turn")},
			set:     func(r *Run) { r.Settings.Backtests = 1 },
			want:    Outcome{Status: Done}, asked: 2, notRun: 1, said: "may start no more backtests (1)",
		},
		"calls cut by the length limit count as made": {
			answers: []*pyjson.Object{calls("max_tokens", "write_one")},
			set:     func(r *Run) { r.Settings.ToolCalls = 2 },
			want:    Outcome{Status: Limit, Detail: "Stopped at its limits, without an answer"},
			asked:   4, notRun: 4, said: "reached its length limit in the middle of this call",
		},
	} {
		tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{ran}}
		asked := &counted{answers: answers{said: c.answers}}
		run := aRun(t, asked, tools, &bytes.Buffer{})
		c.set(run)
		outcome, err := run.Do(context.Background())
		outcome.USD = 0
		c.want.USD = 0
		if err != nil || outcome != c.want || asked.times != c.asked {
			t.Errorf("%s: %+v after %d answers, %v", name, outcome, asked.times, err)
		}
		said := transcriptOf(t, run)
		if found := strings.Count(said, "Not run:"); found != c.notRun || !strings.Contains(said, c.said) {
			t.Errorf("%s: %d calls not run:\n%s", name, found, said)
		}
	}
}

// Once four fifths of a limit are used, the agent is told what it used, once, after the calls it asked for.
func TestARequestNearItsLimitsIsToldOnce(t *testing.T) {
	const once = "This request has used "
	for name, c := range map[string]struct {
		calls, backtests int // used before its first answer, which calls one tool more
		dollars          float64
		said             string
	}{
		"under them all":  {calls: 1, backtests: 3, dollars: 0.79},
		"its calls":       {calls: 3, said: "4 of its 5 tool calls: answer now"},
		"its backtests":   {backtests: 4, said: "4 of its 5 backtests: answer now"},
		"its cost":        {dollars: 0.8, said: "$0.80 of its $1.00: answer now"},
		"all three of it": {calls: 3, backtests: 5, dollars: 0.904, said: "4 of its 5 tool calls and 5 of its 5 backtests and $0.90 of its $1.00: answer now"},
	} {
		tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{pyjson.Obj("text", "done")}}
		asked := &counted{answers: answers{said: []*pyjson.Object{calls("tool_use", "write_one"), calls("tool_use", "write_one"), calls("end_turn")}}}
		run := aRun(t, asked, tools, &bytes.Buffer{})
		run.Settings.ToolCalls, run.Settings.Backtests, run.Settings.Dollars = 5, 5, 1
		run.Used.ToolCalls, run.Used.Backtests, run.Used.USD = c.calls, c.backtests, c.dollars
		if outcome, err := run.Do(context.Background()); err != nil || outcome.Status != Done {
			t.Errorf("%s: %+v, %v", name, outcome, err)
		}
		said, times := transcriptOf(t, run), 1
		if c.said == "" {
			times = 0
		}
		if strings.Count(said, once) != times || !strings.Contains(said, once[:len(once)*times]+c.said) {
			t.Errorf("%s: told\n%s", name, said)
		}
	}
}

type counted struct {
	answers
	times int
}

func (c *counted) Stream(ctx context.Context, params *pyjson.Object, told func(*pyjson.Object)) (*pyjson.Object, error) {
	c.times++
	return c.answers.Stream(ctx, params, told)
}

// unread answers nothing that can be read.
type unread struct{ times int }

func (u *unread) Stream(context.Context, *pyjson.Object, func(*pyjson.Object)) (*pyjson.Object, error) {
	u.times++
	return nil, &claude.UnreadableError{Said: "half a call"}
}

func TestAnAnswerThatCannotBeReadIsAskedTwiceMoreAndNoMore(t *testing.T) {
	provider := &unread{}
	outcome, err := aRun(t, provider, &scripted{tools: toolDefinitions(9)}, &bytes.Buffer{}).Do(context.Background())
	if err != nil || outcome.Status != Failed || provider.times != 3 {
		t.Fatal(outcome, err, provider.times)
	}
}

// stopsItself is a toolbox whose write is under way as the console stops.
type stopsItself struct {
	*scripted
	stop  context.CancelFunc
	found error // what the write saw of it
}

func (s *stopsItself) Session(context.Context, string, bool, bool) (Session, error) { return s, nil }

func (s *stopsItself) Call(ctx context.Context, name string, arguments any, request int, progress func(string),
	stopping func() bool) (*Answer, error) {
	s.stop()
	s.found = ctx.Err()
	return s.scripted.Call(ctx, name, arguments, request, progress, stopping)
}

// A run queued must have its trials journaled: a write is let finish, and nothing is begun after it.
func TestAWriteUnderWayAsTheConsoleStopsIsLetFinish(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	tools := &stopsItself{scripted: &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{pyjson.Obj("text", "done")}},
		stop: stop}
	run := aRun(t, &answers{said: []*pyjson.Object{calls("tool_use", "write_one", "write_one")}}, tools.scripted, &bytes.Buffer{})
	run.Tools = tools
	if _, err := run.Do(ctx); err == nil || tools.found != nil {
		t.Fatal("the write saw the stop:", tools.found, "and the request ended with", err)
	}
	events, err := run.Store.Read(conversation, store.Activity)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[any]int{}
	for _, event := range events {
		seen[event.Get("event")]++
	}
	if seen["tool"] != 1 || seen["tool_done"] != 1 || seen["ended"] != 0 {
		t.Error("it kept", seen)
	}
}

func TestACallThatFailedKeepsNoPicture(t *testing.T) {
	tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{
		pyjson.Obj("text", "no bar that day", "is_error", true, "picture", "png")}}
	run := aRun(t, &answers{said: []*pyjson.Object{calls("tool_use", "write_one"), calls("end_turn")}}, tools, &bytes.Buffer{})
	if _, err := run.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	meta, err := run.Store.Meta(conversation)
	if err != nil || len(meta.List("pictures")) != 0 {
		t.Error(meta.List("pictures"), err)
	}
}

// asked keeps what the API was asked, to read what each call sent.
type asked struct {
	answers
	sent []string
}

func (a *asked) Stream(ctx context.Context, params *pyjson.Object, told func(*pyjson.Object)) (*pyjson.Object, error) {
	a.sent = append(a.sent, string(pyjson.MustMarshal(params, pyjson.Style{Compact: true, Unicode: true})))
	return a.answers.Stream(ctx, params, told)
}

// A tool's picture is kept with the conversation, listed for its page, and sent the model again as bytes inside the
// call's result; the transcript holds only its reference.
func TestAToolsPictureIsKeptAndSentTheModelInItsResult(t *testing.T) {
	tools := &scripted{tools: toolDefinitions(9), answers: []*pyjson.Object{
		pyjson.Obj("text", "rows", "picture", "png", "picture_title", "Cross · 14 Oct")}}
	api := &asked{answers: answers{said: []*pyjson.Object{calls("tool_use", "write_one"), calls("end_turn")}}}
	run := aRun(t, api, tools, &bytes.Buffer{})
	run.Request = 1
	if outcome, err := run.Do(context.Background()); err != nil || outcome.Status != Done {
		t.Fatal(outcome, err)
	}
	meta, err := run.Store.Meta(conversation)
	if err != nil {
		t.Fatal(err)
	}
	pictures := meta.Objects("pictures")
	if len(pictures) != 1 {
		t.Fatal(meta.Get("pictures"))
	}
	kept, id := pictures[0], pictures[0].Text("id")
	for key, want := range map[string]any{"type": "image", "media_type": "image/png", "tool": "write_one",
		"title": "Cross · 14 Oct", "size": int64(3), "request": int64(1)} {
		if got := kept.Get(key); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Error(key, got)
		}
	}
	if data, there, err := run.Store.ReadAttachment(conversation, id); err != nil || !there || string(data) != "png" {
		t.Error("not kept", there, err)
	}
	image := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"cG5n"}}`
	if len(api.sent) != 2 || !strings.Contains(api.sent[1], `"text":"rows"},`+image) {
		t.Error("not sent in the result", api.sent)
	}
	if said := transcriptOf(t, run); strings.Contains(said, "cG5n") || !strings.Contains(said, id) {
		t.Error("the transcript holds the reference alone", said)
	}
	events, err := run.Store.Read(conversation, store.Activity)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, event := range events {
		seen = append(seen, event.Text("event"))
	}
	if got := strings.Join(seen, " "); got != "started tool picture tool_done answer ended" {
		t.Error(got)
	}
}

// A page that stopped reading holds nobody up, and is told to read the conversation again.
func TestAPageThatStoppedReadingIsToldToReadAgain(t *testing.T) {
	var hub Hub
	events, stop := hub.Follow("c")
	defer stop()
	for range streamQueue + 1 {
		hub.Send("c", pyjson.Obj("type", "delta"))
	}
	if len(events) != 1 || (<-events).Get("type") != "changed" {
		t.Fatal(len(events))
	}
}

// A page that opens a conversation while its answer is written is given what was written so far, block by block in the
// order they came, and the call being written; nothing once the answer ended.
func TestWhatIsWrittenSoFarIsReadWhileTheAnswerComes(t *testing.T) {
	var p Pending
	if p.Snapshot() != nil {
		t.Error("something before an answer")
	}
	p.begin(2)
	p.add("note", "n1", "Looking", 7)
	p.add("text", "b2", "It ", 3)
	p.add("text", "b1", "Then.", 5)
	if at := p.add("text", "b2", "holds é", 7); at != 3 {
		t.Error("at", at)
	}
	p.call("pine_run")
	p.wrote(4)
	p.wrote(2)
	const want = `{"request":2,"text":{"b2":"It holds é","b1":"Then."},"note":{"n1":"Looking"},"writing":{"tool":"pine_run","chars":6}}`
	if got := string(pyjson.MustMarshal(p.Snapshot(), pyjson.Style{Compact: true, Unicode: true})); got != want {
		t.Error(got)
	}
	p.clear()
	if p.Snapshot() != nil {
		t.Error("kept once ended")
	}
}
