package conversations

// The context window: what the next request of a conversation would send, part by part, counted by the API.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/transcript"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// next is the empty words of the operator a count ends with.
func nextBlock() *pyjson.Object { return pyjson.Obj("type", "text", "text", ".") }

// Context is what the next request of a conversation (or of a new one, id empty) would put in the model's context
// window: the system prompt, the tools, the conversation's thinking counted by the API, the rest split by its length;
// what context editing leaves out; and what the last answer used. modelID is nil for the conversation's own.
func (a *Agent) Context(ctx context.Context, id string, modelID *string) (*pyjson.Object, error) {
	meta := &pyjson.Object{}
	var err error
	if id != "" {
		if meta, err = a.Store.Meta(id); err != nil {
			return nil, err
		}
	}
	if modelID != nil && !slices.Contains(admin.Models, *modelID) {
		return nil, refuse.Invalidf("%s", "The model is one of "+strings.Join(admin.Models, ", "))
	}
	chosen, effort := a.keptChoice(meta)
	if modelID != nil && *modelID != "" {
		chosen = *modelID
	}
	model, _ := claude.ModelOf(chosen)
	entry := a.modelEntry(model.ID)
	var lines []*pyjson.Object
	if id != "" {
		if lines, err = a.Store.Read(id, store.Messages); err != nil {
			return nil, err
		}
	}
	tools := a.Tools.Definitions()
	digest := loop.DigestOf(tools)
	kept := meta.Get("digest")
	dropBlock := kept != nil && kept != digest
	messages, err := transcript.APIMessages(lines, func(file string) ([]byte, bool, error) {
		return a.Store.ReadAttachment(id, file)
	})
	if err != nil {
		return nil, err
	}
	a.refreshSoon(ctx)
	counted, err := a.countedNow(ctx, model, effort, tools, messages, dropBlock, id+" "+strconv.Itoa(len(lines)))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, claude.ErrNoKey) {
			said := id
			if said == "" {
				said = "a new conversation"
			}
			a.Log.Info("The AI agent could not count the tokens of " + said + ": " + claude.Repr(err))
		}
		counted = nil
	}
	a.modelsLock.Lock()
	base := a.baseCounts[model.ID+" "+digest]
	a.modelsLock.Unlock()
	unread := []string{}
	for _, writer := range claude.UnreadBy(model.ID, transcript.ThinkingWriters(lines)) {
		unread = append(unread, claude.LabelOf(writer))
	}
	return transcript.ContextView(transcript.View{
		Model: model.ID, Label: model.Label, Window: entry.Get("window"), AnswerRoom: claude.MaxOutput,
		Tools: len(tools), Counted: counted, Base: base, Composition: transcript.Composition(messages),
		Last: transcript.LastCall(lines), ThinkingWritten: transcript.ThinkingWritten(lines, model.Reads), Unread: unread,
		Clearing: pyjson.Obj("from_tokens", loop.ClearFromTokens, "keep_tool_uses", loop.KeepToolUses),
		Files:    transcript.FilesIn(lines),
	}), nil
}

func (a *Agent) count(ctx context.Context, params *pyjson.Object) (*pyjson.Object, int64, error) {
	said, err := a.Provider.CountTokens(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	tokens, _ := pyjson.Whole(said.Get("input_tokens"))
	return said, tokens, nil
}

func without(params *pyjson.Object, keys ...string) *pyjson.Object {
	kept := params.Clone()
	for _, key := range keys {
		kept.Delete(key)
	}
	return kept
}

// countedNow are the API's counts: the system prompt and the tools once per model, then the conversation as it stands.
func (a *Agent) countedNow(ctx context.Context, model claude.Model, effort string, tools []*pyjson.Object,
	messages []any, dropBlock bool, key string,
) (*pyjson.Object, error) {
	baseKey := model.ID + " " + loop.DigestOf(tools)
	params := func(messages []any, dropBlock bool) *pyjson.Object {
		return loop.CountedParams(loop.RequestParams(model, effort, tools, messages, dropBlock))
	}
	a.modelsLock.Lock()
	base := a.baseCounts[baseKey]
	a.modelsLock.Unlock()
	if base == nil {
		asked := params([]any{pyjson.Obj("role", "user", "content", []any{nextBlock()})}, false)
		_, alone, err := a.count(ctx, without(asked, "system", "tools"))
		if err != nil {
			return nil, err
		}
		_, withSystem, err := a.count(ctx, without(asked, "tools"))
		if err != nil {
			return nil, err
		}
		_, whole, err := a.count(ctx, asked)
		if err != nil {
			return nil, err
		}
		base = pyjson.Obj("system", withSystem-alone, "tools", whole-withSystem, "empty", alone, "with_tools", whole)
		a.modelsLock.Lock()
		a.baseCounts[baseKey] = base
		a.modelsLock.Unlock()
	}
	if len(messages) == 0 {
		return pyjson.Obj("conversation", 0, "thinking", 0, "cleared", 0), nil
	}
	countKey := key + " " + model.ID
	a.modelsLock.Lock()
	found := a.counts[countKey]
	a.modelsLock.Unlock()
	if found != nil {
		return found, nil
	}
	ending := transcript.EndingWithOperator(messages, nextBlock())
	said, counted, err := a.count(ctx, params(ending, dropBlock))
	if err != nil {
		return nil, err
	}
	_, unthought, err := a.count(ctx, params(transcript.WithoutThinking(ending), false))
	if err != nil {
		return nil, err
	}
	// The files attached, counted without the thinking as well: a thinking block holds only with what was sent before it.
	inFiles := int64(0)
	if !pyjson.Equal(transcript.WithoutFiles(ending), ending) {
		_, unfiled, err := a.count(ctx, params(transcript.WithoutThinking(transcript.WithoutFiles(ending)), false))
		if err != nil {
			return nil, err
		}
		inFiles = max(0, unthought-unfiled)
	}
	original, _ := pyjson.Whole(said.In("context_management").Get("original_input_tokens"))
	if original == 0 {
		original = counted
	}
	withTools, _ := pyjson.Whole(base.Get("with_tools"))
	made := pyjson.Obj("conversation", counted-withTools, "thinking", max(0, counted-unthought),
		"cleared", max(0, original-counted), "files", inFiles)
	a.modelsLock.Lock()
	defer a.modelsLock.Unlock()
	if a.counts[countKey] == nil {
		a.counted = append(a.counted, countKey)
	}
	a.counts[countKey] = made
	for len(a.counted) > countsKept {
		delete(a.counts, a.counted[0])
		a.counted = a.counted[1:]
	}
	return made, nil
}
