package claude

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Stream is one answer of the API: said is told of the model, of each block that starts and each piece of text, of a
// note, or of a tool call's input as it grows (its length only), as {kind: model|block|text|thinking|input, ...}; the
// whole answer comes back as Python's SDK writes it. params are the request's, its betas under "betas".
func (p *Provider) Stream(ctx context.Context, params *pyjson.Object, said func(*pyjson.Object)) (*pyjson.Object, error) {
	client, err := p.client(ctx, maxRetries)
	if err != nil {
		return nil, err
	}
	sent, betas, err := body(params, answerOrder)
	if err != nil {
		return nil, err
	}
	// Cancelled once nothing has come for too long.
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := time.AfterFunc(silence, cancel)
	defer watch.Stop()
	var response *http.Response
	err = client.Post(call, "v1/messages", nil, nil, option.WithRequestBody("application/json", sent),
		option.WithHeader("anthropic-beta", betas), option.WithResponseBodyInto(&response))
	response, err = answered(ctx, response, err)
	if err != nil {
		return nil, err
	}
	response.Body = &watched{response.Body, watch}
	decoder := ssestream.NewDecoder(response)
	defer func() { _ = decoder.Close() }()

	answer := &answer{inputs: map[int]string{}}
	for decoder.Next() {
		event := decoder.Event()
		data := strings.TrimSuffix(string(event.Data), "\n")
		switch event.Type {
		case "", "ping":
			continue
		case "error":
			// The stream's answer was 200: that is the status of the failure.
			if value, err := pyjson.UnmarshalString(data); err == nil {
				return nil, &StatusError{response.StatusCode, pytext.Str(value)}
			}
			return nil, &StatusError{response.StatusCode, data}
		}
		if data == "" {
			continue
		}
		value, err := pyjson.UnmarshalString(data)
		if err != nil {
			return nil, &UnreadableError{err.Error()}
		}
		read, is := value.(*pyjson.Object)
		if !is {
			continue
		}
		if !read.Has("type") {
			read.Set("type", event.Type)
		}
		told, err := answer.add(read)
		if err != nil {
			return nil, err
		}
		if told != nil {
			said(told)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := decoder.Err(); err != nil {
		name := "ReadError"
		switch {
		case errors.Is(err, io.ErrUnexpectedEOF):
			name = "RemoteProtocolError"
		case call.Err() != nil:
			name = "ReadTimeout"
		}
		return nil, &namedError{name, err}
	}
	if answer.message == nil {
		return nil, &namedError{"AssertionError", nil}
	}
	return p.shape.model("ParsedBetaMessage", answer.message), nil
}

type watched struct {
	io.ReadCloser
	watch *time.Timer
}

func (w *watched) Read(into []byte) (int, error) {
	n, err := w.ReadCloser.Read(into)
	w.watch.Reset(silence)
	return n, err
}

// answer is the message as its events have made it so far.
type answer struct {
	message *pyjson.Object
	inputs  map[int]string // the JSON of each tool call's input that has come
}

// add makes an event's change to the message, and gives what to tell of it.
func (a *answer) add(event *pyjson.Object) (*pyjson.Object, error) {
	kind, _ := event.Get("type").(string)
	if a.message == nil {
		message := within(event, "message")
		if kind != "message_start" || message == nil {
			return nil, &namedError{"RuntimeError", errors.New("Unexpected event order, got " + kind + ` before "message_start"`)}
		}
		a.message = message
		return pyjson.Obj("kind", "model", "model", message.Get("model")), nil
	}
	switch kind {
	case "content_block_start":
		block := within(event, "content_block")
		if block == nil {
			return nil, &namedError{"AttributeError", nil}
		}
		content, _ := a.message.Get("content").([]any)
		a.message.Set("content", append(content, block))
		if block.Get("type") == "fallback" {
			a.message.Set("model", within(block, "to").Get("model"))
		}
		return pyjson.Obj("kind", "block", "index", event.Get("index"), "type", block.Get("type"),
			"name", block.Get("name")), nil
	case "content_block_delta":
		return a.delta(event)
	case "message_delta":
		a.end(event)
	}
	return nil, nil
}

func (a *answer) delta(event *pyjson.Object) (*pyjson.Object, error) {
	content, _ := a.message.Get("content").([]any)
	index, whole := pyjson.Whole(event.Get("index"))
	if !whole || index < 0 || index >= int64(len(content)) {
		return nil, &namedError{"IndexError", errors.New("list index out of range")}
	}
	block, _ := content[index].(*pyjson.Object)
	delta := within(event, "delta")
	if block == nil || delta == nil {
		return nil, &namedError{"AttributeError", nil}
	}
	join := func(name string) { block.Set(name, block.Text(name)+delta.Text(name)) }
	of, told := block.Get("type"), (*pyjson.Object)(nil)
	switch delta.Get("type") {
	case "text_delta":
		if of == "text" {
			join("text")
		}
		told = pyjson.Obj("kind", "text", "index", event.Get("index"), "text", delta.Get("text"))
	case "input_json_delta":
		piece := delta.Text("partial_json")
		if of == "tool_use" || of == "server_tool_use" || of == "mcp_tool_use" {
			written := a.inputs[int(index)] + piece
			if written != "" {
				input, err := parsePartial(written)
				if err != nil {
					return nil, &UnreadableError{"Unable to parse tool parameter JSON from model. Please retry your request or " +
						"adjust your prompt. Error: " + err.Error() + ". JSON: " + written}
				}
				block.Set("input", input)
			}
			a.inputs[int(index)] = written
		}
		told = pyjson.Obj("kind", "input", "index", event.Get("index"), "length", pytext.Len(piece))
	case "citations_delta":
		if of == "text" {
			citations, _ := block.Get("citations").([]any)
			block.Set("citations", append(citations, delta.Get("citation")))
		}
	case "thinking_delta":
		if of == "thinking" {
			join("thinking")
		}
		told = pyjson.Obj("kind", "thinking", "index", event.Get("index"), "text", delta.Get("thinking"))
	case "signature_delta":
		if of == "thinking" {
			block.Set("signature", delta.Get("signature"))
		}
	case "compaction_delta":
		if of == "compaction" {
			block.Set("content", delta.Get("content"))
			block.Set("encrypted_content", delta.Get("encrypted_content"))
		}
	}
	return told, nil
}

func (a *answer) end(event *pyjson.Object) {
	delta, usage := within(event, "delta"), within(event, "usage")
	for _, name := range []string{"stop_reason", "stop_sequence", "stop_details"} {
		a.message.Set(name, delta.Get(name))
	}
	if container := delta.Get("container"); container != nil {
		a.message.Set("container", container)
	}
	for _, name := range []string{"context_management", "input_transformations"} {
		if value := event.Get(name); value != nil {
			a.message.Set(name, value)
		}
	}
	kept := within(a.message, "usage")
	if kept == nil {
		kept = &pyjson.Object{}
		a.message.Set("usage", kept)
	}
	// The counts are the whole so far: they replace, and those not sent keep what message_start said.
	kept.Set("output_tokens", usage.Get("output_tokens"))
	for _, name := range []string{"input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens",
		"server_tool_use", "output_tokens_details", "iterations", "fallback_credit"} {
		if value := usage.Get(name); value != nil {
			kept.Set(name, value)
		}
	}
}
