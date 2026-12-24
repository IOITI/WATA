package admin

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// The AI agent calls the endpoint's tools in the console's process, under its own name, its calls written apart.
func TestTheAgentCallsTheEndpointsTools(t *testing.T) {
	c, handler := made(t, nil)
	answer, err := c.agentResearch.Call(t.Context(), "agent:abc", "memory_list", pyjson.Obj())
	if err != nil || answer.IsError || !strings.Contains(answer.Text, `"count":0`) || answer.Picture != nil {
		t.Fatal(answer, err)
	}
	answer, err = c.agentResearch.Call(t.Context(), "agent:abc", "nothing", pyjson.Obj())
	if err != nil || !answer.IsError || answer.Text != "Unknown tool: nothing" {
		t.Fatal(answer, err)
	}
	answer, running, err := c.agentResearch.Wait(t.Context(), "agent:abc", "pine_run", "000000000000", 1)
	if err != nil || running || !answer.IsError || !strings.HasPrefix(answer.Text, "No job 000000000000") {
		t.Fatal(answer, running, err)
	}
	written, err := os.ReadFile(filepath.Join(c.Logs, ownLog, "agent.jsonl"))
	if err != nil || !strings.Contains(string(written), `"caller": "agent:abc", "tool": "memory_list"`) {
		t.Fatal(string(written), err)
	}
	if _, err := os.Stat(filepath.Join(c.Logs, ownLog, "mcp.jsonl")); err == nil {
		t.Error("the agent's calls are written as Claude's")
	}

	// /mcp is there only while it is switched on.
	asked := httptest.NewRecorder()
	handler.ServeHTTP(asked, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}")))
	if asked.Code != http.StatusNotFound && asked.Code != http.StatusMethodNotAllowed {
		t.Error("switched off, it answers", asked.Code)
	}
	_, on := made(t, func(config *pyjson.Object) { config.In("admin").Set("mcp_enabled", true) })
	for _, path := range []string{"/mcp", "/mcp/"} {
		asked = httptest.NewRecorder()
		on.ServeHTTP(asked, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		if asked.Code != http.StatusUnauthorized {
			t.Error(path, asked.Code, asked.Body)
		}
	}
}
