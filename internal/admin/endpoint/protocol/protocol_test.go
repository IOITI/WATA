package protocol_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/admin/endpoint/pydantic"
	"github.com/IOITI/wata/internal/admin/endpoint/tools"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// server offers the real tools with nothing behind them: every call the questions make is one refused before a tool runs.
func server() http.Handler {
	offered := tools.Offer()
	return protocol.Handler(protocol.Offer{
		Name: offered.Name, Title: offered.Title, Version: "9.9.9", Instructions: offered.Instructions,
		Tools: offered.List(), Prompts: offered.Prompts,
		Call: func(_ context.Context, name string, arguments *pyjson.Object) protocol.Answer {
			tool := offered.Tool(name)
			if tool == nil {
				return protocol.Refusal("Unknown tool: " + name)
			}
			if _, wrong := pydantic.Arguments(tool.In("inputSchema"), arguments); wrong != nil {
				return protocol.Refusal("Error executing tool " + name + ": " + pydantic.Text(name+"Arguments", wrong))
			}
			return protocol.Refusal("run")
		},
	})
}

func TestARequestIsAnsweredAsThePythonsServerAnswers(t *testing.T) {
	type question struct {
		Body    string            `json:"body"`
		Headers map[string]string `json:"headers"`
		Status  int               `json:"status"`
		Type    *string           `json:"type"`
		Answer  *string           `json:"answer"`
		Sum     string            `json:"sum"`
	}
	handler := server()
	reference.Each(t, "protocol", func(c question) error {
		request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(c.Body))
		for name, value := range c.Headers {
			request.Header.Set(name, value)
		}
		heard := httptest.NewRecorder()
		handler.ServeHTTP(heard, request)
		asked := fmt.Sprintf("%v %s", c.Headers, c.Body)
		kind := ""
		if c.Type != nil {
			kind = *c.Type
		}
		body := heard.Body.String()
		// An answer to a message that is none of the four names each fault of each: its first words are held.
		got := fmt.Sprintf("%d %s %s", heard.Code, heard.Header().Get("Content-Type"), body)
		if c.Answer == nil {
			got = fmt.Sprintf("%d %s %d %x", heard.Code, heard.Header().Get("Content-Type"), len(body), sha256.Sum256([]byte(body)))
			if want := fmt.Sprintf("%d %s %s", c.Status, kind, c.Sum); got != want {
				return reference.Different(asked, got+" "+body[:min(len(body), 900)], want)
			}
			return nil
		}
		if want := fmt.Sprintf("%d %s %s", c.Status, kind, *c.Answer); got != want {
			return reference.Different(asked, got, want)
		}
		return nil
	})
}
