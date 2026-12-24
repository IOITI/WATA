// Package transcript is a conversation as the Claude API is sent it, and as the pages read it, from its files. Pure.
//
//   - APIMessages: each line of the transcript as a message, an answer echoed as the API asks after a fallback inside it
//     (Echoed), a file the operator attached made the API's block from its bytes (FileBlock);
//   - Runnable: the tool calls of an answer to run, those of the model that answered last;
//   - Project: a conversation for the pages, request by request, from its activity and its proposals;
//   - ContextView: what the next request would put in the model's context window, part by part.
//
// A message's content is a []any of blocks (*pyjson.Object), as a line of messages.jsonl holds it, or a text.
package transcript

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	fallback = "fallback"
	// The API's own tool calls and their results, run on its side: none is used yet, kept only in pairs.
	serverToolUse = "server_tool_use"
	// FileBlockType is a file the operator attached, as the transcript keeps it: the API's block is made from the file's
	// bytes at each request, the same each time, so that the transcript holds no copy of it and the pages never read one.
	FileBlockType = "wata_file"

	// ShownOutputChars is how much of a tool's answer the pages show: the whole is in the transcript.
	ShownOutputChars = 4000
	ShownInputChars  = 2000
)

var (
	// UnderWay is what a request is while the service works on it; any other status is how it ended.
	UnderWay = []string{"queued", "running", "waiting"}
	// A conversation's tokens other than its thinking, by kind, split by their length.
	kinds = []string{"asked", "calls", "results", "answers"}
)

// Blocks are the blocks of a content: a text is one text block, nothing is none.
func Blocks(content any) []*pyjson.Object {
	switch v := content.(type) {
	case string:
		return []*pyjson.Object{pyjson.Obj("type", "text", "text", v)}
	case []any:
		blocks := make([]*pyjson.Object, 0, len(v))
		for _, one := range v {
			if block, is := one.(*pyjson.Object); is {
				blocks = append(blocks, block)
			}
		}
		return blocks
	case []*pyjson.Object:
		return v
	}
	return nil
}

func list(blocks []*pyjson.Object) []any {
	out := make([]any, len(blocks))
	for i, block := range blocks {
		out[i] = block
	}
	return out
}

func typeOf(block *pyjson.Object) string {
	if !block.Has("type") {
		return ""
	}
	return pytext.Str(block.Get("type"))
}

func lastFallback(content []*pyjson.Object) int {
	for i := len(content) - 1; i >= 0; i-- {
		if content[i].Get("type") == fallback {
			return i
		}
	}
	return -1
}

// Echoed is an answer as it is sent back. Where a fallback answered part of it, the blocks before its last fallback
// block keep their text alone, and a call of the API's own tools with its result: the declined model's thinking and
// tool calls, a call without its result and anything unknown are left out.
func Echoed(content []*pyjson.Object) []*pyjson.Object {
	last := lastFallback(content)
	if last < 0 {
		return content
	}
	answered, called := map[string]bool{}, map[string]bool{}
	for _, block := range content[:last] {
		if strings.HasSuffix(typeOf(block), "_tool_result") {
			answered[key(block.Get("tool_use_id"))] = true
		}
		if block.Get("type") == serverToolUse {
			called[key(block.Get("id"))] = true
		}
	}
	var kept []*pyjson.Object
	for _, block := range content[:last] {
		kind := block.Get("type")
		switch {
		case kind == "text",
			kind == serverToolUse && answered[key(block.Get("id"))],
			strings.HasSuffix(typeOf(block), "_tool_result") && called[key(block.Get("tool_use_id"))]:
			kept = append(kept, block)
		}
	}
	return append(kept, content[last:]...)
}

func key(value any) string { return pytext.ReprOf(value) }

// AnsweredPart is the blocks of the model that answered last: after the last fallback, or all.
func AnsweredPart(content []*pyjson.Object) []*pyjson.Object {
	return content[lastFallback(content)+1:]
}

// Runnable is the tool calls to run: the declined model's, before a fallback, never are.
func Runnable(content []*pyjson.Object) []*pyjson.Object {
	var calls []*pyjson.Object
	for _, block := range AnsweredPart(content) {
		if block.Get("type") == "tool_use" {
			calls = append(calls, block)
		}
	}
	return calls
}

// AnswerText is the words of an answer.
func AnswerText(content []*pyjson.Object) string {
	var texts []string
	for _, block := range AnsweredPart(content) {
		if block.Get("type") == "text" && pyjson.Truthy(block.Get("text")) {
			texts = append(texts, block.Text("text"))
		}
	}
	return strings.Join(texts, "\n\n")
}

// Notes are the model's notes between its tool calls (thinking shown as updates): none when hidden.
func Notes(content []*pyjson.Object) []string {
	var notes []string
	for _, block := range AnsweredPart(content) {
		if block.Get("type") == "thinking" {
			if note := pytext.Strip(block.Text("thinking")); note != "" {
				notes = append(notes, note)
			}
		}
	}
	return notes
}

// FileBlock is a file attached (an entry with id, type, media_type and name), as the transcript keeps it.
func FileBlock(entry *pyjson.Object) *pyjson.Object {
	return pyjson.Obj("type", FileBlockType, "file", entry.Get("id"), "file_type", entry.Get("type"),
		"media_type", entry.Get("media_type"), "name", entry.Get("name"))
}

// Files gives an attached file's bytes; there is false once it is gone.
type Files func(id string) (data []byte, there bool, err error)

// sentFile is a file attached as the API is sent it, from its bytes.
func sentFile(block *pyjson.Object, files Files) (*pyjson.Object, error) {
	var data []byte
	there := false
	if files != nil {
		var err error
		if data, there, err = files(block.Text("file")); err != nil {
			return nil, err
		}
	}
	name := block.Get("name")
	if !there {
		return pyjson.Obj("type", "text", "text", fmt.Sprintf("(The file %s is no longer kept.)", pytext.Str(name))), nil
	}
	if block.Get("file_type") == "text" {
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("the file %s is not UTF-8", pytext.Str(name))
		}
		return pyjson.Obj("type", "document",
			"source", pyjson.Obj("type", "text", "media_type", "text/plain", "data", string(data)), "title", name), nil
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	if block.Get("file_type") == "pdf" {
		return pyjson.Obj("type", "document",
			"source", pyjson.Obj("type", "base64", "media_type", "application/pdf", "data", encoded), "title", name), nil
	}
	return pyjson.Obj("type", "image",
		"source", pyjson.Obj("type", "base64", "media_type", block.Get("media_type"), "data", encoded)), nil
}

func parts(block *pyjson.Object) ([]any, bool) {
	if block.Get("type") != "tool_result" {
		return nil, false
	}
	content, is := block.Get("content").([]any)
	return content, is
}

func isFile(value any) bool {
	block, is := value.(*pyjson.Object)
	return is && block.Get("type") == FileBlockType
}

// holdsFiles says whether a user message holds a file: one attached, or a tool's picture inside its result.
func holdsFiles(content any) bool {
	blocks, is := content.([]any)
	if !is {
		return false
	}
	return slices.ContainsFunc(blocks, func(value any) bool {
		block, is := value.(*pyjson.Object)
		if !is {
			return false
		}
		inside, _ := parts(block)
		return isFile(block) || slices.ContainsFunc(inside, isFile)
	})
}

// withFiles is a user message's blocks with each file made from its bytes, those inside a tool's result too.
func withFiles(content any, files Files) ([]any, error) {
	var sent []any
	for _, block := range Blocks(content) {
		if isFile(block) {
			made, err := sentFile(block, files)
			if err != nil {
				return nil, err
			}
			block = made
		} else if inside, is := parts(block); is {
			replaced := slices.Clone(inside)
			for i, part := range replaced {
				if isFile(part) {
					made, err := sentFile(part.(*pyjson.Object), files)
					if err != nil {
						return nil, err
					}
					replaced[i] = made
				}
			}
			block = block.Clone()
			block.Set("content", replaced)
		}
		sent = append(sent, block)
	}
	return sent, nil
}

// APIMessages is the transcript's lines as the API takes them: the answers echoed, the files attached made from their
// bytes. A note of the agent's side (a request's limits) is sent last or before an answer: one that a request stopped
// before the API spoke left unanswered is not, and as nothing the API answered came after it, nothing it answered
// changes.
func APIMessages(lines []*pyjson.Object, files Files) ([]any, error) {
	messages := []any{}
	for position, line := range lines {
		role, content := line.Get("role"), line.Get("content")
		if role == "system" && position+1 < len(lines) && lines[position+1].Get("role") != "assistant" &&
			lines[position+1].Get("role") != nil {
			continue
		}
		if role == "assistant" {
			content = list(Echoed(Blocks(content)))
		} else if role == "user" && holdsFiles(content) {
			made, err := withFiles(content, files)
			if err != nil {
				return nil, err
			}
			content = made
		}
		messages = append(messages, pyjson.Obj("role", role, "content", content))
	}
	return messages, nil
}

// FilesIn is how many files the transcript holds: those the operator attached, and the pictures its tools gave.
func FilesIn(lines []*pyjson.Object) int {
	count := 0
	for _, line := range lines {
		content, is := line.Get("content").([]any)
		if line.Get("role") != "user" || !is {
			continue
		}
		for _, block := range Blocks(content) {
			if isFile(block) {
				count++
			} else if inside, is := parts(block); is {
				for _, part := range inside {
					if isFile(part) {
						count++
					}
				}
			}
		}
	}
	return count
}

// Shown is a tool's input or answer for the pages: each long text cut after limit characters, the rest as it is.
func Shown(value any, limit int) any {
	switch v := value.(type) {
	case string:
		if length := pytext.Len(v); length > limit {
			return fmt.Sprintf("%s… (%s characters)", pytext.Head(v, limit), pynum.GroupedInt(int64(length)))
		}
		return v
	case *pyjson.Object:
		cut := &pyjson.Object{}
		for name, item := range v.All() {
			cut.Set(name, Shown(item, limit))
		}
		return cut
	case []any:
		cut := make([]any, len(v))
		for i, item := range v {
			cut[i] = Shown(item, limit)
		}
		return cut
	}
	return value
}
