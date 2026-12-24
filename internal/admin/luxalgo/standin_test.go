package luxalgo

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/IOITI/wata/internal/admin/credentials"
	"github.com/IOITI/wata/internal/pyjson"
)

// standIn is an MCP server of the older handshake that serves what a test says.
type standIn struct {
	t      *testing.T
	server *httptest.Server

	mu     sync.Mutex
	listed []any
	result *pyjson.Object
	called []call
}

type call struct {
	tool      string
	arguments *pyjson.Object
}

func newStandIn(t *testing.T) *standIn {
	s := &standIn{t: t}
	s.server = httptest.NewServer(http.HandlerFunc(s.answer))
	t.Cleanup(s.server.Close)
	return s
}

func (s *standIn) serve(listed []any, result *pyjson.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listed, s.result, s.called = listed, result, nil
}

func (s *standIn) calls() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.called
}

func (s *standIn) client(log *slog.Logger, bearer func(context.Context) (string, error)) *Client {
	client := New(log, bearer)
	client.address = s.server.URL
	return client
}

func (s *standIn) answer(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	value, err := pyjson.Unmarshal(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	message, _ := value.(*pyjson.Object)
	if !message.Has("id") {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := pyjson.Obj("jsonrpc", "2.0", "id", message.Get("id"))
	switch message.Text("method") {
	case "initialize":
		answer.Set("result", pyjson.Obj("protocolVersion", legacyVersion, "capabilities", pyjson.Obj()))
	case "tools/list":
		answer.Set("result", pyjson.Obj("tools", s.listed))
	case "tools/call":
		s.called = append(s.called, call{message.In("params").Text("name"), message.In("params").In("arguments")})
		answer.Set("result", s.result)
	default:
		answer.Set("error", pyjson.Obj("code", -32601, "message", "Method not found"))
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(pyjson.MustMarshal(answer, pyjson.Style{Unicode: true}))
}

// listingOf is a listing of tools by these names, as the reference has them.
func listingOf(names []string) []any {
	listed := []any{}
	for _, name := range names {
		listed = append(listed, pyjson.Obj("name", name, "description", "  The "+name+".\n", "inputSchema", pyjson.Obj(
			"type", "object", "properties", pyjson.Obj("context", pyjson.Obj("type", "string"),
				"slug", pyjson.Obj("type", "string"), "limit", pyjson.Obj("type", "integer")), "required", []any{"context"})))
	}
	return listed
}

// roundTrip answers requests with a status and a body.
type roundTrip func(*http.Request) (int, string)

func (answer roundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	status, body := answer(request)
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: request}, nil
}

// memoryVault keeps the sign-in in memory.
type memoryVault struct {
	mu     sync.Mutex
	kept   *pyjson.Object
	by     []string
	closed error
}

func (v *memoryVault) Open(context.Context, string) (*pyjson.Object, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.kept, v.closed
}

func (v *memoryVault) KeepSignIn(_ context.Context, _ string, parts *pyjson.Object, by string) (*credentials.Change, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.kept, v.by = parts, append(v.by, by)
	return nil, nil
}

func (v *memoryVault) Remove(context.Context, string) (*credentials.Change, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.kept = nil
	return nil, nil
}
