package luxalgo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/schema"
)

// The admin's side of MCP over streamable HTTP, as far as it asks anything: a session for each call, as LuxAlgo's answers
// depend on nothing before it. It is written here rather than taken from the protocol's SDK, whose own dependencies this
// module does not have, and whose values lose the order of an object's members and the form of its numbers.

const (
	modernVersion = "2026-07-28" // asked first, with server/discover
	legacyVersion = "2025-11-25" // of the initialize handshake, when the server does not speak the other
	longestAnswer = 32 << 20     // bytes of one answer that are read
)

type session struct {
	address, token string
	http           *http.Client

	modern  bool
	version string // negotiated; "" before
	id      string // of the session the server keeps; "" when it keeps none
	asked   int
}

// errRefused is an answer of the server's that is no result: a JSON-RPC error, or an HTTP status.
var errRefused = errors.New("the server refused the request")

func (s *session) client() *pyjson.Object { return pyjson.Obj("name", "mcp", "version", "0.1.0") }

// request sends one and reads its result.
func (s *session) request(ctx context.Context, method, named string, params *pyjson.Object) (*pyjson.Object, error) {
	s.asked++
	if params == nil {
		params = pyjson.Obj()
	}
	if s.modern {
		params = params.Clone().Set("_meta", pyjson.Obj(
			"io.modelcontextprotocol/protocolVersion", s.version,
			"io.modelcontextprotocol/clientInfo", s.client(),
			"io.modelcontextprotocol/clientCapabilities", pyjson.Obj()))
	}
	message := pyjson.Obj("jsonrpc", "2.0", "id", s.asked, "method", method)
	if params.Len() > 0 {
		message.Set("params", params)
	}
	response, err := s.post(ctx, message, method, named)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if id := response.Header.Get("Mcp-Session-Id"); id != "" {
		s.id = id
	}
	answer, err := answerTo(response, s.asked)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 300 || answer.Has("error") {
		return nil, errRefused
	}
	result, is := answer.Get("result").(*pyjson.Object)
	if !is {
		return nil, errors.New("the answer has no result")
	}
	return result, nil
}

func (s *session) post(ctx context.Context, message *pyjson.Object, method, named string) (*http.Response, error) {
	written, err := pyjson.Marshal(message, pyjson.Style{Compact: true, Unicode: true})
	if err != nil {
		return nil, err
	}
	request, err := s.newRequest(ctx, http.MethodPost, written)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if s.modern {
		request.Header.Set("Mcp-Method", method)
		if named != "" {
			request.Header.Set("Mcp-Name", named)
		}
	}
	return s.http.Do(request)
}

func (s *session) newRequest(ctx context.Context, method string, body []byte) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, s.address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json, text/event-stream")
	if s.token != "" {
		request.Header.Set("Authorization", "Bearer "+s.token)
	}
	if s.version != "" {
		request.Header.Set("Mcp-Protocol-Version", s.version)
	}
	if s.id != "" {
		request.Header.Set("Mcp-Session-Id", s.id)
	}
	return request, nil
}

// answerTo reads the message that answers the request by this id: the body itself, or the data of one of its events. An
// empty object stands for an HTTP refusal that says nothing.
func answerTo(response *http.Response, id int) (*pyjson.Object, error) {
	read := func(data []byte) *pyjson.Object {
		value, err := pyjson.Unmarshal(data)
		if err != nil {
			return nil
		}
		message, _ := value.(*pyjson.Object)
		if number, is := pyjson.Whole(message.Get("id")); !is || number != int64(id) || message.Has("method") {
			return nil
		}
		return message
	}
	body := io.LimitReader(response.Body, longestAnswer)
	kind, _, _ := strings.Cut(strings.ToLower(response.Header.Get("Content-Type")), ";")
	switch strings.TrimSpace(kind) {
	case "application/json":
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		if message := read(data); message != nil {
			return message, nil
		}
	case "text/event-stream":
		lines := bufio.NewReader(body)
		var data [][]byte
		for {
			line, err := lines.ReadBytes('\n')
			ended := err != nil
			line = bytes.TrimRight(line, "\r\n")
			if rest, is := bytes.CutPrefix(line, []byte("data:")); is {
				data = append(data, bytes.TrimPrefix(rest, []byte(" ")))
			}
			if (len(line) == 0 || ended) && len(data) > 0 {
				if message := read(bytes.Join(data, []byte("\n"))); message != nil {
					return message, nil
				}
				data = nil
			}
			if ended {
				if errors.Is(err, io.EOF) {
					break
				}
				return nil, err
			}
		}
	}
	if response.StatusCode >= 400 {
		return pyjson.Obj("error", pyjson.Obj()), nil
	}
	return nil, fmt.Errorf("the request was not answered (HTTP %d)", response.StatusCode)
}

// open agrees with the server on the protocol, as Python's client does: it asks what the server speaks, and shakes hands
// the older way when it does not say the newer.
func (s *session) open(ctx context.Context) error {
	s.modern, s.version = true, modernVersion
	found, err := s.request(ctx, "server/discover", "", nil)
	switch {
	case err == nil && slices.Contains(found.List("supportedVersions"), any(modernVersion)):
		return nil
	case err != nil && !errors.Is(err, errRefused):
		return err
	}
	s.modern, s.version, s.id = false, "", ""
	shaken, err := s.request(ctx, "initialize", "", pyjson.Obj("protocolVersion", legacyVersion,
		"capabilities", pyjson.Obj(), "clientInfo", s.client()))
	if err != nil {
		return err
	}
	if s.version = shaken.Text("protocolVersion"); s.version == "" {
		return errors.New("the server named no protocol")
	}
	response, err := s.post(ctx, pyjson.Obj("jsonrpc", "2.0", "method", "notifications/initialized"), "", "")
	if err != nil {
		return err
	}
	return response.Body.Close()
}

// close ends a session the server keeps.
func (s *session) close(ctx context.Context) {
	if s.id == "" {
		return
	}
	request, err := s.newRequest(ctx, http.MethodDelete, nil)
	if err != nil {
		return
	}
	if response, err := s.http.Do(request); err == nil {
		_ = response.Body.Close()
	}
}

// within opens a session with the server, does, and closes it.
func (c *Client) within(ctx context.Context, token string, waits time.Duration, do func(*session) error) error {
	s := &session{address: c.address, token: token, http: &http.Client{Transport: c.way, Timeout: waits,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if err := s.open(ctx); err != nil {
		return err
	}
	defer s.close(ctx)
	return do(s)
}

// askTools lists the tools, the first page of them as Python does.
func (c *Client) askTools(ctx context.Context, token string, waits time.Duration) (tools []any, err error) {
	err = c.within(ctx, token, waits, func(s *session) error {
		result, err := s.request(ctx, "tools/list", "", nil)
		if err != nil {
			return err
		}
		listed, is := result.Get("tools").([]any)
		if !is {
			return errors.New("the answer lists no tools")
		}
		for _, one := range listed {
			tool, _ := one.(*pyjson.Object)
			if _, is := tool.Get("inputSchema").(*pyjson.Object); !is || tool.Text("name") == "" {
				return errors.New("a tool without a name or a schema")
			}
		}
		tools = listed
		return nil
	})
	return tools, err
}

func (c *Client) askCall(ctx context.Context, token string, waits time.Duration, tool string, arguments *pyjson.Object) (answered *pyjson.Object, err error) {
	err = c.within(ctx, token, waits, func(s *session) error {
		result, err := s.request(ctx, "tools/call", tool, pyjson.Obj("name", tool, "arguments", arguments))
		if err != nil {
			return err
		}
		if _, is := result.Get("content").([]any); !is {
			return errors.New("the answer has no content")
		}
		answered = result
		return nil
	})
	return answered, err
}

// shaped holds an answer to what its tool says it looks like, as Python's client does.
func shaped(output any, result *pyjson.Object) error {
	if output == nil {
		return nil
	}
	if !result.Has("structuredContent") {
		return errors.New("the tool has an output schema and gave no structured content")
	}
	if _, outside := outsideReference(output); outside {
		return errors.New("its output schema refers outside itself")
	}
	read, err := schema.Read(output)
	if err != nil {
		return err
	}
	return read.Check(result.Get("structuredContent"))
}
