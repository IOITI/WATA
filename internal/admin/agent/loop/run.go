package loop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/transcript"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// Answers of the API that could not be read whole (a tool call's input cut in the middle), asked again.
	maxUnreadable = 2
	// Reads run at once, as the MCP endpoint lets a token make four calls at once.
	parallelReads = 4
	// Calls of the API after a limit was reached, for the answer: then the request stops whatever it does.
	callsAfterLimit = 2
	// The share of a limit at which the model is asked to answer.
	near = 0.8
)

// How a request ends.
const (
	Done     = "done"
	Stopped  = "stopped"
	Failed   = "failed"
	Declined = "declined"
	Limit    = "limit"
	Cut      = "cut"
)

// Used is what a request used so far.
type Used struct {
	ToolCalls, Backtests int
	USD                  float64
	CallsAfterLimit      int
	Warned               bool
	// Tokens are its answers', by kind (input, output, cache_read, cache_write), for the conversation's totals.
	Tokens map[string]int64
}

// Outcome is how a request ended. Detail is empty when there is nothing to say.
type Outcome struct {
	Status, Detail string
	Retry          bool
	USD            float64
}

// Picture is one a shared thing comes with.
type Picture struct {
	PNG   []byte
	Title any
	Tool  string
}

// Opening is a request not yet sent.
type Opening struct {
	// Memory is what the request is told of the memory, empty for nothing, and the last change it saw, which is kept for
	// the next request. Nil without a memory.
	Memory func() (said string, seen any, err error)
	// Brief is a research task's, at its first request; nil otherwise.
	Brief func(ctx context.Context) (string, error)
	Told  string // what Claude did on a task that is over, or empty
	// Attached is what was shared with the request: subjects, and files (kind "file").
	Attached []*pyjson.Object
	// Shared is one subject as the tools read it, with the pictures it comes with.
	Shared func(ctx context.Context, session Session, entry *pyjson.Object, request int) (string, []Picture, error)
	// Prompt is the operator's words, Limits the note of the request's limits.
	Prompt, Limits string
}

// Provider answers a request: claude.Provider.
type Provider interface {
	Stream(ctx context.Context, params *pyjson.Object, said func(*pyjson.Object)) (*pyjson.Object, error)
}

// Run is what one request needs. It is worked on by one goroutine, the caller of Do.
type Run struct {
	Conversation string
	Request      int
	Store        *store.Store
	Provider     Provider
	Tools        Tools
	Settings     admin.Settings
	// Publish tells the pages following the conversation; Stopping says whether the operator stopped the request. Both
	// are called from several goroutines.
	Publish  func(event *pyjson.Object)
	Stopping func() bool
	// Room is why the request may not start, now that its turn has come (the month's budget), empty when it may; nil when
	// nothing keeps it.
	Room  func() (why string, err error)
	Clock func() float64 // seconds since 1970
	Log   *slog.Logger   // of src.admin.agent.loop
	// Pending is told what the answer under way writes; nil when nothing reads it.
	Pending *Pending
	Opening *Opening // nil for a request already sent
	// Model and Effort are those it was asked with; empty, the settings'.
	Model, Effort string
	Task          bool // a research task's: it may say the task is done
	ReadOnly      bool // a review that only reads

	// Used is what it used, read once Do returned.
	Used Used

	lock  sync.Mutex // around what reads running at once share
	files map[string]held
}

type held struct {
	data  []byte
	there bool
}

func (r *Run) publish(keysAndValues ...any) { r.Publish(pyjson.Obj(keysAndValues...)) }

func (r *Run) stamp() string { return store.Stamp(r.Clock()) }

// line is {at, ...keys} followed by the members of data.
func line(data *pyjson.Object, keysAndValues ...any) *pyjson.Object {
	made := pyjson.Obj(keysAndValues...)
	for key, value := range data.All() {
		made.Set(key, value)
	}
	return made
}

func (r *Run) activity(event string, data *pyjson.Object) error {
	err := r.Store.Append(r.Conversation, store.Activity,
		line(data, "at", r.stamp(), "event", event, "request", r.Request))
	if err != nil {
		return err
	}
	r.publish("type", "changed")
	return nil
}

func (r *Run) message(role string, content any, keysAndValues ...any) error {
	return r.Store.Append(r.Conversation, store.Messages, line(pyjson.Obj(keysAndValues...),
		"at", r.stamp(), "request", r.Request, "role", role, "content", content))
}

func (r *Run) ended(status, detail string, retry bool) (Outcome, error) {
	r.Pending.clear()
	err := r.activity("ended", pyjson.Obj("status", status, "detail", pyjson.TextOrNull(detail), "cost_usd", pynum.Round(r.Used.USD, 6)))
	return Outcome{status, detail, retry, r.Used.USD}, err
}

// unstarted ends a request that is not taken up. One that a restart had cut may have left tool calls without their results:
// they are given, or the API would refuse whatever is asked next in the conversation.
func (r *Run) unstarted(status, detail string, retry bool) (Outcome, error) {
	lines, err := r.Store.Read(r.Conversation, store.Messages)
	if err != nil {
		return Outcome{}, err
	}
	if len(lines) > 0 && lines[len(lines)-1].Get("role") == "assistant" {
		var results []*pyjson.Object
		for _, call := range transcript.Runnable(transcript.Blocks(lines[len(lines)-1].Get("content"))) {
			results = append(results, result(call.Get("id"), "Not run: the request was not taken up again after a restart of the admin", true))
		}
		if len(results) > 0 {
			if err := r.message("user", listed(results)); err != nil {
				return Outcome{}, err
			}
		}
	}
	return r.ended(status, detail, retry)
}

// Resume reads back what a request interrupted by a restart had used: its steps and its spending.
func (r *Run) Resume() error {
	events, err := r.Store.Read(r.Conversation, store.Activity)
	if err != nil {
		return err
	}
	for _, event := range events {
		if n, ok := pyjson.Whole(event.Get("request")); !ok || n != int64(r.Request) {
			continue
		}
		switch event.Get("event") {
		case "tool":
			r.Used.ToolCalls++
		case "run":
			r.Used.Backtests++
		}
	}
	lines, err := r.Store.Read(r.Conversation, store.Messages)
	if err != nil {
		return err
	}
	for _, one := range lines {
		if n, ok := pyjson.Whole(one.Get("request")); ok && n == int64(r.Request) && one.Get("role") == "assistant" {
			usd, _ := pyjson.Number(one.Get("usd"))
			r.Used.USD = float64(r.Used.USD + usd)
		}
	}
	return nil
}

// Do runs the request to its end. An error is the store's, or ctx's: the request is then left as it was, to be gone on
// with.
func (r *Run) Do(ctx context.Context) (outcome Outcome, err error) {
	if r.Pending == nil {
		r.Pending = &Pending{}
	}
	r.files = map[string]held{}
	name, effort := r.Model, r.Effort
	if name == "" {
		name = r.Settings.Model
	}
	if effort == "" {
		effort = r.Settings.Effort
	}
	model, known := claude.ModelOf(name)
	if !known {
		return Outcome{}, fmt.Errorf("no model %s", pytext.Repr(name))
	}
	meta, err := r.Store.Meta(r.Conversation)
	if err != nil {
		return Outcome{}, err
	}
	tools := r.Tools.Definitions()
	dropBlock := meta.Get("digest") != nil && meta.Get("digest") != DigestOf(tools)
	if r.Stopping() {
		return r.unstarted(Stopped, "Stopped by the operator before it started", false)
	}
	if r.Room != nil {
		why, err := r.Room()
		if err != nil {
			return Outcome{}, err
		}
		if why != "" && r.Task {
			// A research task ends there, as it does between two of its requests.
			return r.unstarted(Limit, why, false)
		}
		if why != "" {
			return r.unstarted(Failed, why, true)
		}
	}
	if err := r.activity("started", pyjson.Obj("model", model.ID, "effort", effort)); err != nil {
		return Outcome{}, err
	}
	session, err := r.Tools.Session(ctx, r.Conversation, r.Task, r.ReadOnly)
	if err != nil {
		return Outcome{}, err
	}
	defer func() {
		if closing := session.Close(); closing != nil && err == nil {
			err = closing
		}
	}()
	if r.Opening != nil {
		if err := r.open(ctx, session); err != nil {
			return Outcome{}, err
		}
	}
	// A request cut by a restart after an answer: its tools' results are given first, or, answered, it ends (the API
	// takes no conversation that ends with its own answer).
	lines, err := r.Store.Read(r.Conversation, store.Messages)
	if err != nil {
		return Outcome{}, err
	}
	if len(lines) > 0 && lines[len(lines)-1].Get("role") == "assistant" {
		last := lines[len(lines)-1]
		content := transcript.Blocks(last.Get("content"))
		calls := transcript.Runnable(content)
		if len(calls) == 0 {
			if err := r.activity("answer", pyjson.Obj("text", transcript.AnswerText(content), "model", last.Get("model"),
				"stop_reason", last.Get("stop_reason"))); err != nil {
				return Outcome{}, err
			}
			return r.ended(Done, "", false)
		}
		if err := r.runTools(ctx, session, calls, true, false); err != nil {
			return Outcome{}, err
		}
	}
	most := r.Settings.Dollars
	for {
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		if r.Stopping() {
			return r.ended(Stopped, "Stopped by the operator", false)
		}
		if r.Used.USD >= most {
			return r.ended(Limit, "Stopped at its cost limit ($"+pynum.Fixed(most, 2)+")", false)
		}
		if r.Used.ToolCalls >= r.Settings.ToolCalls {
			r.Used.CallsAfterLimit++
			if r.Used.CallsAfterLimit > callsAfterLimit {
				return r.ended(Limit, "Stopped at its limits, without an answer", false)
			}
		}
		answer, failed := r.answer(ctx, model, effort, tools, dropBlock)
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		if failed != nil {
			sentence, retry := claude.FailureOf(failed)
			if !errors.Is(failed, claude.ErrNoKey) {
				r.Log.Warn(fmt.Sprintf("AI agent %s: the request failed: %s", r.Conversation, claude.Repr(failed)))
			}
			return r.ended(Failed, sentence, retry)
		}
		content, stop := transcript.Blocks(answer.Get("content")), answer.Get("stop_reason")
		for _, note := range transcript.Notes(content) {
			if err := r.activity("note", pyjson.Obj("text", note)); err != nil {
				return Outcome{}, err
			}
		}
		calls := transcript.Runnable(content)
		switch stop {
		case "refusal":
			details, _ := answer.Get("stop_details").(*pyjson.Object)
			said := ""
			if category := details.Get("category"); pyjson.Truthy(category) {
				said = " (" + pytext.Str(category) + ")"
			}
			return r.ended(Declined, "Claude's safeguards declined the request"+said, false)
		case "model_context_window_exceeded":
			return r.ended(Failed, "The conversation is too long for the model: start a new one", false)
		case "pause_turn":
			continue
		}
		text := transcript.AnswerText(content)
		if len(calls) == 0 {
			if err := r.activity("answer", pyjson.Obj("text", text, "model", answer.Get("model"), "stop_reason", stop)); err != nil {
				return Outcome{}, err
			}
			if stop == "max_tokens" {
				return r.ended(Cut, "The answer reached its length limit", false)
			}
			return r.ended(Done, "", false)
		}
		if text != "" {
			if err := r.activity("note", pyjson.Obj("text", text)); err != nil {
				return Outcome{}, err
			}
		}
		if err := r.runTools(ctx, session, calls, false, stop == "max_tokens"); err != nil {
			return Outcome{}, err
		}
		if err := r.nearLimits(); err != nil {
			return Outcome{}, err
		}
	}
}

func textBlock(text string) *pyjson.Object { return pyjson.Obj("type", "text", "text", text) }

// open sends the request as the API is sent it: the memory's list (a conversation's first) or what changed in it since,
// a research task's brief at its first request, what Claude did on a task that is over, what was attached to it (each
// thing as one subject is shared, then the files, named first), the prompt, its limits.
func (r *Run) open(ctx context.Context, session Session) error {
	opening := r.Opening
	content := []any{}
	var seen any
	if opening.Memory != nil {
		said, last, err := opening.Memory()
		if err != nil {
			return err
		}
		seen = last
		if said != "" {
			content = append(content, textBlock(said))
		}
	}
	if opening.Brief != nil {
		brief, err := opening.Brief(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// A task starts without it rather than not at all.
			r.Log.Warn(fmt.Sprintf("AI agent %s: the research brief could not be read: %s", r.Conversation, err))
		} else if brief != "" {
			content = append(content, textBlock(brief))
		}
	}
	if opening.Told != "" {
		content = append(content, textBlock(opening.Told))
	}
	var files []*pyjson.Object
	for _, entry := range opening.Attached {
		if entry.Get("kind") == "file" {
			files = append(files, entry)
			continue
		}
		text, pictures, err := opening.Shared(ctx, session, entry, r.Request)
		// A read the stop cut says it was not made: kept, the request would be taken up with that in its opening.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		content = append(content, textBlock(text))
		for _, picture := range pictures {
			block, err := r.keepPicture(picture.PNG, picture.Title, picture.Tool, nil)
			if err != nil {
				return err
			}
			content = append(content, block)
		}
	}
	if len(files) > 0 {
		content = append(content, textBlock(prompts.Files(files)))
		for _, entry := range files {
			content = append(content, transcript.FileBlock(entry))
		}
	}
	content = append(content, textBlock(opening.Prompt))
	if err := r.message("user", content); err != nil {
		return err
	}
	if err := r.message("system", opening.Limits); err != nil {
		return err
	}
	if seen != nil {
		// The next request is told what changed after this one.
		if _, err := r.Store.UpdateMeta(r.Conversation, pyjson.Obj("memory_seq", seen)); err != nil {
			return err
		}
	}
	return nil
}

// keepPicture keeps a tool's picture as a file of the conversation (under pictures of its meta), its activity naming the
// call it came with (nil: the request's opening), and gives the block the transcript keeps of it.
func (r *Run) keepPicture(png []byte, title any, tool string, call any) (*pyjson.Object, error) {
	var random [5]byte
	_, _ = rand.Read(random[:]) // never fails
	id := "f" + hex.EncodeToString(random[:])
	if err := r.Store.WriteAttachment(r.Conversation, id, png); err != nil {
		return nil, err
	}
	entry := pyjson.Obj("id", id, "name", tool+"-"+id+".png", "type", "image", "media_type", "image/png",
		"size", len(png), "title", title, "tool", tool, "request", r.Request)
	meta, err := r.Store.Meta(r.Conversation)
	if err != nil {
		return nil, err
	}
	pictures := meta.List("pictures")
	if _, err := r.Store.UpdateMeta(r.Conversation, pyjson.Obj("pictures", append(pictures, entry))); err != nil {
		return nil, err
	}
	r.files[id] = held{png, true}
	if err := r.activity("picture", pyjson.Obj("id", call, "file", id, "title", title, "size", len(png), "tool", tool)); err != nil {
		return nil, err
	}
	return transcript.FileBlock(entry), nil
}

// file is a file attached to the conversation, read once a request.
func (r *Run) file(id string) ([]byte, bool, error) {
	kept, read := r.files[id]
	if !read {
		data, there, err := r.Store.ReadAttachment(r.Conversation, id)
		if err != nil {
			return nil, false, err
		}
		kept = held{data, there}
		r.files[id] = kept
	}
	return kept.data, kept.there, nil
}

func (r *Run) nearLimits() error {
	if r.Used.Warned {
		return nil
	}
	settings := r.Settings
	var said []string
	if float64(r.Used.ToolCalls) >= near*float64(settings.ToolCalls) {
		said = append(said, fmt.Sprintf("%d of its %d tool calls", r.Used.ToolCalls, settings.ToolCalls))
	}
	if settings.Backtests != 0 && float64(r.Used.Backtests) >= near*float64(settings.Backtests) {
		said = append(said, fmt.Sprintf("%d of its %d backtests", r.Used.Backtests, settings.Backtests))
	}
	if r.Used.USD >= near*settings.Dollars {
		said = append(said, "$"+pynum.Fixed(r.Used.USD, 2)+" of its $"+pynum.Fixed(settings.Dollars, 2))
	}
	if len(said) == 0 {
		return nil
	}
	r.Used.Warned = true
	return r.message("system", prompts.WrapUp(strings.Join(said, " and ")))
}

// streamed tells the pages what the answer under way writes.
func (r *Run) streamed(event *pyjson.Object) {
	switch kind := event.Get("kind"); kind {
	case "block":
		if event.Get("type") == "tool_use" {
			r.Pending.call(event.Get("name"))
			r.publish("type", "writing", "request", r.Request, "tool", event.Get("name"), "chars", 0)
		}
	case "text", "thinking":
		part := "text"
		if kind == "thinking" {
			part = "note"
		}
		index, _ := pyjson.Whole(event.Get("index"))
		block, piece := strconv.FormatInt(index, 10), event.Text("text")
		offset := r.Pending.add(part, block, piece, pytext.Len(piece))
		r.publish("type", "delta", "request", r.Request, "part", part, "block", block, "offset", offset, "text", piece)
	case "input":
		length, _ := pyjson.Whole(event.Get("length"))
		if tool, chars, writing := r.Pending.wrote(int(length)); writing {
			r.publish("type", "writing", "request", r.Request, "tool", tool, "chars", chars)
		}
	}
}

// answer is one answer of the API, streamed and kept; a tool call it could not read whole is asked again. Whatever
// fails in it, the store too, ends the request as failed.
func (r *Run) answer(ctx context.Context, model claude.Model, effort string, tools []*pyjson.Object,
	dropBlock bool) (message *pyjson.Object, failed error) {
	lines, err := r.Store.Read(r.Conversation, store.Messages)
	if err != nil {
		return nil, err
	}
	messages, err := transcript.APIMessages(lines, r.file)
	if err != nil {
		return nil, err
	}
	params := RequestParams(model, effort, tools, messages, dropBlock)
	for attempt := 0; ; attempt++ {
		r.Pending.begin(r.Request)
		message, failed = r.Provider.Stream(ctx, params, r.streamed)
		if failed == nil {
			break
		}
		// A tool call's input streamed as it came could not be read: no block to answer.
		if _, unreadable := errors.AsType[*claude.UnreadableError](failed); !unreadable || attempt == maxUnreadable {
			return nil, failed
		}
	}
	usage, _ := message.Get("usage").(*pyjson.Object)
	of := message.Text("model")
	if of == "" {
		of = model.ID
	}
	usd := claude.CostOf(usage, of)
	r.Used.USD = float64(r.Used.USD + usd)
	if r.Used.Tokens == nil {
		r.Used.Tokens = map[string]int64{}
	}
	for _, kind := range [][2]string{{"input", "input_tokens"}, {"output", "output_tokens"},
		{"cache_read", "cache_read_input_tokens"}, {"cache_write", "cache_creation_input_tokens"}} {
		count, _ := pyjson.Whole(usage.Get(kind[1]))
		r.Used.Tokens[kind[0]] += count
	}
	// What context editing cleared, and the notes the model could not read: the context window's view says them.
	content := message.Get("content")
	if !pyjson.Truthy(content) {
		content = []any{}
	}
	if err := r.message("assistant", content, "model", message.Get("model"), "stop_reason", message.Get("stop_reason"),
		"usage", message.Get("usage"), "usd", pynum.Round(usd, 6), "context_management", message.Get("context_management"),
		"input_transformations", message.Get("input_transformations")); err != nil {
		return nil, err
	}
	if err := r.Store.AddSpend(pyjson.Obj("at", r.stamp(), "conversation", r.Conversation, "request", r.Request,
		"model", message.Get("model"), "usd", pynum.Round(usd, 6))); err != nil {
		return nil, err
	}
	// The size of the conversation as this answer left it: the pages show it without counting it again.
	if _, err := r.Store.UpdateMeta(r.Conversation,
		pyjson.Obj("context", transcript.CallSize(usage, message.Get("model"), r.stamp()))); err != nil {
		return nil, err
	}
	r.Pending.clear()
	return message, nil
}

func result(id any, content any, isError bool) *pyjson.Object {
	made := pyjson.Obj("type", "tool_result", "tool_use_id", id, "content", content)
	if isError {
		made.Set("is_error", true)
	}
	return made
}

// runTools answers each call, in one user message: reads at once, the others in their order.
func (r *Run) runTools(ctx context.Context, session Session, calls []*pyjson.Object, interrupted, cut bool) error {
	results := make([]*pyjson.Object, len(calls))
	var reads, others []int
	// The calls of one answer are held to the limits as they are planned, before any of them runs.
	planned, starts := 0, 0
	for i, call := range calls {
		tool := call.Text("name")
		asks := BacktestsOf(tool, call.Get("input"))
		if refusal := r.refusal(tool, interrupted, cut, planned, starts, asks); refusal != "" {
			if cut || interrupted {
				// Calls made, though not run: an answer cut again and again ends at the request's limit.
				r.Used.ToolCalls++
			}
			results[i] = result(call.Get("id"), refusal, true)
			continue
		}
		planned++
		starts += asks
		if r.Tools.IsRead(tool) {
			reads = append(reads, i)
		} else {
			others = append(others, i)
		}
	}
	var group sync.WaitGroup
	failures := make([]error, len(calls))
	gate := make(chan struct{}, parallelReads)
	for _, i := range reads {
		gate <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		// Begun here, so that the calls are noted in their order.
		started, err := r.begin(calls[i])
		if err != nil {
			failures[i] = err
			break
		}
		group.Go(func() {
			defer func() { <-gate }()
			failures[i] = fault.Try(func() (err error) { results[i], err = r.finish(ctx, session, calls[i], started); return err })
		})
	}
	group.Wait()
	if err := errors.Join(append(failures, ctx.Err())...); err != nil {
		return err
	}
	for _, i := range others {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if r.Stopping() {
			results[i] = pyjson.Obj("type", "tool_result", "tool_use_id", calls[i].Get("id"), "is_error", true,
				"content", "Not run: the operator stopped the request")
			continue
		}
		started, err := r.begin(calls[i])
		if err != nil {
			return err
		}
		// A write is let finish whatever happens meanwhile: a run queued must have its trials journaled.
		if results[i], err = r.finish(context.WithoutCancel(ctx), session, calls[i], started); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return r.message("user", listed(results))
}

func (r *Run) refusal(tool string, interrupted, cut bool, planned, starts, asks int) string {
	settings := r.Settings
	switch {
	case cut:
		return "Not run: your answer reached its length limit in the middle of this call: make it again, shorter"
	case interrupted && !r.Tools.IsRead(tool):
		return "Interrupted by a restart of the admin: check whether it was done (backtest_list, pine_list, " +
			"exp_get, memory_read) before doing it again"
	case r.Stopping():
		return "Not run: the operator stopped the request"
	case r.Used.ToolCalls+planned >= settings.ToolCalls:
		return fmt.Sprintf("Not run: this request's %d tool calls are used: answer with what you have", settings.ToolCalls)
	case asks > 0 && r.Used.Backtests+starts >= settings.Backtests:
		return fmt.Sprintf("Not run: this request may start no more backtests (%d): answer with what you have, or say "+
			"what you would run", settings.Backtests)
	case asks > 0 && r.Used.Backtests+starts+asks > settings.Backtests:
		return fmt.Sprintf("Not run: this request may start %d more of its %d backtests, and this call asks for %d: ask for fewer",
			settings.Backtests-r.Used.Backtests-starts, settings.Backtests, asks)
	}
	return ""
}

// begin notes a call about to run.
func (r *Run) begin(call *pyjson.Object) (time.Time, error) {
	r.lock.Lock()
	defer r.lock.Unlock()
	r.Used.ToolCalls++
	err := r.activity("tool", pyjson.Obj("id", call.Get("id"), "tool", call.Get("name"),
		"input", transcript.Shown(call.Get("input"), transcript.ShownInputChars)))
	return time.Now(), err
}

type named interface {
	error
	PythonName() string
}

// call runs the tool; what nobody foresaw is answered as a failure of the tool, and logged.
func (r *Run) call(ctx context.Context, session Session, id any, tool string, input any,
	progress func(string)) (answer *Answer) {
	failed := func(name, why string) *Answer {
		r.Log.Error(fmt.Sprintf("AI agent %s: %s failed: %s", r.Conversation, tool, why))
		return &Answer{Text: "Unexpected error (" + name + ") in " + tool + ": the admin's log has the details", IsError: true}
	}
	err := fault.Try(func() (err error) {
		answer, err = session.Call(ctx, tool, input, r.Request, progress, r.Stopping)
		return err
	})
	switch {
	case ctx.Err() != nil:
		return nil
	case err != nil:
		name := "RuntimeError"
		if one, is := errors.AsType[named](err); is {
			name = one.PythonName()
		}
		return failed(name, fault.Told(err))
	case answer == nil:
		return failed("AttributeError", "no answer")
	}
	return answer
}

// finish runs a call begun and keeps what came of it.
func (r *Run) finish(ctx context.Context, session Session, call *pyjson.Object, started time.Time) (*pyjson.Object, error) {
	id, tool := call.Get("id"), call.Text("name")
	var noting error
	progress := func(detail string) {
		r.lock.Lock()
		defer r.lock.Unlock()
		noting = errors.Join(noting, r.activity("waiting", pyjson.Obj("id", id, "detail", detail)))
	}
	answer := r.call(ctx, session, id, tool, call.Get("input"), progress)
	if answer == nil {
		return nil, ctx.Err()
	}
	r.lock.Lock()
	defer r.lock.Unlock()
	if noting != nil {
		return nil, noting
	}
	content, err := r.keep(id, tool, answer)
	if err != nil {
		return nil, err
	}
	if err := r.activity("tool_done", pyjson.Obj("id", id, "is_error", answer.IsError,
		"seconds", pynum.Round(time.Since(started).Seconds(), 1),
		"output", transcript.Shown(answer.Text, transcript.ShownOutputChars))); err != nil {
		return nil, err
	}
	return result(id, content, answer.IsError), nil
}

// keep notes what a call made, and gives the content of its result.
func (r *Run) keep(id any, tool string, answer *Answer) (any, error) {
	artefact := func(kind string, more *pyjson.Object) error {
		return r.Store.AddArtefact(line(more, "at", r.stamp(), "kind", kind, "conversation", r.Conversation))
	}
	for _, run := range answer.Runs {
		r.Used.Backtests++
		if err := r.activity("run", pyjson.Obj("id", run, "tool", tool)); err != nil {
			return nil, err
		}
		if err := artefact("run", pyjson.Obj("id", run, "tool", tool)); err != nil {
			return nil, err
		}
	}
	var failed error
	note := func(event string, data *pyjson.Object) {
		if failed == nil && data != nil {
			failed = r.activity(event, data)
		}
	}
	made := func(kind string, more *pyjson.Object) {
		if failed == nil && more != nil {
			failed = artefact(kind, more)
		}
	}
	if answer.Proposal != nil {
		note("proposal", pyjson.Obj("id", answer.Proposal.Get("id")))
	}
	made("script", answer.Script)
	if answer.Experiment != "" {
		made("experiment", pyjson.Obj("id", answer.Experiment))
	}
	made("rule", answer.Rule)
	// Kept with the request: a restart before its answer still ends the task, or waits for the operator's answer.
	note("task_done", answer.TaskDone)
	note("question", answer.Question)
	if answer.Memory != nil {
		note("memory", answer.Memory)
		made("memory", line(answer.Memory, "id", answer.Memory.Get("name")))
	}
	if answer.Chart != nil {
		note("chart", pyjson.Obj("id", id, "chart", answer.Chart))
	}
	note("verdict", answer.Verdict)
	if failed != nil {
		return nil, failed
	}
	if answer.Picture != nil && !answer.IsError {
		block, err := r.keepPicture(answer.Picture, answer.PictureTitle, tool, id)
		if err != nil {
			return nil, err
		}
		return []any{textBlock(answer.Text), block}, nil
	}
	return answer.Text, nil
}
