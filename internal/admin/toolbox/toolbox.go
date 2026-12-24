// Package toolbox is the list of the tools of Claude's MCP endpoint, which the AI agent is given too.
//
// The list is Python's to the byte, taken from the Python endpoint (conformance/reference/agenttools.py writes it, and
// CI fails when it differs from what is kept): the agent's list of tools hashes, with its prompt, into each
// conversation, and a byte that differs would lose a conversation's earlier thinking.
package toolbox

import (
	"bytes"
	_ "embed" // the list is a file
	"encoding/json"

	"github.com/IOITI/wata/internal/pyjson"
)

//go:embed testdata/python/listed.jsonl
var listed []byte

// Listed are the tools as the endpoint lists them, in its order: each its name, title, description, inputSchema and
// annotations. Each call gives its own, which may be changed.
func Listed() ([]*pyjson.Object, error) {
	var kept struct {
		JSON string `json:"json"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(listed), &kept); err != nil {
		return nil, err
	}
	read, err := pyjson.UnmarshalString(kept.JSON)
	if err != nil {
		return nil, err
	}
	list, _ := read.([]any)
	tools := make([]*pyjson.Object, len(list))
	for i, one := range list {
		tools[i], _ = one.(*pyjson.Object)
	}
	return tools, nil
}
